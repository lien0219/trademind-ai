package cashflow

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

type Handler struct {
	Svc   *Service
	Audit *operationlog.Service
}

func Register(g *gin.RouterGroup, h *Handler) {
	g.GET("/finance/cash-flow", h.Overview)
	g.GET("/finance/cash-flow/snapshots", h.History)
	g.GET("/finance/cash-flow/snapshots/:id", h.History)
	g.POST("/finance/cash-flow/snapshots", h.Save)
}
func scope(tenant int64, p *adminperm.Principal) (Scope, error) {
	if tenant <= 0 || p == nil || p.TenantID != tenant || p.Disabled || p.SystemContext {
		return Scope{}, errForbidden
	}
	a := Scope{
		Tenant: tenant, Actor: p.UserID, Stores: p.AllowedStoreIDs(),
		Incoming:  p.Can(adminperm.PermSettlementView) && p.Can(adminperm.PermReceivableView),
		Outgoing:  p.IsAdmin() && p.Can(adminperm.PermProcurementView) && p.Can(adminperm.PermPayableView),
		Suppliers: p.Can(adminperm.PermSupplierView), Warehouses: p.Can(adminperm.PermWarehouseView),
	}
	a.Save = a.enterprise() && !p.IsReadonly() && p.UserID != uuid.Nil && p.Can(adminperm.PermReceivableRecord) && p.Can(adminperm.PermPayableRecord)
	if !a.Incoming && !a.Outgoing {
		return Scope{}, errForbidden
	}
	return a, nil
}
func (h *Handler) access(c *gin.Context) (Scope, bool) {
	t, err := adminperm.TenantIDFromGin(c)
	if err != nil || t <= 0 {
		adminperm.DenyPermission(c)
		return Scope{}, false
	}
	p, err := adminperm.LoadPrincipal(c, h.Svc.DB)
	if err != nil {
		adminperm.DenyPermission(c)
		return Scope{}, false
	}
	a, err := scope(t, p)
	if err != nil {
		adminperm.DenyPermission(c)
		return Scope{}, false
	}
	return a, true
}
func result(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		response.OK(c, data)
	case errors.Is(err, errInvalid):
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid cash flow parameters")
	case errors.Is(err, errForbidden):
		adminperm.DenyPermission(c)
	case errors.Is(err, errConflict):
		response.Fail(c, http.StatusConflict, response.CodeConflict, "cash evidence unavailable")
	case errors.Is(err, cashplan.ErrLimit):
		response.Fail(c, http.StatusRequestEntityTooLarge, response.CodeBadRequest, "cash flow scope too large")
	default:
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "cash flow unavailable")
	}
}
func parse(raw string, history bool) (Query, error) {
	v, err := url.ParseQuery(raw)
	q := Query{Page: 1, Size: 20, View: "entries", Basis: "actual", Interval: "day"}
	if err != nil {
		return q, errInvalid
	}
	fields := map[string]*string{"start": &q.Start, "end": &q.End, "basis": &q.Basis, "interval": &q.Interval, "currency": &q.Currency, "direction": &q.Direction, "platform": &q.Platform, "group": &q.Group, "view": &q.View}
	ids := map[string]*uuid.UUID{"shopId": &q.Shop, "supplierId": &q.Supplier, "warehouseId": &q.Warehouse}
	for k, values := range v {
		if len(values) != 1 || values[0] == "" || (history && k != "page") {
			return q, errInvalid
		}
		value := values[0]
		switch {
		case fields[k] != nil:
			*fields[k] = value
		case ids[k] != nil:
			id, e := uuid.Parse(value)
			if e != nil || id == uuid.Nil || id.String() != value {
				return q, errInvalid
			}
			*ids[k] = id
		case k == "page" || k == "size":
			n, e := strconv.Atoi(value)
			if e != nil || n < 1 || n > 1000000 || strconv.Itoa(n) != value {
				return q, errInvalid
			}
			if k == "page" {
				q.Page = n
			} else {
				q.Size = n
			}
		default:
			return q, errInvalid
		}
	}
	return q, nil
}
func (h *Handler) Overview(c *gin.Context) {
	a, ok := h.access(c)
	if !ok {
		return
	}
	q, err := parse(c.Request.URL.RawQuery, false)
	if err != nil {
		result(c, nil, err)
		return
	}
	r, err := h.Svc.Overview(c.Request.Context(), a, q)
	result(c, r, err)
}
func (h *Handler) History(c *gin.Context) {
	a, ok := h.access(c)
	if !ok {
		return
	}
	q, err := parse(c.Request.URL.RawQuery, true)
	if err != nil {
		result(c, nil, err)
		return
	}
	if raw := c.Param("id"); raw != "" {
		id, e := uuid.Parse(raw)
		if e != nil || id == uuid.Nil {
			result(c, nil, errInvalid)
			return
		}
		r, e := h.Svc.Compare(c.Request.Context(), a, id, q.Page)
		result(c, r, e)
		return
	}
	rows, err := h.Svc.History(c.Request.Context(), a, q.Page)
	result(c, rows, err)
}
func (h *Handler) Save(c *gin.Context) {
	a, ok := h.access(c)
	if !ok {
		return
	}
	if !a.Save || h.Audit == nil {
		adminperm.DenyPermission(c)
		return
	}
	var in SaveRequest
	if c.Request.URL.RawQuery != "" || httpapi.BindStrictJSON(c, &in, 1024) != nil {
		result(c, nil, errInvalid)
		return
	}
	r, err := h.Svc.Save(c.Request.Context(), a, in, func(tx *gorm.DB, row Snapshot) error {
		return h.Audit.WriteTx(c, tx, operationlog.WriteOpts{TenantID: a.Tenant, AdminUserID: &a.Actor, AdminRole: adminperm.RoleAdmin, Action: "finance.cash_forecast.create", Resource: "cash_forecast_snapshot", ResourceID: row.ID.String(), Status: "success", Message: "rule=" + row.Rule + " digest=" + row.Digest})
	})
	result(c, r, err)
}
