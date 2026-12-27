package settlement

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

func (h *Handler) receiptAccess(c *gin.Context, write bool) (int64, *adminperm.Principal, bool) {
	tenant, p, ok := h.authorize(c, adminperm.PermSettlementView)
	if !ok {
		return 0, nil, false
	}
	if tenant <= 0 || p == nil || !p.Can(adminperm.PermReceivableView) || (write && (p.IsReadonly() || !p.Can(adminperm.PermReceivableRecord) || p.UserID == uuid.Nil)) {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "receivable permission denied")
		return 0, nil, false
	}
	return tenant, p, true
}

func (h *Handler) Receivables(c *gin.Context) {
	tenant, p, ok := h.receiptAccess(c, false)
	if !ok {
		return
	}
	var q ReceivableQuery
	for key, values := range c.Request.URL.Query() {
		if len(values) != 1 {
			handleError(c, ErrInvalidInput)
			return
		}
		switch key {
		case "mode":
			if values[0] != "summary" {
				handleError(c, ErrInvalidInput)
				return
			}
			q.Summary = true
		case "shopId", "id":
			id, err := uuid.Parse(values[0])
			if err != nil || id == uuid.Nil {
				handleError(c, ErrInvalidInput)
				return
			}
			if key == "id" {
				q.ID = id
			} else {
				q.ShopID = &id
			}
		default:
			handleError(c, ErrInvalidInput)
			return
		}
	}
	if q.ID != uuid.Nil && q.Summary {
		handleError(c, ErrInvalidInput)
		return
	}
	data, err := h.Svc.Receivables(c.Request.Context(), tenant, scopeForPrincipal(p), q)
	if err != nil {
		handleError(c, err)
		return
	}
	for i := range data.Rows {
		data.Rows[i].CanRecord = p.UserID != uuid.Nil && data.Rows[i].State != "blocked" && p.Can(adminperm.PermReceivableRecord) && p.CanOperateStore(data.Rows[i].ShopID) && !p.IsReadonly()
	}
	response.OK(c, data)
}

func (h *Handler) RecordReceipt(c *gin.Context) {
	tenant, p, ok := h.receiptAccess(c, true)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	var in ReceiptCommand
	if err != nil || id == uuid.Nil || httpapi.BindStrictJSON(c, &in, 4096) != nil {
		handleError(c, ErrInvalidInput)
		return
	}
	if !p.CanOperateStore(in.ShopID) {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "shop operation permission required")
		return
	}
	out, err := h.Svc.RecordReceipt(c.Request.Context(), tenant, scopeForPrincipal(p), id, p.UserID, in, func(tx *gorm.DB, e *ReceiptEntry) error {
		return h.OpLog.WriteTx(c, tx, operationlog.WriteOpts{TenantID: tenant, AdminUserID: &p.UserID, AdminRole: p.Role, ShopID: &e.ShopID,
			Action: "settlement.receivable." + e.Kind, Resource: "settlement_receivable", ResourceID: id.String(),
			Permission: adminperm.PermReceivableRecord, Status: "success", Message: "entry=" + e.ID.String()})
	})
	if err != nil {
		handleError(c, err)
		return
	}
	response.OK(c, out)
}
