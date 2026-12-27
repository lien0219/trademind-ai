package api

import (
	"context"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/mcp"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
)

// Match by durable identity only. Neither timestamps nor similar product URLs
// are reliable evidence that this particular review created a job.
func (a mcpActions) inspectJob(ctx context.Context, r mcp.Review) (string, string, error) {
	tx := a.products.DB.WithContext(ctx).Where("tenant_id = ? AND created_by = ?", r.TenantID, r.Owner)
	if r.ResultID != "" {
		tx = tx.Where("id = ?", r.ResultID)
	}
	switch r.Tool {
	case "create_collection_task":
		tx = tx.Model(&collect.CollectTask{})
		if r.ResultID == "" {
			tx = tx.Where("id = ?", r.ID)
		}
	case "process_product_image":
		tx = tx.Model(&aiproductimage.AIProductImageBatch{}).Where("idempotency_key = ?", "mcp:"+r.ID.String())
	case "generate_product_title", "generate_product_description":
		tx = tx.Model(&aiproducttext.AIProductTextBatch{}).Where("idempotency_key = ?", "mcp:"+r.ID.String())
	default:
		return "", "", errMCPAction
	}
	var fact struct {
		ID     uuid.UUID
		Status string
	}
	err := tx.Select("id,status").Take(&fact).Error
	return fact.ID.String(), fact.Status, err
}

func (a mcpActions) preview(c *gin.Context, r mcp.Review) (map[string]any, error) {
	out := map[string]any{"tool": r.Tool, "reviewId": r.ID, "stale": false}
	if r.Tool == "create_purchase_draft" {
		return a.previewPurchase(c.Request.Context(), r, out)
	}
	var in struct {
		ID, ProductID, ImageID                         uuid.UUID
		Title, Currency, OfferID, Operation, UpdatedAt string
		Description                                    *string
	}
	if err := json.Unmarshal(r.Payload, &in); err != nil {
		return nil, err
	}
	if r.Tool == "create_collection_task" {
		out["source"] = "1688"
		out["offerId"] = in.OfferID
		return out, nil
	}
	if r.Tool == "create_product_draft" {
		if in.Currency == "" {
			in.Currency = "CNY"
		}
		out["currency"] = in.Currency
	}
	if in.ID != uuid.Nil {
		in.ProductID = in.ID
	}
	if in.ProductID != uuid.Nil {
		row, err := a.products.Get(c, in.ProductID)
		if err != nil {
			return nil, err
		}
		out["productId"] = row.ID
		out["beforeTitle"] = row.Title
		if r.Tool == "update_product_draft" {
			var v struct{ UpdatedAt time.Time }
			if json.Unmarshal(r.Payload, &v) != nil {
				return nil, errMCPAction
			}
			out["stale"] = row.Status != product.StatusDraft || !row.UpdatedAt.Equal(v.UpdatedAt)
			if in.Description != nil {
				out["beforeDescription"] = row.Description
			}
		}
		if r.Tool == "process_product_image" {
			found := false
			for _, img := range row.Images {
				if img.ID == in.ImageID {
					found = true
				}
			}
			out["stale"] = !found
			out["imageId"] = in.ImageID
			out["operation"] = in.Operation
		}
	}
	if in.Title != "" {
		out["title"] = strings.TrimSpace(in.Title)
	}
	if in.Description != nil {
		out["description"] = strings.TrimSpace(*in.Description)
	}
	return out, nil
}

func (a mcpActions) previewPurchase(ctx context.Context, r mcp.Review, out map[string]any) (map[string]any, error) {
	var in procurement.CreateReplenishmentPurchaseOrderInput
	if err := json.Unmarshal(r.Payload, &in); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(in.Items))
	for _, i := range in.Items {
		ids = append(ids, i.ProductSKUID)
	}
	res, err := a.purchases.ListReplenishmentSuggestions(ctx, r.TenantID, procurement.ReplenishmentQuery{WarehouseID: in.WarehouseID, ProductSKUIDs: ids, Page: 1, PageSize: len(ids)})
	if err != nil {
		return nil, err
	}
	out["warehouse"] = res.WarehouseName
	out["supplierId"] = in.SupplierID
	lines := []map[string]any{}
	totals := map[string]string{}
	seen := map[uuid.UUID]bool{}
	for _, i := range in.Items {
		line := map[string]any{"lineId": strconv.Itoa(len(lines)), "sku": i.ProductSKUID, "quantity": i.Quantity, "blocked": true}
		matches := 0
		for _, row := range res.List {
			if row.ProductSKUID != i.ProductSKUID {
				continue
			}
			line["sku"] = row.SKUCode
			line["productTitle"] = row.ProductTitle
			line["status"] = row.Status
			for _, option := range row.SupplierOptions {
				if option.SupplierID != in.SupplierID || i.SupplierSKUID != nil && option.SupplierSKUID != *i.SupplierSKUID {
					continue
				}
				matches++
				line["supplier"] = option.SupplierName
				line["unitCostMinor"] = strconv.FormatInt(option.UnitCostMinor, 10)
				line["currency"] = option.Currency
				moq := max(option.MinOrderQty, 1)
				line["minOrderQty"] = moq
				line["blocked"] = seen[i.ProductSKUID] || !strings.EqualFold(row.SuggestionHash, i.SuggestionHash) || row.Deficit <= 0 || i.Quantity < row.Deficit || i.Quantity%moq != 0 || row.Status != "actionable" && row.Status != "blocked_supplier_selection"
				sub := new(big.Int).Mul(big.NewInt(int64(i.Quantity)), big.NewInt(option.UnitCostMinor))
				line["subtotalMinor"] = sub.String()
				prev, _ := new(big.Int).SetString(totals[option.Currency], 10)
				if prev != nil {
					sub.Add(sub, prev)
				}
				totals[option.Currency] = sub.String()
			}
		}
		seen[i.ProductSKUID] = true
		if matches != 1 {
			line["blocked"] = true
		}
		if line["blocked"] == true {
			out["stale"] = true
		}
		lines = append(lines, line)
	}
	if len(totals) != 1 {
		out["stale"] = true
	}
	if out["stale"] == false {
		out["totals"] = totals
	}
	out["lines"] = lines
	return out, nil
}
