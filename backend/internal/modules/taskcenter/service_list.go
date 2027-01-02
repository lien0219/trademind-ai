package taskcenter

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/customersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"gorm.io/gorm"
)

func (s *Service) listOneType(ctx context.Context, taskType string, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	switch taskType {
	case TaskTypeCollect:
		return s.listCollect(ctx, p, now, fetchLimit, cur)
	case TaskTypeImage:
		return s.listImage(ctx, p, now, fetchLimit, cur)
	case TaskTypeOrderSync:
		return s.listOrderSync(ctx, p, now, fetchLimit, cur)
	case TaskTypeCustomerMessageSync:
		return s.listCustomerSync(ctx, p, now, fetchLimit, cur)
	case TaskTypeProductPublish:
		return s.listProductPublish(ctx, p, now, fetchLimit, cur)
	case TaskTypeInventorySync:
		return s.listInventorySync(ctx, p, now, fetchLimit, cur)
	case TaskTypeAIText:
		return s.listAIProductText(ctx, p, now, fetchLimit, cur)
	case TaskTypeAIImage:
		return s.listAIProductImage(ctx, p, now, fetchLimit, cur)
	case TaskTypeCustomerFailure:
		return s.listCustomerFailures(ctx, p, now, fetchLimit, cur)
	default:
		return nil, gorm.ErrRecordNotFound
	}
}

func (s *Service) listCollect(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeCollect, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []collect.CollectTask
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	prodIDs := make([]uuid.UUID, 0)
	for i := range rows {
		if rows[i].ResultProductID != nil {
			prodIDs = append(prodIDs, *rows[i].ResultProductID)
		}
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeCollect, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapCollectTask(&rows[i], titles, ms, now))
	}
	return out, nil
}

func (s *Service) listImage(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeImage, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []imagetask.ImageTask
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	prodIDs := make([]uuid.UUID, 0)
	for i := range rows {
		if rows[i].ProductID != nil {
			prodIDs = append(prodIDs, *rows[i].ProductID)
		}
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeImage, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapImageTask(&rows[i], titles, ms, now))
	}
	return out, nil
}

// Keep the fields used by both sync mappers, including lease diagnostics.
// The list classifier reads only recoveryStatus from potentially large
// provider output. Preserve its JSON type so non-strings remain ignored.
func syncListColumns(q *gorm.DB, kind string) *gorm.DB {
	columns := "id, tenant_id, shop_id, platform, status, error_message, created_at, updated_at, started_at, finished_at, locked_by, locked_until, heartbeat_at, execution_id, lock_version"
	if kind == TaskTypeInventorySync {
		columns += ", product_id, product_sku_id, target_stock"
	} else {
		columns += ", mode"
	}
	if q.Dialector.Name() == "postgres" {
		return q.Select(columns + ", CASE WHEN jsonb_typeof(output -> 'recoveryStatus') = 'string' THEN jsonb_build_object('recoveryStatus', output -> 'recoveryStatus') END AS output")
	}
	return q.Select(columns + ", output")
}

func (s *Service) listOrderSync(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeOrderSync, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []ordersync.OrderSyncTask
	if err := syncListColumns(q, TaskTypeOrderSync).Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	shopIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		shopIDs = append(shopIDs, rows[i].ShopID)
	}
	names, err := s.batchShopNames(ctx, p.TenantID, shopIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeOrderSync, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapOrderSyncTask(&rows[i], names, ms, now))
	}
	return out, nil
}

func (s *Service) listCustomerSync(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeCustomerMessageSync, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []customersync.CustomerMessageSyncTask
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	shopIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		shopIDs = append(shopIDs, rows[i].ShopID)
	}
	names, err := s.batchShopNames(ctx, p.TenantID, shopIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeCustomerMessageSync, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapCustomerMessageSyncTask(&rows[i], names, ms, now))
	}
	return out, nil
}

func (s *Service) listProductPublish(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeProductPublish, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []productpublish.ProductPublishTask
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	shopIDs := make([]uuid.UUID, 0, len(rows))
	prodIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		shopIDs = append(shopIDs, rows[i].ShopID)
		prodIDs = append(prodIDs, rows[i].ProductID)
	}
	names, err := s.batchShopNames(ctx, p.TenantID, shopIDs)
	if err != nil {
		return nil, err
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeProductPublish, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapProductPublishTask(&rows[i], names, titles, ms, now))
	}
	return out, nil
}

func (s *Service) listInventorySync(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeInventorySync, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []inventory.InventorySyncTask
	if err := syncListColumns(q, TaskTypeInventorySync).Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	shopIDs := make([]uuid.UUID, 0, len(rows))
	prodIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		shopIDs = append(shopIDs, rows[i].ShopID)
		prodIDs = append(prodIDs, rows[i].ProductID)
	}
	names, err := s.batchShopNames(ctx, p.TenantID, shopIDs)
	if err != nil {
		return nil, err
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeInventorySync, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		out = append(out, mapInventorySyncTask(&rows[i], names, titles, ms, now))
	}
	return out, nil
}

func (s *Service) listAIProductText(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeAIText, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []aiproducttext.AIProductTextItem
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	prodIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		prodIDs = append(prodIDs, rows[i].ProductID)
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeAIText, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		dto := mapAIProductTextItem(&rows[i], titles, ms, now)
		dto.TenantID = p.TenantID
		out = append(out, dto)
	}
	return out, nil
}

func (s *Service) listAIProductImage(ctx context.Context, p ListFailureParams, now time.Time, fetchLimit int, cur TaskSourceCursor) ([]UnifiedTaskDTO, error) {
	q := s.sourceRows(ctx, TaskTypeAIImage, p, now)
	keyed, err := applySourceKeysetQuery(q, cur)
	if err != nil {
		return nil, err
	}
	if keyed == nil {
		return []UnifiedTaskDTO{}, nil
	}
	q = keyed

	var rows []aiproductimage.AIProductImageItem
	if err := q.Order("updated_at DESC, id DESC").Limit(fetchLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	prodIDs := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		prodIDs = append(prodIDs, rows[i].ProductID)
	}
	titles, err := s.batchProductTitles(ctx, p.TenantID, prodIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID.String()
	}
	ms, err := s.fetchMarks(ctx, p.TenantID, TaskTypeAIImage, ids)
	if err != nil {
		return nil, err
	}
	out := make([]UnifiedTaskDTO, 0, len(rows))
	for i := range rows {
		dto := mapAIProductImageItem(&rows[i], titles, ms, now)
		dto.TenantID = p.TenantID
		out = append(out, dto)
	}
	return out, nil
}
