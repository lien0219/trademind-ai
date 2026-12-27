package api

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/mcp"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Bind existing business services at the composition root, not inside the
// protocol module. Local draft, review transition and audit share one commit.
type mcpActions struct {
	products   *product.Service
	purchases  *procurement.Service
	collection *collect.Service
	text       *aiproducttext.Service
	image      *aiproductimage.Service
}

var errMCPAction = errors.New("MCP action unavailable")

func (a mcpActions) draft(c *gin.Context, tx *gorm.DB, r mcp.Review) (string, error) {
	key := "mcp:" + r.ID.String()
	if r.Tool == "create_purchase_draft" {
		var body procurement.CreateReplenishmentPurchaseOrderInput
		if err := json.Unmarshal(r.Payload, &body); err != nil {
			return "", err
		}
		body.IdempotencyKey = key
		svc := *a.purchases
		svc.DB = tx
		row, err := svc.CreatePurchaseOrderFromReplenishment(c.Request.Context(), r.TenantID, &r.Owner, body)
		if err != nil {
			return "", err
		}
		audit := operationlog.Service{DB: tx}
		return row.ID.String(), audit.WriteTx(c, tx, operationlog.WriteOpts{TenantID: r.TenantID, AdminUserID: &r.Owner, Action: "procurement.purchase_order.create_from_replenishment", Resource: "purchase_order", ResourceID: row.ID.String(), Permission: adminperm.PermProcurementManage, Status: "success"})
	}
	if !adminperm.CanWriteProduct(c, tx) {
		return "", errMCPAction
	}
	svc := *a.products
	svc.DB = tx
	svc.OpLog = &operationlog.Service{DB: tx}
	var input struct {
		ID          uuid.UUID
		Title       string
		Description *string
		Currency    string
		UpdatedAt   time.Time
	}
	if err := json.Unmarshal(r.Payload, &input); err != nil {
		return "", err
	}
	switch r.Tool {
	case "create_product_draft":
		body := product.CreateBody{Title: input.Title, Currency: input.Currency, Status: product.StatusDraft}
		if input.Description != nil {
			body.Description = *input.Description
		}
		row, err := svc.Create(c, body, &r.Owner)
		if err != nil {
			return "", err
		}
		return row.ID.String(), nil
	case "update_product_draft":
		var current product.Product
		if err := adminperm.EnsureProductVisible(c, tx, input.ID); err != nil {
			return "", err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND status = ?", r.TenantID, input.ID, product.StatusDraft).Take(&current).Error; err != nil || !current.UpdatedAt.Equal(input.UpdatedAt) {
			return "", errMCPAction
		}
		row, err := svc.Update(c, input.ID, product.UpdateBody{Title: &input.Title, Description: input.Description}, &r.Owner)
		if err != nil {
			return "", err
		}
		return row.ID.String(), nil
	}
	return "", errMCPAction
}

func (a mcpActions) dispatch(c *gin.Context, r mcp.Review) (string, error) {
	var in struct {
		ProductID string
		ImageID   string
		OfferID   string
		Operation string
	}
	if err := json.Unmarshal(r.Payload, &in); err != nil {
		return "", err
	}
	if r.Tool == "create_collection_task" {
		task, err := a.collection.CreateTaskWithID(c, collect.CreateTaskBody{Source: "1688", URL: "https://detail.1688.com/offer/" + in.OfferID + ".html"}, &r.Owner, r.ID)
		if err != nil {
			return "", err
		}
		return task.ID.String(), nil
	}
	id, err := uuid.Parse(in.ProductID)
	if err != nil {
		return "", err
	}
	if err = adminperm.EnsureProductVisible(c, a.products.DB, id); err != nil {
		return "", err
	}
	key := "mcp:" + r.ID.String()
	switch r.Tool {
	case "generate_product_title", "generate_product_description":
		op := aiproducttext.OpTitle
		if r.Tool == "generate_product_description" {
			op = aiproducttext.OpDescription
		}
		batch, err := a.text.CreateBatch(c, aiproducttext.CreateBatchRequest{ProductIDs: []string{in.ProductID}, OperationTypes: []string{op}, IdempotencyKey: key}, &r.Owner)
		if err != nil {
			return "", err
		}
		return batch.ID.String(), nil
	case "process_product_image":
		batch, err := a.image.CreateBatch(c, aiproductimage.CreateBatchRequest{ProductIDs: []string{in.ProductID}, ImageIDs: []string{in.ImageID}, OperationTypes: []string{in.Operation}, IdempotencyKey: key}, &r.Owner)
		if err != nil {
			return "", err
		}
		return batch.ID.String(), nil
	}
	return "", errMCPAction
}
