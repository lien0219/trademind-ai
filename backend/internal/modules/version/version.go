package version

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"golang.org/x/sync/singleflight"
)

type Provider interface {
	Latest(ctx context.Context) (string, error)
}

type Service struct {
	Provider Provider
	flight   singleflight.Group
	cached   string
	expires  time.Time
}

func (s *Service) Latest(ctx context.Context) (string, error) {
	// The one public release is shared by all workspaces. Keep all cache
	// access inside the same flight so concurrent checks share one request.
	result := s.flight.DoChan("latest", func() (any, error) {
		if time.Now().Before(s.expires) {
			return s.cached, nil
		}
		// Closing one sidebar must not cancel another user's check.
		// The provider bounds the shared request with its own timeout.
		version, err := s.Provider.Latest(context.WithoutCancel(ctx))
		if err != nil {
			return "", err
		}
		s.cached, s.expires = version, time.Now().Add(time.Minute)
		return version, nil
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return "", r.Err
		}
		return r.Val.(string), nil
	}
}

func Register(authed *gin.RouterGroup, provider Provider) {
	svc := &Service{Provider: provider}
	authed.GET("/version/latest", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		version, err := svc.Latest(c.Request.Context())
		if err != nil {
			response.Fail(c, http.StatusServiceUnavailable, response.CodeServiceUnavailable, "获取最新版本失败，请稍后重试")
			return
		}
		response.OK(c, gin.H{"version": version})
	})
}
