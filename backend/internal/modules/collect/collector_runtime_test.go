package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCollectorCatalogFallbackIsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		live   bool
	}{
		{"live", 200, `{"ok":true,"data":[{"source":"pinduoduo","status":"available","batchSupported":true}]}`, true},
		{"unauthorized", 401, `{"ok":false}`, false},
		{"invalid", 200, `not json`, false},
		{"empty", 200, `{"ok":true,"data":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/providers" || r.Header.Get("Authorization") != "Bearer test" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			svc := &Service{Client: NewCollectorClient(server.URL, time.Second, "test")}
			h := &Handler{Svc: svc}
			router := gin.New()
			router.GET("/api/v1/collect/providers", h.ListProviders)
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/collect/providers", nil))
			require.Equal(t, http.StatusOK, rr.Code)
			var envelope struct {
				Code int                  `json:"code"`
				Data []CollectProviderDTO `json:"data"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &envelope))
			require.Zero(t, envelope.Code)
			require.NotEmpty(t, envelope.Data)
			row := findCollectProvider(envelope.Data, "pdd")
			require.NotNil(t, row)
			if tc.live {
				require.Equal(t, "live", row.CatalogOrigin)
				require.True(t, row.BatchSupported)
				require.NoError(t, svc.ValidateSourceForCollect(t.Context(), "pdd", false))
				require.NoError(t, svc.ValidateSourceForCollect(t.Context(), "pdd", true))
			} else {
				for _, p := range envelope.Data {
					require.Equal(t, "fallback", p.CatalogOrigin)
					require.Equal(t, "disabled", p.Status)
					require.False(t, p.BatchSupported)
				}
				require.ErrorIs(t, svc.ValidateSourceForCollect(t.Context(), "pdd", false), ErrCollectCatalogUnavailable)
				require.ErrorIs(t, svc.ValidateSourceForCollect(t.Context(), "pdd", true), ErrCollectCatalogUnavailable)
				require.Equal(t, "available", findCollectProvider(svc.ResolveCollectProviders(t.Context()), "pdd").Status,
					"the internal fallback still recognizes dedicated platform URLs")
			}
		})
	}
}

func TestCollectHTTPOutcomeDistinguishesClosedAndUncertainAttempts(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		status               int
		body, code           string
		uncertain, retryable bool
	}{
		{"plain rate limit", 429, "busy", "RATE_LIMITED", false, false},
		{"service auth", 401, "unauthorized", "COLLECTOR_AUTH_REJECTED", false, false},
		{"verification", 422, `{"ok":false,"error":{"code":"VERIFY_REQUIRED","message":"manual action"}}`, "VERIFY_REQUIRED", false, false},
		{"confirmed timeout", 422, `{"ok":false,"error":{"code":"TIMEOUT","message":"page timed out"}}`, "TIMEOUT", false, true},
		{"gateway failure", 502, "private upstream details", "COLLECTOR_OUTCOME_UNKNOWN", true, false},
		{"corrupt result", 200, "private upstream details", "COLLECTOR_OUTCOME_UNKNOWN", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			c := NewCollectorClient(server.URL, time.Second, "")
			_, err := c.CollectWithTimeout(t.Context(), "1688", "https://example.test/product", nil, time.Second)
			require.Error(t, err)
			require.Equal(t, tc.code, collectorErrorCode(err))
			require.Equal(t, tc.uncertain, isUncertainCollectOutcome(err))
			require.Equal(t, !tc.retryable, collectErrNonRetryable(err, &CollectTask{}, BatchSourcePolicy{}))
			require.NotContains(t, err.Error(), "private upstream details")
		})
	}
}

func TestCollectHTTPTimeoutIsUncertainAndIsNeverAutomaticallyRetried(t *testing.T) {
	c := NewCollectorClient("http://127.0.0.1", time.Second, "")
	c.Client.Transport = collectorRuntimeRoundTripper(func(r *http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	_, err := c.CollectWithTimeout(t.Context(), "1688", "https://example.test/product", nil, time.Second)
	require.Equal(t, "COLLECTOR_RESPONSE_TIMEOUT", collectorErrorCode(err))
	require.True(t, isUncertainCollectOutcome(err))
	require.True(t, collectErrNonRetryable(err, &CollectTask{}, BatchSourcePolicy{RetryOnTimeout: true}))
}

type collectorRuntimeRoundTripper func(*http.Request) (*http.Response, error)

func (f collectorRuntimeRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCollectorPOSTDoesNotFollowServiceRedirect(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	c := NewCollectorClient(source.URL, time.Second, "test")
	_, err := c.CollectWithTimeout(t.Context(), "1688", "https://example.test/product", nil, time.Second)
	require.True(t, isUncertainCollectOutcome(err))
	require.Zero(t, forwarded.Load())
}

func TestUnconfirmedCollectionSafetySurvivesMissingDiagnosticEvent(t *testing.T) {
	for _, err := range []*CollectorRejectedError{uncertainCollectOutcome(nil), uncertainCollectOutcome(context.DeadlineExceeded)} {
		code := inferCodeFromMessage(err.Message)
		require.Equal(t, err.Code, code)
		require.False(t, isCollectorCodeRetryable(code, true, BatchSourcePolicy{RetryOnTimeout: true}))
		require.Contains(t, collectFailureHint(code, "1688", true), "先确认上一轮采集已结束")
	}
}
