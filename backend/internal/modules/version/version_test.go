package version

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeRelease func(context.Context) (string, error)

func (f fakeRelease) Latest(ctx context.Context) (string, error) { return f(ctx) }

func TestLatestReleaseOnlyChecksOnDemandAndCachesSuccess(t *testing.T) {
	calls := 0
	provider := fakeRelease(func(context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("private upstream details")
		}
		return "1.2.3", nil
	})
	router := gin.New()
	Register(router.Group("/api/v1"), provider)
	require.Zero(t, calls)
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/version/latest", nil))
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	failed := get()
	require.Equal(t, http.StatusServiceUnavailable, failed.Code)
	require.JSONEq(t, `{"code":50301,"message":"获取最新版本失败，请稍后重试","data":null}`, failed.Body.String())
	for range 2 {
		ok := get()
		require.Equal(t, http.StatusOK, ok.Code)
		require.JSONEq(t, `{"code":0,"message":"ok","data":{"version":"1.2.3"}}`, ok.Body.String())
	}
	require.Equal(t, 2, calls)
}

func TestSharedLookupSurvivesCancellationAndExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		svc := &Service{Provider: fakeRelease(func(ctx context.Context) (string, error) {
			calls++
			time.Sleep(time.Second)
			return "1.2.3", ctx.Err()
		})}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := svc.Latest(ctx)
			done <- err
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
		version, err := svc.Latest(t.Context())
		require.NoError(t, err)
		require.Equal(t, "1.2.3", version)
		require.Equal(t, 1, calls)

		time.Sleep(time.Minute)
		_, err = svc.Latest(t.Context())
		require.NoError(t, err)
		require.Equal(t, 2, calls)
	})
}
