package procurement

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
)

const maxProcurementJSONBody = int64(128 << 10)

type Handler struct {
	Svc   *Service
	OpLog *operationlog.Service
}

func (h *Handler) authorize(c *gin.Context, permission string) (int64, *adminperm.Principal, bool) {
	if h == nil || h.Svc == nil || h.Svc.DB == nil {
		response.Fail(c, http.StatusInternalServerError, response.CodeInternalError, "procurement unavailable")
		return 0, nil, false
	}
	principal, err := adminperm.LoadPrincipal(c, h.Svc.DB)
	if err != nil || principal == nil || !principal.Can(permission) || (permission != adminperm.PermProcurementView && principal.IsReadonly()) {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "procurement permission denied")
		return 0, nil, false
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		response.Fail(c, http.StatusForbidden, response.CodeForbidden, "tenant context missing")
		return 0, nil, false
	}
	return tenantID, principal, true
}

func (h *Handler) List(c *gin.Context) {
	tenantID, _, ok := h.authorize(c, adminperm.PermProcurementView)
	if !ok {
		return
	}
	q := PurchaseOrderQuery{
		Page: queryPositiveInt(c, "page", 1), PageSize: queryPositiveInt(c, "pageSize", 20),
		OrderNo: c.Query("orderNo"), Status: c.Query("status"),
	}
	for key, id := range map[string]*uuid.UUID{"supplierId": &q.SupplierID, "warehouseId": &q.WarehouseID, "pendingSkuId": &q.PendingSKUID} {
		if value := strings.TrimSpace(c.Query(key)); value != "" {
			parsed, err := uuid.Parse(value)
			if err != nil || parsed == uuid.Nil {
				handleProcurementError(c, ErrInvalidInput)
				return
			}
			*id = parsed
		}
	}
	if value := strings.TrimSpace(c.Query("minWaitingDays")); value != "" {
		days, err := strconv.Atoi(value)
		if err != nil || days < 1 {
			handleProcurementError(c, ErrInvalidInput)
			return
		}
		q.MinWaitingDays = days
	}
	result, err := h.Svc.ListPurchaseOrders(c.Request.Context(), tenantID, q)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, result)
}

func (h *Handler) SupplierPerformance(c *gin.Context) {
	tenantID, principal, ok := h.authorize(c, adminperm.PermProcurementView)
	if !ok {
		return
	}
	if !principal.Can(adminperm.PermSupplierView) {
		adminperm.DenyPermission(c)
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(c.Query("supplierId")))
	if err != nil || id == uuid.Nil {
		handleProcurementError(c, ErrInvalidInput)
		return
	}
	result, err := h.Svc.SupplierPerformance(c.Request.Context(), tenantID, id)
	if errors.Is(err, errSupplierAbsent) {
		response.Fail(c, http.StatusNotFound, response.CodeNotFound, errSupplierAbsent.Error())
		return
	}
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, result)
}

// ListReplenishmentSuggestions serves the read-only warehouse replenishment workbench.
func (h *Handler) ListReplenishmentSuggestions(c *gin.Context) {
	tenantID, principal, ok := h.authorize(c, adminperm.PermProcurementView)
	if !ok {
		return
	}
	warehouseID, err := uuid.Parse(strings.TrimSpace(c.Query("warehouseId")))
	if err != nil || warehouseID == uuid.Nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, ErrReplenishmentWarehouseRequired.Error())
		return
	}
	days := 0
	if value, provided := c.GetQuery("analysisDays"); provided {
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || parsed <= 0 {
			response.Fail(c, 400, response.CodeBadRequest, errInvalidAnalysis.Error())
			return
		}
		days = parsed
	}
	if days > 0 && !principal.Can(adminperm.PermInventoryView) {
		adminperm.DenyPermission(c)
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.Query("format")))
	if v, ok := c.GetQuery("health"); ok && v != "1" {
		response.Fail(c, 400, response.CodeBadRequest, errInvalidAnalysis.Error())
		return
	}
	result, err := h.Svc.ListReplenishmentSuggestions(c.Request.Context(), tenantID, ReplenishmentQuery{
		Health:       c.Query("health") == "1",
		AnalysisDays: days,
		Risk:         c.Query("risk"),
		WarehouseID:  warehouseID,
		Keyword:      c.Query("keyword"),
		Status:       c.Query("status"),
		Page:         queryPositiveInt(c, "page", 1),
		PageSize:     queryPositiveInt(c, "pageSize", 20),
		Export:       format == "csv",
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrReplenishmentWarehouseRequired), errors.Is(err, ErrReplenishmentWarehouseInvalid):
			response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		case errors.Is(err, ErrReplenishmentInvalidStatus), errors.Is(err, errInvalidAnalysis):
			response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		case errors.Is(err, ErrReplenishmentTooManyRows):
			response.Fail(c, http.StatusRequestEntityTooLarge, response.CodeBadRequest, err.Error())
		default:
			response.HandleError(c, err)
		}
		return
	}
	if format == "csv" {
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="replenishment-suggestions.csv"`)
		c.Status(http.StatusOK)
		if err := writeReplenishmentCSV(c.Writer, result.List, days > 0); err != nil {
			return
		}
		return
	}
	response.OK(c, result)
}

func (h *Handler) Get(c *gin.Context) {
	tenantID, _, ok := h.authorize(c, adminperm.PermProcurementView)
	if !ok {
		return
	}
	id, ok := purchaseOrderID(c)
	if !ok {
		return
	}
	row, err := h.Svc.Get(c.Request.Context(), tenantID, id)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	response.OK(c, row)
}

func (h *Handler) Create(c *gin.Context) {
	tenantID, principal, ok := h.authorize(c, adminperm.PermProcurementManage)
	if !ok {
		return
	}
	var in CreatePurchaseOrderInput
	if err := httpapi.BindStrictJSON(c, &in, maxProcurementJSONBody); err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid json body")
		return
	}
	row, err := h.Svc.Create(c.Request.Context(), tenantID, procurementActor(principal), in)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	h.writeLog(c, tenantID, "procurement.purchase_order.create", row.ID, adminperm.PermProcurementManage, "")
	response.OK(c, row)
}

// CreateFromReplenishment creates a local draft after revalidating the
// selected suggestion snapshot. It does not submit, approve, receive, or
// call any external platform.
func (h *Handler) CreateFromReplenishment(c *gin.Context) {
	tenantID, principal, ok := h.authorize(c, adminperm.PermProcurementManage)
	if !ok {
		return
	}
	var in CreateReplenishmentPurchaseOrderInput
	if err := httpapi.BindStrictJSON(c, &in, maxProcurementJSONBody); err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid json body")
		return
	}
	row, err := h.Svc.CreatePurchaseOrderFromReplenishment(c.Request.Context(), tenantID, procurementActor(principal), in)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	h.writeLog(c, tenantID, "procurement.purchase_order.create_from_replenishment", row.ID, adminperm.PermProcurementManage, "")
	response.OK(c, row)
}

func (h *Handler) Submit(c *gin.Context) {
	h.transition(c, adminperm.PermProcurementManage, "submit")
}

func (h *Handler) Approve(c *gin.Context) {
	h.transition(c, adminperm.PermProcurementApprove, "approve")
}

func (h *Handler) Cancel(c *gin.Context) {
	h.transition(c, adminperm.PermProcurementManage, "cancel")
}

func (h *Handler) Close(c *gin.Context) {
	h.transition(c, adminperm.PermProcurementManage, "close")
}

func (h *Handler) transition(c *gin.Context, permission, action string) {
	tenantID, principal, ok := h.authorize(c, permission)
	if !ok {
		return
	}
	id, ok := purchaseOrderID(c)
	if !ok {
		return
	}
	var in TransitionInput
	if err := httpapi.BindStrictJSON(c, &in, maxProcurementJSONBody); err != nil || len([]rune(in.Reason)) > 500 {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid json body")
		return
	}
	var row *PurchaseOrder
	var err error
	switch action {
	case "submit":
		row, err = h.Svc.Submit(c.Request.Context(), tenantID, id, in.ExpectedRevision)
	case "approve":
		row, err = h.Svc.Approve(c.Request.Context(), tenantID, id, in.ExpectedRevision, procurementActor(principal))
	case "cancel":
		row, err = h.Svc.Cancel(c.Request.Context(), tenantID, id, in.ExpectedRevision)
	case "close":
		row, err = h.Svc.Close(c.Request.Context(), tenantID, id, in.ExpectedRevision)
	default:
		err = ErrInvalidTransition
	}
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	h.writeLog(c, tenantID, "procurement.purchase_order."+action, row.ID, permission, strings.TrimSpace(in.Reason))
	response.OK(c, row)
}

func (h *Handler) Receive(c *gin.Context) {
	tenantID, principal, ok := h.authorize(c, adminperm.PermProcurementReceive)
	if !ok {
		return
	}
	id, ok := purchaseOrderID(c)
	if !ok {
		return
	}
	var in ReceivePurchaseOrderInput
	if err := httpapi.BindStrictJSON(c, &in, maxProcurementJSONBody); err != nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid json body")
		return
	}
	result, err := h.Svc.Receive(c.Request.Context(), tenantID, id, procurementActor(principal), in)
	if err != nil {
		handleProcurementError(c, err)
		return
	}
	h.writeLog(c, tenantID, "procurement.purchase_order.receive", result.Receipt.ID, adminperm.PermProcurementReceive, "")
	response.OK(c, result)
}

func (h *Handler) writeLog(c *gin.Context, tenantID int64, action string, resourceID uuid.UUID, permission, message string) {
	if h.OpLog == nil {
		return
	}
	_ = h.OpLog.Write(c, operationlog.WriteOpts{
		TenantID: tenantID, Action: action, Resource: "purchase_order", ResourceID: resourceID.String(),
		Permission: permission, Status: "success", Message: message,
	})
}

func handleProcurementError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
	case errors.Is(err, ErrPurchaseOrderAbsent):
		response.Fail(c, http.StatusNotFound, response.CodeNotFound, err.Error())
	case errors.Is(err, ErrPurchaseReturnAbsent):
		response.Fail(c, http.StatusNotFound, response.CodeNotFound, err.Error())
	case errors.Is(err, ErrReturnInvalidInput):
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
	case errors.Is(err, ErrInvalidTransition), errors.Is(err, ErrRevisionConflict), errors.Is(err, ErrOverReceipt), errors.Is(err, ErrIdempotencyConflict),
		errors.Is(err, ErrReturnInvalidTransition), errors.Is(err, ErrReturnRevisionConflict), errors.Is(err, ErrReturnIdempotencyConflict),
		errors.Is(err, ErrOverReturn), errors.Is(err, ErrReturnInsufficientStock), errors.Is(err, ErrReturnDutyConflict),
		isReplenishmentConflict(err):
		response.Fail(c, http.StatusConflict, response.CodeBadRequest, err.Error())
	default:
		response.HandleError(c, err)
	}
}

func purchaseOrderID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil || id == uuid.Nil {
		response.Fail(c, http.StatusBadRequest, response.CodeBadRequest, "invalid purchase order id")
		return uuid.Nil, false
	}
	return id, true
}

func procurementActor(principal *adminperm.Principal) *uuid.UUID {
	if principal == nil || principal.UserID == uuid.Nil {
		return nil
	}
	id := principal.UserID
	return &id
}

func queryPositiveInt(c *gin.Context, key string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(c.Query(key)))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}
