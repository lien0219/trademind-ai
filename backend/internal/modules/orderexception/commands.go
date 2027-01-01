package orderexception

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
)

// Commands bundles writes orchestrating existing order/inventory services.
type Commands struct {
	Svc    *Service
	Orders *order.Service
	Inv    *inventory.Service
}

// BindSKU binds a local SKU via order.Service then optionally deducts / syncs like POST /order-items/:id/bind-sku.
func (c *Commands) BindSKU(ctx context.Context, tenantID int64, sourceType, sourceID string, body BindSKURequest, admin *uuid.UUID) (map[string]any, error) {
	if c == nil || c.Svc == nil || c.Orders == nil || c.Inv == nil || c.Orders.DB == nil {
		return nil, fmt.Errorf("orderexception bind unavailable")
	}
	detail, err := c.Svc.GetOrderExceptionDetail(ctx, &tenantID, sourceType, sourceID)
	if err != nil {
		return nil, err
	}
	if kind := strings.TrimSpace(body.ExceptionType); kind != "" && kind != detail.ExceptionType {
		return nil, fmt.Errorf("exception type changed")
	}
	itemID, err := uuid.Parse(detail.OrderItemID)
	if err != nil || itemID == uuid.Nil {
		return nil, fmt.Errorf("invalid exception item")
	}
	skuID, err := uuid.Parse(strings.TrimSpace(body.ProductSKUID))
	if err != nil {
		return nil, fmt.Errorf("invalid productSkuId")
	}
	pol, err := c.Inv.InventoryPolicy(ctx)
	if err != nil {
		return nil, err
	}
	var line order.OrderItem
	if err := c.Orders.DB.WithContext(ctx).
		Joins("JOIN orders ON orders.id = order_items.order_id AND orders.tenant_id = ? AND orders.deleted_at IS NULL", tenantID).
		First(&line, "order_items.id = ?", itemID).Error; err != nil {
		return nil, fmt.Errorf("order item not found")
	}
	has, err := c.Inv.HasSuccessfulOrderDeduction(ctx, line.OrderID)
	if err != nil {
		return nil, err
	}
	if has && !pol.AllowManualSKUBindAfterDeduct {
		return nil, fmt.Errorf("manual sku bind after deduct is disabled in settings")
	}

	if _, err := c.Orders.BindOrderItemSKU(ctx, order.BindOrderItemSKUInput{
		OrderItemID:         itemID,
		ProductSKUID:        skuID,
		TenantID:            &tenantID,
		CandidateConfidence: body.CandidateConfidence,
		CandidateSource:     strings.TrimSpace(body.CandidateSource),
	}, admin); err != nil {
		return nil, err
	}

	out := map[string]any{"bind": "ok"}
	autoMark := body.AutoMarkHandled == nil || *body.AutoMarkHandled

	deduct := body.DeductInventory == nil || *body.DeductInventory
	syncPlat := body.SyncInventory != nil && *body.SyncInventory

	if deduct {
		sum, derr := c.Inv.DeductInventoryForOrder(ctx, line.OrderID, inventory.OrderInventoryOptions{
			Reason:        "exception_workbench_bind",
			SyncPlatforms: syncPlat,
			CreatedBy:     admin,
			TenantID:      &tenantID,
		})
		out["inventoryDeduction"] = sum
		if derr != nil {
			if errors.Is(derr, inventory.ErrInsufficientSKUStock) {
				out["inventoryDeductionError"] = derr.Error()
				return out, nil
			}
			return nil, derr
		}
		if autoMark && strings.TrimSpace(body.ExceptionType) != "" {
			c.markBound(ctx, tenantID, body.ExceptionType, sourceType, sourceID, "bind-sku + deduct ok", admin)
		}
		return out, nil
	}

	if syncPlat {
		var sku product.ProductSKU
		skuTx := c.Inv.DB.WithContext(ctx).Joins("JOIN products ON products.id = product_skus.product_id AND products.deleted_at IS NULL").Where("product_skus.id = ?", skuID).Where("products.tenant_id = ?", tenantID)
		if err := skuTx.First(&sku).Error; err != nil {
			return nil, err
		}
		st := 0
		if sku.Stock != nil {
			st = *sku.Stock
		}
		if _, err := c.Inv.CreateInventorySyncTasksForSKUStock(ctx, sku.ProductID, sku.ID, st, admin); err != nil {
			return nil, err
		}
		out["inventorySyncTasks"] = "enqueued"
	}

	if autoMark && strings.TrimSpace(body.ExceptionType) != "" {
		c.markBound(ctx, tenantID, body.ExceptionType, sourceType, sourceID, "bind-sku ok", admin)
	}
	return out, nil
}

// RetryDeduct calls DeductInventoryForOrder for an exception-bearing order line / effect source.
func (c *Commands) RetryDeduct(ctx context.Context, tenantID int64, sourceType, sourceID string, syncPlatforms bool, admin *uuid.UUID) (*inventory.DeductionSummary, error) {
	if c == nil || c.Svc == nil || c.Inv == nil {
		return nil, fmt.Errorf("orderexception retry unavailable")
	}
	orderID, err := c.resolveOrderID(ctx, tenantID, sourceType, sourceID)
	if err != nil {
		return nil, err
	}
	return c.Inv.DeductInventoryForOrder(ctx, orderID, inventory.OrderInventoryOptions{
		Reason:        "exception_workbench_retry",
		SyncPlatforms: syncPlatforms,
		CreatedBy:     admin,
		TenantID:      &tenantID,
	})
}

func (c *Commands) resolveOrderID(ctx context.Context, tenantID int64, sourceType, sourceID string) (uuid.UUID, error) {
	st := strings.TrimSpace(sourceType)
	switch st {
	case SourceOrderItemSKUMatch, SourceOrderItem, SourceOrderInventoryEffect:
		oid, _, err := c.Svc.resolveOrderPointers(ctx, &tenantID, st, sourceID, false)
		if err != nil || oid == nil {
			return uuid.Nil, err
		}
		return *oid, nil
	case SourceInventorySyncTask:
		return uuid.Nil, fmt.Errorf("retry deduct does not apply to inventory_sync_task sources")
	default:
		return uuid.Nil, fmt.Errorf("unsupported sourceType")
	}
}

// RetryInventorySync enqueues retry for a failed inventory_sync_tasks row.
func (c *Commands) RetryInventorySync(cctx *gin.Context, taskID uuid.UUID, admin *uuid.UUID) (*inventory.TaskDTO, error) {
	if c == nil || c.Inv == nil {
		return nil, fmt.Errorf("inventory unavailable")
	}
	return c.Inv.RetryInventorySyncTask(cctx, taskID, admin)
}

// A successful bind can remove the source from the open set. Never tell
// the operator to replay the inventory change if only its annotation failed.
func (c *Commands) markBound(ctx context.Context, tenant int64, kind, source, id, note string, admin *uuid.UUID) {
	if err := c.Svc.recordMark(ctx, &tenant, strings.TrimSpace(kind), source, id, MarkHandled, note, admin, true); err != nil {
		slog.WarnContext(ctx, "order exception annotation failed", "operation", "bind_sku")
	}
}
