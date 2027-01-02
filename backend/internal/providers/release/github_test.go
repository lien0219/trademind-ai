package release

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubLatest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"stable release", 200, `{"tag_name":"v0.3.10","name":"TradeMind","draft":false,"prerelease":false}`, "0.3.10"},
		{"invalid tag", 200, `{"tag_name":"v0.3.01","draft":false,"prerelease":false}`, ""},
		{"candidate", 200, `{"tag_name":"v1.0.0-rc.1","draft":false,"prerelease":false}`, ""},
		{"draft", 200, `{"tag_name":"v1.0.0","draft":true,"prerelease":false}`, ""},
		{"prerelease", 200, `{"tag_name":"v1.0.0","draft":false,"prerelease":true}`, ""},
		{"missing status", 200, `{"tag_name":"v1.0.0"}`, ""},
		{"missing", 200, `{}`, ""},
		{"malformed", 200, `{"tag_name":`, ""},
		{"oversized", 200, `{"tag_name":"v1.0.0","draft":false,"prerelease":false}` + strings.Repeat(" ", 1<<20), ""},
		{"redirect", 302, "", ""},
		{"rate limited", 429, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGitHub()
			require.Positive(t, g.client.Timeout)
			g.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "https://api.github.com/repos/lien0219/trademind-ai/releases/latest", req.URL.String())
				require.Empty(t, req.Header.Get("Authorization"))
				require.Empty(t, req.Header.Get("Cookie"))
				return &http.Response{
					StatusCode: tc.status,
					Header:     http.Header{"Location": {"https://example.invalid/other"}},
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})
			got, err := g.Latest(context.Background())
			if tc.want == "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}
