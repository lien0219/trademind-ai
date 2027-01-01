package orderexception

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Service aggregates cross-table order exceptions for the admin workbench.
type Service struct {
	DB     *gorm.DB
	Orders *order.Service
	Inv    *inventory.Service
}

type aggRow struct {
	exceptionType   string
	severity        string
	sourceType      string
	sourceID        uuid.UUID
	orderID         uuid.UUID
	orderItemID     *uuid.UUID
	platform        string
	shopID          *uuid.UUID
	orderNo         string
	externalOrderID string
	externalItemID  string
	externalSKUID   string
	skuCode         string
	skuName         string
	productID       string
	productSKUID    string
	productTitle    string
	localSKUCode    string
	quantity        int
	errorMessage    string
	suggestedAction string
	createdAt       time.Time
	updatedAt       time.Time
}

func applyTenant(tx *gorm.DB, tenantID *int64, column string) *gorm.DB {
	if tx == nil || tenantID == nil {
		return tx
	}
	column = strings.TrimSpace(column)
	if column == "" {
		column = "tenant_id"
	}
	return tx.Where(column+" = ?", *tenantID)
}

func derefTenant(tenantID *int64) int64 {
	if tenantID == nil {
		return 0
	}
	return *tenantID
}

// ListOrderExceptions aggregates exceptions from local tables (no platform HTTP).
func (s *Service) ListOrderExceptions(ctx context.Context, req ListOrderExceptionsRequest) (*ListOrderExceptionsResult, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("orderexception: unavailable")
	}
	page := req.Page
	if page < 1 {
		page = 1
	}
	ps := req.PageSize
	if ps < 1 {
		ps = 20
	}
	if ps > 100 {
		ps = 100
	}
	if req.TenantID == nil {
		if tc := security.FromContext(ctx); tc != nil {
			tid := tc.TenantID
			req.TenantID = &tid
		}
	}

	if req.TenantID == nil || *req.TenantID < 0 {
		return nil, errors.New("orderexception: missing scope")
	}
	if req.AllowedShopIDs != nil && len(req.AllowedShopIDs) == 0 {
		return &ListOrderExceptionsResult{List: []OrderExceptionDTO{}}, nil
	}
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (*ListOrderExceptionsResult, error) {
		svc := *s
		svc.DB = tx
		return svc.listPage(ctx, req, page, ps)
	})
}

func exceptionToDTO(r aggRow) OrderExceptionDTO {
	d := OrderExceptionDTO{
		ID:              r.sourceID.String(),
		ExceptionType:   r.exceptionType,
		Severity:        r.severity,
		SourceType:      r.sourceType,
		SourceID:        r.sourceID.String(),
		OrderID:         "",
		OrderNo:         r.orderNo,
		ExternalOrderID: r.externalOrderID,
		Platform:        r.platform,
		ShopID:          "",
		ShopName:        "",
		OrderItemID:     "",
		ExternalItemID:  r.externalItemID,
		ExternalSKUID:   r.externalSKUID,
		SKUCode:         r.skuCode,
		SKUName:         r.skuName,
		ProductID:       r.productID,
		ProductSKUID:    r.productSKUID,
		ProductTitle:    r.productTitle,
		LocalSKUCode:    r.localSKUCode,
		Quantity:        r.quantity,
		ErrorMessage:    r.errorMessage,
		SuggestedAction: r.suggestedAction,
		CreatedAt:       r.createdAt,
		UpdatedAt:       r.updatedAt,
		DetailURL:       fmt.Sprintf("/orders/exceptions/%s/%s", r.sourceType, r.sourceID.String()),
	}
	if r.orderID != uuid.Nil {
		d.OrderID = r.orderID.String()
		d.OrderURL = "/orders/" + r.orderID.String()
	}
	if r.sourceType == SourceOrderSyncTask {
		d.SyncTaskID = r.sourceID.String()
		d.TaskCenterURL = "/ops/task-center/failures?taskType=order_sync&keyword=" + r.sourceID.String()
		d.DetailURL = "/orders/sync-tasks?id=" + r.sourceID.String()
	} else if r.sourceType == SourceInventorySyncTask {
		d.SyncTaskID = r.sourceID.String()
		d.TaskCenterURL = "/ops/task-center/failures?taskType=inventory_sync&jumpId=" + r.sourceID.String()
		d.DetailURL = "/inventory/sync-tasks?id=" + r.sourceID.String()
		if r.productSKUID != "" {
			d.InventoryURL = "/inventory?productSkuId=" + r.productSKUID
		}
	} else if r.sourceType == SourceOrderInventoryEffect {
		d.DetailURL = "/inventory/deductions?orderId=" + r.orderID.String()
		d.TaskCenterURL = "/ops/task-center/failures?taskType=inventory_sync"
		if r.productSKUID != "" {
			d.InventoryURL = "/inventory?productSkuId=" + r.productSKUID
		}
	} else if r.orderID != uuid.Nil {
		d.DetailURL = "/orders/" + r.orderID.String()
		if r.orderItemID != nil {
			d.DetailURL += "?itemId=" + r.orderItemID.String()
		}
	}
	if r.shopID != nil && *r.shopID != uuid.Nil {
		d.ShopID = r.shopID.String()
	}
	if r.orderItemID != nil {
		d.OrderItemID = r.orderItemID.String()
	}
	return d
}

func clampExcMsg(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 520 {
		return s[:520] + "…"
	}
	return s
}

func (s *Service) GetOrderExceptionDetail(ctx context.Context, tenantID *int64, sourceType, sourceID string) (*OrderExceptionDTO, error) {
	id, err := uuid.Parse(strings.TrimSpace(sourceID))
	if err != nil || id == uuid.Nil {
		return nil, gorm.ErrRecordNotFound
	}
	keys, err := s.candidates(ctx, ListOrderExceptionsRequest{TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	keys = keys.Where("exc.source_type=? AND exc.source_id=?", strings.TrimSpace(sourceType), id)
	rows, err := s.hydrate(ctx, keys.Limit(1), *tenantID, true)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0].OrderExceptionDTO, nil
}

func (s *Service) UpsertMark(ctx context.Context, tenantID *int64, exceptionType, sourceType, sourceID, markType, remark string, admin *uuid.UUID) error {
	return s.recordMark(ctx, tenantID, exceptionType, sourceType, sourceID, markType, remark, admin, false)
}
func (s *Service) recordMark(ctx context.Context, tenantID *int64, exceptionType, sourceType, sourceID, markType, remark string, admin *uuid.UUID, afterBind bool) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("orderexception: unavailable")
	}
	if tenantID == nil || *tenantID < 0 || (markType != MarkHandled && markType != MarkIgnored) {
		return errors.New("invalid exception mark")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scoped := *s
		scoped.DB = tx
		return scoped.saveMark(ctx, tenantID, exceptionType, sourceType, sourceID, markType, remark, admin, afterBind)
	})
}

func (s *Service) saveMark(ctx context.Context, tenantID *int64, exceptionType, sourceType, sourceID, markType, remark string, admin *uuid.UUID, afterBind bool) error {
	oid, oiid, err := s.resolveOrderPointers(ctx, tenantID, sourceType, sourceID, true)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(strings.TrimSpace(sourceID))
	if err != nil {
		return err
	}
	if !afterBind {
		keys, err := s.candidates(ctx, ListOrderExceptionsRequest{TenantID: tenantID, ExceptionType: strings.TrimSpace(exceptionType)})
		if err != nil {
			return err
		}
		var n int64
		if err := s.countKeys(ctx, keys.Where("exc.source_type=? AND exc.source_id=?", strings.TrimSpace(sourceType), id), &n); err != nil {
			return err
		}
		if n != 1 || strings.TrimSpace(exceptionType) == "" {
			return gorm.ErrRecordNotFound
		}
	}
	now := time.Now().UTC()
	row := OrderExceptionMark{
		TenantID:      derefTenant(tenantID),
		ExceptionType: strings.TrimSpace(exceptionType),
		SourceType:    strings.TrimSpace(sourceType),
		SourceID:      id.String(),
		MarkType:      strings.TrimSpace(markType),
		OrderID:       oid,
		OrderItemID:   oiid,
		Remark:        strings.TrimSpace(remark),
		CreatedBy:     admin,
	}
	row.UpdatedAt = now
	row.CreatedAt = now

	opposite := MarkIgnored
	if markType == MarkIgnored {
		opposite = MarkHandled
	}
	markTx := applyTenant(s.DB.WithContext(ctx), tenantID, "tenant_id")
	if err := markTx.
		Where("exception_type = ? AND source_type = ? AND source_id = ? AND mark_type = ?", row.ExceptionType, row.SourceType, row.SourceID, opposite).
		Delete(&OrderExceptionMark{}).Error; err != nil {
		return err
	}

	var existing OrderExceptionMark
	markTx = applyTenant(s.DB.WithContext(ctx), tenantID, "tenant_id")
	err = markTx.
		Where("exception_type = ? AND source_type = ? AND source_id = ? AND mark_type = ?", row.ExceptionType, row.SourceType, row.SourceID, row.MarkType).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return s.DB.WithContext(ctx).Create(&row).Error
	}
	if err != nil {
		return err
	}
	return applyTenant(s.DB.WithContext(ctx), tenantID, "tenant_id").Model(&existing).Updates(map[string]any{
		"remark":        row.Remark,
		"updated_at":    now,
		"created_by":    admin,
		"order_id":      oid,
		"order_item_id": oiid,
	}).Error
}

func (s *Service) DeleteMarks(ctx context.Context, tenantID *int64, sourceType, sourceID string) error {
	if tenantID == nil || *tenantID < 0 {
		return gorm.ErrRecordNotFound
	}
	id, err := uuid.Parse(strings.TrimSpace(sourceID))
	if err != nil || id == uuid.Nil {
		return gorm.ErrRecordNotFound
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scoped := *s
		scoped.DB = tx
		if _, _, err := scoped.resolveOrderPointers(ctx, tenantID, sourceType, id.String(), true); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		return tx.Where("tenant_id = ? AND source_type = ? AND source_id = ?", *tenantID, strings.TrimSpace(sourceType), id.String()).Delete(&OrderExceptionMark{}).Error
	})
}

func (s *Service) resolveOrderPointers(ctx context.Context, tenantID *int64, sourceType, sourceID string, lock bool) (*uuid.UUID, *uuid.UUID, error) {
	if tenantID == nil {
		return nil, nil, gorm.ErrRecordNotFound
	}
	db := s.DB.WithContext(ctx)
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}).Session(&gorm.Session{})
	}
	sid, err := uuid.Parse(strings.TrimSpace(sourceID))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid sourceId")
	}
	st := strings.TrimSpace(sourceType)
	switch st {
	case SourceOrderItemSKUMatch:
		var m order.OrderItemSKUMatch
		tx := db.Where("order_item_sku_matches.id = ?", sid)
		if tenantID != nil {
			tx = tx.Joins("JOIN order_items oi ON oi.id=order_item_sku_matches.order_item_id AND oi.order_id=order_item_sku_matches.order_id JOIN orders ON orders.id = order_item_sku_matches.order_id AND orders.tenant_id = ? AND orders.deleted_at IS NULL", *tenantID)
		}
		if err := tx.First(&m).Error; err != nil {
			return nil, nil, err
		}
		oiid := m.OrderItemID
		return &m.OrderID, &oiid, nil
	case SourceOrderItem:
		var oi order.OrderItem
		tx := db.Where("order_items.id = ?", sid)
		if tenantID != nil {
			tx = tx.Joins("JOIN orders ON orders.id = order_items.order_id AND orders.tenant_id = ? AND orders.deleted_at IS NULL", *tenantID)
		}
		if err := tx.First(&oi).Error; err != nil {
			return nil, nil, err
		}
		oid := oi.OrderID
		iid := oi.ID
		return &oid, &iid, nil
	case SourceOrderInventoryEffect:
		var e inventory.OrderInventoryEffect
		tx := applyTenant(db.Where("id = ?", sid), tenantID, "tenant_id")
		if err := tx.First(&e).Error; err != nil {
			return nil, nil, err
		}
		oiid := e.OrderItemID
		return &e.OrderID, &oiid, nil
	case SourceInventorySyncTask:
		var task inventory.InventorySyncTask
		tx := applyTenant(db.Where("id = ?", sid), tenantID, "tenant_id")
		if err := tx.First(&task).Error; err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	case SourceOrderSyncTask:
		var task ordersync.OrderSyncTask
		tx := applyTenant(db.Where("id = ?", sid), tenantID, "tenant_id")
		if err := tx.First(&task).Error; err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	default:
		return nil, nil, fmt.Errorf("unsupported sourceType")
	}
}

// ResolveOrderItemForBind maps an exception source to an order line id when bind-sku applies.
func (s *Service) ResolveOrderItemForBind(ctx context.Context, tenantID *int64, sourceType, sourceID string) (uuid.UUID, error) {
	_, oiid, err := s.resolveOrderPointers(ctx, tenantID, sourceType, sourceID, false)
	if err != nil {
		return uuid.Nil, err
	}
	if oiid == nil {
		return uuid.Nil, fmt.Errorf("bind-sku not applicable for this exception source")
	}
	return *oiid, nil
}

// DashboardSummary returns open-exception counts for the board (read-only).
func (s *Service) DashboardSummary(ctx context.Context, tenantID *int64, platform, shopID string, start, end *time.Time) (ExceptionSummaryDTO, error) {
	result, err := s.OpenSummary(ctx, ListOrderExceptionsRequest{TenantID: tenantID, Platform: platform, ShopID: shopID, Start: start, End: end}, false)
	return result.Counts, err
}
