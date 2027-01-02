package orderexception

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// Shared with the list. Each source has a unique id (one current match per
// order item), and the mark key includes both exception and source type.
const unmatchedFrom = `FROM order_items oi
JOIN orders o ON o.id = oi.order_id AND o.deleted_at IS NULL
LEFT JOIN order_item_sku_matches m ON m.order_item_id = oi.id AND m.order_id=o.id AND m.deleted_at IS NULL
WHERE LOWER(TRIM(o.platform)) NOT IN ('', 'manual')
  AND (
    (oi.product_sku_id IS NULL OR oi.product_sku_id = '00000000-0000-0000-0000-000000000000')
    OR m.match_status IN ('unmatched','skipped')
  )
  AND (m.id IS NULL OR m.match_status <> 'ambiguous')
`
const deductedSKU = `EXISTS (
			SELECT 1 FROM order_inventory_effects oie
			WHERE oie.product_sku_id = inventory_sync_tasks.product_sku_id
			  AND oie.tenant_id = inventory_sync_tasks.tenant_id
			  AND oie.effect_type = ?
			  AND oie.status = ?
		)`

type OpenResult struct {
	Counts ExceptionSummaryDTO
	Latest *time.Time
}

// OpenSummary projects only keys, filter columns and times. No per-order,
// per-item or shop lookups, and no materialization of the exception list.
func (s *Service) OpenSummary(ctx context.Context, req ListOrderExceptionsRequest, withLatest bool) (OpenResult, error) {
	var out OpenResult
	if s == nil || s.DB == nil || req.TenantID == nil || *req.TenantID < 0 {
		return out, errors.New("orderexception: missing dashboard scope")
	}
	if req.AllowedShopIDs != nil && len(req.AllowedShopIDs) == 0 {
		return out, nil
	}
	tx, err := s.candidates(ctx, req)
	if err != nil {
		return out, err
	}
	tx = filterMarks(tx, *req.TenantID, false, false)
	return countOpen(tx, withLatest)
}

func (s *Service) candidates(ctx context.Context, req ListOrderExceptionsRequest) (*gorm.DB, error) {
	if req.TenantID == nil || *req.TenantID < 0 {
		return nil, errors.New("orderexception: missing scope")
	}
	tenant := *req.TenantID
	const candidates = `(
 SELECT CAST(? AS text) AS kind, CASE WHEN m.id IS NULL THEN CAST(? AS text) ELSE CAST(? AS text) END AS source_type,
 COALESCE(m.id,oi.id) AS source_id, o.shop_id, o.platform, COALESCE(m.created_at,oi.created_at) AS created_at, COALESCE(m.updated_at,oi.updated_at) AS updated_at,o.id AS order_id,oi.id AS item_id
 ` + unmatchedFrom + ` AND o.tenant_id = ?
 UNION ALL
 SELECT ?, ?, m.id, o.shop_id,m.platform,m.created_at,m.updated_at,o.id,m.order_item_id FROM order_item_sku_matches m
 JOIN orders o ON o.id=m.order_id AND o.deleted_at IS NULL
 WHERE o.tenant_id=? AND m.deleted_at IS NULL AND m.match_status=?
 UNION ALL
 SELECT CASE WHEN e.effect_type=? THEN CAST(? AS text) WHEN LOWER(e.error_message) LIKE '%insufficient%' THEN CAST(? AS text) ELSE CAST(? AS text) END,
 ?,e.id,o.shop_id,o.platform,e.created_at,e.updated_at,o.id,e.order_item_id FROM order_inventory_effects e
 JOIN orders o ON o.id=e.order_id AND o.tenant_id=e.tenant_id AND o.deleted_at IS NULL
 WHERE e.tenant_id=? AND e.status=? AND e.effect_type IN ?
 UNION ALL
 SELECT ?,?,id,shop_id,platform,created_at,updated_at,NULL,NULL FROM inventory_sync_tasks
 WHERE tenant_id=? AND status=? AND product_sku_id IS NOT NULL AND ` + deductedSKU + `
 UNION ALL
 SELECT ?,?,id,shop_id,platform,created_at,updated_at,NULL,NULL FROM order_sync_tasks WHERE tenant_id=? AND status=?
 ) AS exc`
	tx := s.DB.WithContext(ctx).Table(candidates,
		TypeSKUUnmatched, SourceOrderItem, SourceOrderItemSKUMatch, tenant,
		TypeSKUAmbiguous, SourceOrderItemSKUMatch, tenant, order.MatchStatusAmbiguous,
		inventory.EffectTypeRestore, TypeInventoryRestoreFailed, TypeInsufficientStock, TypeInventoryDeductFailed,
		SourceOrderInventoryEffect, tenant, inventory.InventoryEffectFailed, []string{inventory.EffectTypeReserve, inventory.EffectTypeDeduct, inventory.EffectTypeRestore},
		TypeInventorySyncFailed, SourceInventorySyncTask, tenant, inventory.StatusFailed, inventory.EffectTypeDeduct, inventory.InventoryEffectSuccess,
		TypeOrderSyncPartialFailed, SourceOrderSyncTask, tenant, ordersync.StatusPartialSuccess)
	if req.AllowedShopIDs != nil {
		tx = tx.Where("exc.shop_id IN ?", repository.UUIDSet(tx, req.AllowedShopIDs))
	}
	if raw := strings.TrimSpace(req.ShopID); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return nil, errors.New("orderexception: invalid shop")
		}
		tx = tx.Where("exc.shop_id = ?", id)
	}
	if p := strings.TrimSpace(req.Platform); p != "" {
		tx = tx.Where("LOWER(exc.platform) = ?", strings.ToLower(p))
	}
	if req.Start != nil {
		tx = tx.Where("exc.created_at >= ?", *req.Start)
	}
	if req.End != nil {
		tx = tx.Where("exc.created_at <= ?", *req.End)
	}
	if req.ExceptionType != "" {
		tx = tx.Where("exc.kind=?", req.ExceptionType)
	}
	if req.OrderID != "" {
		id, err := uuid.Parse(strings.TrimSpace(req.OrderID))
		if err != nil || id == uuid.Nil {
			return nil, errors.New("orderexception: invalid order")
		}
		tx = tx.Where("exc.order_id=?", id)
	}
	return tx, nil
}

const markSQL = "SELECT 1 FROM order_exception_marks mark WHERE mark.tenant_id=? AND mark.exception_type=exc.kind AND mark.source_type=exc.source_type AND mark.source_id=CAST(exc.source_id AS text)"

func filterMarks(tx *gorm.DB, tenant int64, handled, ignored bool) *gorm.DB {
	if !handled && !ignored {
		return tx.Where("NOT EXISTS ("+markSQL+" AND mark.mark_type IN ?)", tenant, []string{MarkHandled, MarkIgnored})
	}
	if handled {
		tx = tx.Where("EXISTS ("+markSQL+" AND mark.mark_type=?)", tenant, MarkHandled)
	}
	if ignored {
		tx = tx.Where("EXISTS ("+markSQL+" AND mark.mark_type=?)", tenant, MarkIgnored)
	}
	return tx
}

func countOpen(tx *gorm.DB, withLatest bool) (OpenResult, error) {
	var out OpenResult
	projection := "exc.kind, COUNT(*) AS n"
	if withLatest {
		projection += ", MAX(exc.updated_at) AS latest"
	}
	var rows []struct {
		Kind   string
		N      int64
		Latest *repository.ReadTime
	}
	if err := tx.Select(projection).Group("exc.kind").Scan(&rows).Error; err != nil {
		return out, err
	}
	sum := &out.Counts
	for _, row := range rows {
		if row.Latest != nil && (out.Latest == nil || time.Time(*row.Latest).After(*out.Latest)) {
			out.Latest = (*time.Time)(row.Latest)
		}
		sum.TotalOpen += row.N
		switch row.Kind {
		case TypeSKUUnmatched:
			sum.SKUUnmatched = row.N
		case TypeSKUAmbiguous:
			sum.SKUAmbiguous = row.N
		case TypeInsufficientStock:
			sum.InsufficientStock = row.N
		case TypeInventoryDeductFailed:
			sum.InventoryDeductFailed = row.N
		case TypeInventoryRestoreFailed:
			sum.InventoryRestoreFailed = row.N
		case TypeInventorySyncFailed:
			sum.InventorySyncFailed = row.N
		case TypeOrderSyncPartialFailed:
			sum.OrderSyncPartial = row.N
		}
	}
	return out, nil
}
