package procurement

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

func (h *Handler) payableAccess(c *gin.Context, permission string) (int64, *adminperm.Principal, bool) {
	tenantID, p, ok := h.authorize(c, adminperm.PermProcurementView)
	if !ok {
		return 0, nil, false
	}
	if tenantID <= 0 || !p.Can(adminperm.PermPayableView) || !p.Can(permission) || (permission == adminperm.PermPayableRecord && (p.IsReadonly() || p.UserID == uuid.Nil)) {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "payable permission denied")
		return 0, nil, false
	}
	return tenantID, p, true
}

func (h *Handler) Payable(c *gin.Context) {
	tenantID, _, ok := h.payableAccess(c, adminperm.PermPayableView)
	if !ok {
		return
	}
	id, ok := purchaseOrderID(c)
	if !ok {
		return
	}
	out, err := h.Svc.Payable(c.Request.Context(), tenantID, id)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, out)
}

func (h *Handler) SupplierStatement(c *gin.Context) {
	tenantID, _, ok := h.payableAccess(c, adminperm.PermSupplierView)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Query("supplierId"))
	if err != nil || id == uuid.Nil {
		handleProcurementError(c, ErrInvalidInput)
		return
	}
	out, err := h.Svc.SupplierStatement(c.Request.Context(), tenantID, id)
	switch {
	case errors.Is(err, errSupplierAbsent):
		response.Fail(c, http.StatusNotFound, response.CodeNotFound, err.Error())
	case errors.Is(err, errStatementLimit):
		response.Fail(c, http.StatusRequestEntityTooLarge, response.CodeBadRequest, err.Error())
	case err != nil:
		handleProcurementError(c, err)
	default:
		response.OK(c, out)
	}
}

func (h *Handler) RecordPayable(c *gin.Context) {
	tenantID, p, ok := h.payableAccess(c, adminperm.PermPayableRecord)
	if !ok {
		return
	}
	id, ok := purchaseOrderID(c)
	if !ok {
		return
	}
	var in PayableCommand
	if err := httpapi.BindStrictJSON(c, &in, 4096); err != nil {
		handleProcurementError(c, ErrInvalidInput)
		return
	}
	out, err := h.Svc.RecordPayable(c.Request.Context(), tenantID, id, p.UserID, in, func(tx *gorm.DB, e *PayableEntry) error {
		return h.OpLog.WriteTx(c, tx, operationlog.WriteOpts{TenantID: tenantID, AdminUserID: &p.UserID, AdminRole: p.Role,
			Action: "procurement.payable." + e.Kind, Resource: "purchase_order", ResourceID: id.String(), Permission: adminperm.PermPayableRecord,
			Status: "success", Message: "entry=" + e.ID.String()})
	})
	if errors.Is(err, ErrPayableConflict) {
		response.Fail(c, http.StatusConflict, response.CodeBadRequest, err.Error())
		return
	}
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, out)
}

func (h *Handler) PayableRegister(c *gin.Context) {
	tenantID, p, ok := h.payableAccess(c, adminperm.PermPayableView)
	if !ok {
		return
	}
	q := PayableRegisterQuery{SupplierNames: p.Can(adminperm.PermSupplierView), WarehouseNames: p.Can(adminperm.PermWarehouseView),
		Products: p.Can(adminperm.PermProductView), ProductStores: p.AllowedStoreIDs()}
	for key, values := range c.Request.URL.Query() {
		if len(values) != 1 {
			handleProcurementError(c, ErrInvalidInput)
			return
		}
		switch key {
		case "mode":
			if values[0] != "summary" && values[0] != "forecast" {
				handleProcurementError(c, ErrInvalidInput)
				return
			}
			q.Summary = true
			q.Forecast = values[0] == "forecast"
		case "supplierId", "warehouseId":
			id, err := uuid.Parse(values[0])
			if err != nil || id == uuid.Nil {
				handleProcurementError(c, ErrInvalidInput)
				return
			}
			if key == "supplierId" {
				q.SupplierID = id
			} else {
				q.WarehouseID = id
			}
		default:
			handleProcurementError(c, ErrInvalidInput)
			return
		}
	}
	out, err := h.Svc.PayableRegister(c.Request.Context(), tenantID, q)
	if errors.Is(err, errRegisterLimit) {
		response.Fail(c, http.StatusRequestEntityTooLarge, response.CodeBadRequest, err.Error())
		return
	}
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, out)
}
