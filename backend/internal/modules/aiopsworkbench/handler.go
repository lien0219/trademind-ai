package aiopsworkbench

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

// Handler serves AI operation workbench endpoints.
type Handler struct {
	Svc *Service
}

func parseRFC3339Ptr(s string) (*time.Time, error) {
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

func atoiQP(raw string, def int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return def
	}
	return n
}

func parseQuery(c *gin.Context) (Query, error) {
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return Query{}, err
	}
	startPtr, err := parseRFC3339Ptr(c.Query("start"))
	if err != nil {
		return Query{}, err
	}
	endPtr, err := parseRFC3339Ptr(c.Query("end"))
	if err != nil {
		return Query{}, err
	}
	return Query{
		TenantID: tenantID, TenantScoped: true,
		Type:     strings.TrimSpace(c.Query("type")),
		Priority: strings.TrimSpace(c.Query("priority")),
		Platform: strings.TrimSpace(c.Query("platform")),
		ShopID:   strings.TrimSpace(c.Query("shopId")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Status:   strings.TrimSpace(c.Query("status")),
		Start:    startPtr,
		End:      endPtr,
		Page:     atoiQP(c.DefaultQuery("page", "1"), 1),
		PageSize: atoiQP(c.DefaultQuery("pageSize", "50"), defaultPageSize),
	}, nil
}

func (h *Handler) scopedQuery(c *gin.Context) (Query, bool) {
	q, err := parseQuery(c)
	if err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid workbench query")
		return Query{}, false
	}
	principal, err := adminperm.LoadPrincipal(c, h.Svc.DB)
	if err != nil {
		response.HandleError(c, err)
		return Query{}, false
	}
	if principal == nil || principal.Disabled || principal.SystemContext || principal.TenantID != q.TenantID {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "permission denied")
		return Query{}, false
	}
	q.denyTasks = !principal.Can(adminperm.PermTaskRetry)
	q.allowedShops = principal.AllowedStoreIDs()
	if q.ShopID != "" {
		id, err := uuid.Parse(q.ShopID)
		if err != nil || !principal.CanViewStore(id) {
			response.Fail(c, http.StatusForbidden, response.CodeForbidden, "permission denied")
			return Query{}, false
		}
		q.ShopID = id.String()
		q.allowedShops = []uuid.UUID{id}
	}
	return q, true
}

// Summary GET /api/v1/ai/operation-workbench/summary
func (h *Handler) Summary(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "工作台不可用")
		return
	}
	q, ok := h.scopedQuery(c)
	if !ok {
		return
	}
	sum, err := h.Svc.GetSummary(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, SummaryResponse{Summary: sum})
}

// ListTodos GET /api/v1/ai/operation-workbench/todos
func (h *Handler) ListTodos(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "工作台不可用")
		return
	}
	q, ok := h.scopedQuery(c)
	if !ok {
		return
	}
	out, err := h.Svc.ListTodos(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}

// GetTodo GET /api/v1/ai/operation-workbench/todos/:id
func (h *Handler) GetTodo(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "工作台不可用")
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	q, ok := h.scopedQuery(c)
	if !ok {
		return
	}
	item, err := h.Svc.GetTodo(c.Request.Context(), id, q)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Fail(c, http.StatusNotFound, response.CodeNotFound, "待办不存在或已处理")
			return
		}
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, item)
}

// RefreshTodos POST /api/v1/ai/operation-workbench/todos/refresh
func (h *Handler) RefreshTodos(c *gin.Context) {
	if h == nil || h.Svc == nil {
		response.Fail(c, 500, response.CodeInternalError, "工作台不可用")
		return
	}
	q, ok := h.scopedQuery(c)
	if !ok {
		return
	}
	out, err := h.Svc.RefreshTodos(c.Request.Context(), q)
	if err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	response.OK(c, out)
}
