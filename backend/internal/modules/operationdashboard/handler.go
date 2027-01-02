package operationdashboard

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
)

// Handler serves dashboard HTTP API.
type Handler struct {
	Svc *Service
}

func (h *Handler) requireProductView(c *gin.Context) bool {
	if h == nil || h.Svc == nil {
		response.Fail(c, http.StatusInternalServerError, response.CodeInternalError, "dashboard unavailable")
		return false
	}
	return adminperm.RequirePermission(c, h.Svc.DB, adminperm.PermProductView)
}

func parseRFC3339Dashboard(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (h *Handler) bindQuery(c *gin.Context) (Query, error) {
	startPtr, err := parseRFC3339Dashboard(c.Query("start"))
	if err != nil {
		return Query{}, errStartTime
	}
	endPtr, err := parseRFC3339Dashboard(c.Query("end"))
	if err != nil {
		return Query{}, errEndTime
	}
	sc, err := scopeFromContext(c, h.Svc.DB)
	if err != nil {
		return Query{}, err
	}
	return Query{
		Start:    startPtr,
		End:      endPtr,
		Platform: c.Query("platform"),
		ShopID:   c.Query("shopId"),
		Source:   c.Query("source"),
		Scope:    sc,
	}, nil
}

var (
	errStartTime = &parseTimeErr{field: "start"}
	errEndTime   = &parseTimeErr{field: "end"}
)

type parseTimeErr struct{ field string }

func (e *parseTimeErr) Error() string {
	return "invalid " + e.field + " time (RFC3339)"
}

func dashboardError(c *gin.Context, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		response.Fail(c, http.StatusGatewayTimeout, response.CodeInternalError, "dashboard request interrupted")
		return
	}
	if errors.Is(err, errDashboardScope) {
		response.Fail(c, http.StatusForbidden, response.CodePermissionDenied, "dashboard access denied")
		return
	}
	if errors.Is(err, errDraftQualityUnavailable) {
		response.Fail(c, http.StatusInternalServerError, response.CodeInternalError, "draft quality unavailable")
		return
	}
	response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
}

// ProductOperations GET /api/v1/dashboard/product-operations
func (h *Handler) ProductOperations(c *gin.Context) {
	if !h.requireProductView(c) {
		return
	}
	q, err := h.bindQuery(c)
	if err != nil {
		dashboardError(c, err)
		return
	}
	q.summaryOnly = c.Query("view") == "summary"
	out, err := h.Svc.GetProductOperationDashboard(c.Request.Context(), q, q.Scope)
	if err != nil {
		dashboardError(c, err)
		return
	}
	if q.summaryOnly {
		response.OK(c, gin.H{"summary": out.Summary, "metricIssues": out.MetricIssues})
		return
	}
	response.OK(c, out)
}

// Overview GET /api/v1/dashboard/overview
func (h *Handler) Overview(c *gin.Context) {
	if !h.requireProductView(c) {
		return
	}
	q, err := h.bindQuery(c)
	if err != nil {
		dashboardError(c, err)
		return
	}
	out, err := h.Svc.GetOverview(c.Request.Context(), q, q.Scope)
	if err != nil {
		dashboardError(c, err)
		return
	}
	response.OK(c, out)
}

// Todos GET /api/v1/dashboard/todos
func (h *Handler) Todos(c *gin.Context) {
	if !h.requireProductView(c) {
		return
	}
	q, err := h.bindQuery(c)
	if err != nil {
		dashboardError(c, err)
		return
	}
	out, err := h.Svc.GetTodos(c.Request.Context(), q, q.Scope)
	if err != nil {
		dashboardError(c, err)
		return
	}
	response.OK(c, out)
}

// Health GET /api/v1/dashboard/health
func (h *Handler) Health(c *gin.Context) {
	if !h.requireProductView(c) {
		return
	}
	q, err := h.bindQuery(c)
	if err != nil {
		dashboardError(c, err)
		return
	}
	out, err := h.Svc.GetHealth(c.Request.Context(), q, q.Scope)
	if err != nil {
		dashboardError(c, err)
		return
	}
	response.OK(c, out)
}
