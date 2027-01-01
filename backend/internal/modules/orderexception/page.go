package orderexception

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

const exceptionOrder = "exc.updated_at DESC, exc.source_id DESC, exc.source_type DESC, exc.kind DESC"

type pageRow struct {
	OrderExceptionDTO
	stamp string
}

func (s *Service) listPage(ctx context.Context, req ListOrderExceptionsRequest, page, size int) (*ListOrderExceptionsResult, error) {
	keys, err := s.candidates(ctx, req)
	if err != nil {
		return nil, err
	}
	summary, err := countOpen(filterMarks(keys.Session(&gorm.Session{}), *req.TenantID, false, false), false)
	if err != nil {
		return nil, err
	}
	out := &ListOrderExceptionsResult{Summary: summary.Counts, List: []OrderExceptionDTO{}}
	handled := req.Handled != nil && *req.Handled
	ignored := req.Ignored != nil && *req.Ignored
	marked := handled || ignored
	keys = filterMarks(keys, *req.TenantID, handled, ignored)
	switch strings.ToLower(req.Severity) {
	case "":
	case SeverityHigh:
		keys = keys.Where("exc.kind IN ?", []string{TypeSKUUnmatched, TypeInsufficientStock, TypeInventoryDeductFailed, TypeOrderSyncPartialFailed})
	case SeverityMedium:
		keys = keys.Where("exc.kind IN ?", []string{TypeSKUAmbiguous, TypeInventoryRestoreFailed, TypeInventorySyncFailed})
	default:
		return out, nil
	}
	keyword := strings.ToLower(strings.TrimSpace(req.Keyword))
	if keyword == "" {
		out.Total = summary.Counts.TotalOpen
		if marked || req.Severity != "" {
			if err := s.countKeys(ctx, keys, &out.Total); err != nil {
				return nil, err
			}
		}
		if out.Total == 0 || int64(page-1) > (out.Total-1)/int64(size) {
			return out, nil
		}
		rows, err := s.hydrate(ctx, keys.Order(exceptionOrder).Limit(size).Offset((page-1)*size), *req.TenantID, marked)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out.List = append(out.List, r.OrderExceptionDTO)
		}
		return out, nil
	}
	// The historical keyword includes localized fallback messages and the
	// clipped error. Search the same rendered fields in bounded keyset windows.
	const batch = 128
	var last *pageRow
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		window := keys.Session(&gorm.Session{}).Order(exceptionOrder).Limit(batch)
		if last != nil {
			var stamp any = last.UpdatedAt
			if keys.Dialector.Name() == "sqlite" {
				stamp = last.stamp
			}
			window = window.Where("(exc.updated_at,exc.source_id,exc.source_type,exc.kind)<(?,?,?,?)", stamp, last.SourceID, last.SourceType, last.ExceptionType)
		}
		rows, err := s.hydrate(ctx, window, *req.TenantID, marked)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			fields := []string{r.OrderNo, r.ExternalOrderID, r.ExternalItemID, r.ExternalSKUID, r.SKUCode, r.ProductTitle, r.LocalSKUCode, r.ErrorMessage}
			if !strings.Contains(strings.ToLower(strings.Join(fields, " ")), keyword) {
				continue
			}
			if out.Total/int64(size) == int64(page-1) {
				out.List = append(out.List, r.OrderExceptionDTO)
			}
			out.Total++
		}
		if len(rows) < batch {
			return out, nil
		}
		last = &rows[len(rows)-1]
	}
}

func (s *Service) countKeys(ctx context.Context, keys *gorm.DB, count *int64) error {
	return s.DB.WithContext(ctx).Raw("SELECT COUNT(*) FROM (?) AS matched", keys.Session(&gorm.Session{}).Select("1")).Scan(count).Error
}

type exceptionFact struct {
	Kind, SourceType, Platform, Stamp                            string
	SourceID, OrderID                                            uuid.UUID
	ItemID, ShopID                                               *uuid.UUID
	CreatedAt, UpdatedAt                                         repository.ReadTime
	ShopName, OrderNo, ExternalOrderID, ExternalItemID           string
	ExternalSKUID                                                string `gorm:"column:external_sku_id"`
	SKUCode, SellerSKU, ProductTitle, LocalSKUCode, ErrorMessage string
	ProductID                                                    uuid.UUID
	ProductSKUID                                                 uuid.UUID `gorm:"column:product_sku_id"`
	Quantity                                                     int
	Handled, Ignored                                             bool
}

// Page before enriching. Each join is on a primary key and constrained to
// the source owner. Never fetch task inputs or customer data.
func (s *Service) hydrate(ctx context.Context, keys *gorm.DB, tenant int64, marked bool) ([]pageRow, error) {
	const fields = `exc.*, CAST(exc.updated_at AS text) AS stamp,sh.shop_name,o.order_no,o.external_order_id,
    CASE WHEN exc.kind='sku_ambiguous' THEN m.external_item_id ELSE oi.external_item_id END AS external_item_id,
    CASE WHEN exc.kind='sku_ambiguous' THEN m.external_sku_id ELSE oi.external_sku_id END AS external_sku_id,
    CASE WHEN exc.kind='sku_ambiguous' THEN m.sku_code ELSE oi.sku_code END AS sku_code,
    CASE WHEN exc.kind='sku_ambiguous' THEN m.seller_sku ELSE oi.seller_sku END AS seller_sku,
    COALESCE(e.quantity,oi.quantity) AS quantity,
    CASE WHEN inv.id IS NOT NULL THEN p.title ELSE oi.product_title END AS product_title,
    CASE WHEN p.id IS NOT NULL THEN sk.sku_code END AS local_sku_code,
    COALESCE(e.error_message,inv.error_message,os.error_message) AS error_message,
    inv.product_id,COALESCE(e.product_sku_id,inv.product_sku_id) AS product_sku_id`
	const joins = ` FROM (?) AS exc
    LEFT JOIN shops sh ON sh.id=exc.shop_id AND sh.tenant_id=? AND sh.deleted_at IS NULL
    LEFT JOIN orders o ON o.id=exc.order_id AND o.tenant_id=? AND o.deleted_at IS NULL
    LEFT JOIN order_items oi ON oi.id=exc.item_id AND oi.order_id=o.id
    LEFT JOIN order_item_sku_matches m ON m.id=exc.source_id AND exc.source_type=? AND m.order_id=o.id AND m.order_item_id=oi.id AND m.deleted_at IS NULL
    LEFT JOIN order_inventory_effects e ON e.id=exc.source_id AND exc.source_type=? AND e.tenant_id=? AND e.order_id=o.id
    LEFT JOIN inventory_sync_tasks inv ON inv.id=exc.source_id AND exc.source_type=? AND inv.tenant_id=?
    LEFT JOIN order_sync_tasks os ON os.id=exc.source_id AND exc.source_type=? AND os.tenant_id=?
    LEFT JOIN product_skus sk ON sk.id=COALESCE(e.product_sku_id,inv.product_sku_id) AND (inv.id IS NULL OR sk.product_id=inv.product_id)
    LEFT JOIN products p ON p.id=sk.product_id AND p.tenant_id=? AND p.deleted_at IS NULL
    ORDER BY ` + exceptionOrder
	projection := "SELECT " + fields
	var args []any
	if marked {
		projection += ", EXISTS (" + markSQL + " AND mark.mark_type=?) AS handled, EXISTS (" + markSQL + " AND mark.mark_type=?) AS ignored"
		args = append(args, tenant, MarkHandled, tenant, MarkIgnored)
	}
	args = append(args, keys.Select("exc.*"), tenant, tenant, SourceOrderItemSKUMatch, SourceOrderInventoryEffect, tenant, SourceInventorySyncTask, tenant, SourceOrderSyncTask, tenant, tenant)
	var facts []exceptionFact
	if err := s.DB.WithContext(ctx).Raw(projection+joins, args...).Scan(&facts).Error; err != nil {
		return nil, err
	}
	rows := make([]pageRow, 0, len(facts))
	for _, f := range facts {
		r, err := f.toRow()
		if err != nil {
			return nil, err
		}
		dto := exceptionToDTO(r)
		dto.ShopName = strings.TrimSpace(f.ShopName)
		dto.Handled, dto.Ignored, dto.Status = f.Handled, f.Ignored, StatusOpen
		if f.Handled {
			dto.Status = StatusHandled
		} else if f.Ignored {
			dto.Status = StatusIgnored
		}
		rows = append(rows, pageRow{dto, f.Stamp})
	}
	return rows, nil
}

func (f exceptionFact) toRow() (aggRow, error) {
	r := aggRow{exceptionType: f.Kind, sourceType: f.SourceType, sourceID: f.SourceID, orderID: f.OrderID, orderItemID: f.ItemID, shopID: f.ShopID,
		platform: strings.TrimSpace(f.Platform), orderNo: strings.TrimSpace(f.OrderNo), externalOrderID: strings.TrimSpace(f.ExternalOrderID),
		externalItemID: strings.TrimSpace(f.ExternalItemID), externalSKUID: strings.TrimSpace(f.ExternalSKUID), skuCode: strings.TrimSpace(f.SKUCode),
		productTitle: strings.TrimSpace(f.ProductTitle), localSKUCode: strings.TrimSpace(f.LocalSKUCode), quantity: f.Quantity,
		errorMessage: clampExcMsg(f.ErrorMessage), createdAt: time.Time(f.CreatedAt), updatedAt: time.Time(f.UpdatedAt), severity: SeverityHigh}
	if f.ProductSKUID != uuid.Nil && f.ProductSKUID != inventory.NilInventorySKUUID {
		r.productSKUID = f.ProductSKUID.String()
	}
	if r.skuCode == "" && (f.Kind == TypeSKUAmbiguous || f.Kind == TypeSKUUnmatched) {
		r.skuCode = strings.TrimSpace(f.SellerSKU)
	}
	switch f.Kind {
	case TypeSKUUnmatched:
		r.suggestedAction = "请人工绑定本地 SKU，绑定后可重新扣减库存。"
	case TypeSKUAmbiguous:
		r.severity = SeverityMedium
		r.suggestedAction = "请确认候选 SKU 后人工绑定。"
	case TypeInventoryRestoreFailed:
		r.severity = SeverityMedium
		r.suggestedAction = "请核对库存流水与订单状态，必要时人工恢复或重试。"
	case TypeInsufficientStock, TypeInventoryDeductFailed:
		r.suggestedAction = "请检查本地库存，调整库存后重新扣减。"
	case TypeInventorySyncFailed:
		r.severity = SeverityMedium
		r.errorMessage = clampExcMsg(inventory.SyncDiagnostic(f.ErrorMessage))
		r.productID = f.ProductID.String()
		r.suggestedAction = "请检查平台库存同步配置或在库存同步任务页重试。"
		if inventory.SyncNeedsReview(f.ErrorMessage) {
			r.suggestedAction = "请先核对同一刊登的历史任务和平台库存。"
		}
	case TypeOrderSyncPartialFailed:
		r.errorMessage = strings.TrimSpace(f.ErrorMessage)
		if r.errorMessage == "" {
			r.errorMessage = "订单同步部分成功：存在失败页，请查看同步任务详情并重试失败页"
		}
		r.suggestedAction = "打开同步任务详情，查看失败页列表并重试失败页；或在失败任务中心处理"
	default:
		return aggRow{}, errors.New("unknown order exception source")
	}
	return r, nil
}
