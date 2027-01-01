package taskcenter

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"gorm.io/gorm"
)

// DashboardFailedCount is the open, unmarked normalizedStatus=failed subset.
// Do not run the paginated merge twice or count capped DTO samples. Non-shop
// sources follow passesUnifiedFilters: an explicit shop excludes those rows.
func (s *Service) DashboardFailedCount(ctx context.Context, p ListFailureParams) (int64, error) {
	if s == nil || s.DB == nil || !p.TenantScopeSet || p.TenantID < 0 {
		return 0, errors.New("taskcenter: missing dashboard scope")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if p.RestrictShopScope && len(p.AllowedShopIDs) == 0 {
		return 0, errors.New("taskcenter: missing dashboard shops")
	}
	counts, err := s.failedCounts(ctx, p)
	var total int64
	for _, n := range counts {
		total += n
	}
	return total, err
}

func (s *Service) failedCounts(ctx context.Context, p ListFailureParams) (map[string]int64, error) {
	union, args := s.failedSources(ctx, p, false)
	counts := map[string]int64{}
	if union == "" {
		return counts, nil
	}
	var rows []struct {
		Kind string
		N    int64
	}
	if err := s.DB.WithContext(ctx).Raw(union, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.N > 0 {
			counts[row.Kind] = row.N
		}
	}
	return counts, nil
}

// Only this filter subset is fully expressible before the DTO classifier.
// Keep advanced classification and cursor semantics on the existing route.
func (p ListFailureParams) dashboardFailures() bool {
	return p.TenantScopeSet && p.NormalizedStatus == NormFailed && !p.UseCursor && !p.IncludeMarked && !p.IncludeResolved && !p.RequireIgnored && !p.RequireHandled &&
		p.Status == "" && p.Keyword == "" && p.Severity == "" && p.RecoveryStatus == "" && p.FailureCategory == "" && (!p.RestrictShopScope || len(p.AllowedShopIDs) > 0)
}

func (s *Service) failedSources(ctx context.Context, p ListFailureParams, keys bool) (string, []any) {
	parts := make([]string, 0, 9)
	args := make([]any, 0, 9)
	for _, source := range []struct {
		kind, table string
		shop        bool
	}{
		{TaskTypeCollect, SourceTableCollectTasks, false},
		{TaskTypeImage, SourceTableImageTasks, false},
		{TaskTypeOrderSync, SourceTableOrderSyncTasks, true},
		{TaskTypeCustomerMessageSync, SourceTableCustomerMessageSyncTasks, true},
		{TaskTypeProductPublish, SourceTableProductPublishTasks, true},
		{TaskTypeInventorySync, SourceTableInventorySyncTasks, true},
		{TaskTypeAIText, SourceTableAIProductTextItems, false},
		{TaskTypeAIImage, SourceTableAIProductImageItems, false},
		{TaskTypeCustomerFailure, SourceTableCustomerFailureEvents, true},
	} {
		if p.TaskType != "" && !strings.EqualFold(p.TaskType, source.kind) {
			continue
		}
		if !source.shop && (p.ShopID != "" || p.Platform != "" && source.kind != TaskTypeCollect) {
			continue
		}
		tx := s.DB.WithContext(ctx).Table(source.table)
		switch source.kind {
		case TaskTypeAIText, TaskTypeAIImage:
			tx = tx.Where("product_id IN (SELECT id FROM products WHERE tenant_id = ? AND deleted_at IS NULL)", p.TenantID)
			if source.kind == TaskTypeAIText {
				tx = aiTextFailureRowFilter(tx.Model(&aiproducttext.AIProductTextItem{}), false)
			} else {
				tx = aiImageFailureRowFilter(tx.Model(&aiproductimage.AIProductImageItem{}), false)
			}
		case TaskTypeCustomerFailure:
			tx = customerFailureScope(tx, p).
				Where("status = ?", customerchat.FailureEventStatusOpen)
		default:
			tx = s.applyTenantListFilter(tx, p).Where("status = ?", NormFailed)
		}
		if source.shop {
			if p.RestrictShopScope && source.kind != TaskTypeCustomerFailure {
				tx = tx.Where("shop_id IN ?", p.AllowedShopIDs)
			}
			if p.ShopID != "" {
				tx = tx.Where("shop_id = ?", p.ShopID)
			}
			if p.Platform != "" {
				tx = tx.Where("LOWER(platform) = LOWER(?)", p.Platform)
			}
		} else if p.Platform != "" {
			tx = tx.Where("LOWER(TRIM(source)) = LOWER(?)", p.Platform)
		}
		tx = s.markedRows(s.applyTimeRange(tx, p), source.kind, "CAST("+source.table+".id AS text)", p)
		parts = append(parts, "?")
		if keys {
			tx = tx.Select("CAST(? AS text) AS kind, id, updated_at", source.kind)
		} else {
			tx = tx.Select("CAST(? AS text) AS kind, COUNT(*) AS n", source.kind)
		}
		args = append(args, tx)
	}
	return strings.Join(parts, " UNION ALL "), args
}

// Apply shop/status constraints before each LIMIT so denied tasks and
// retrying rows cannot displace a failure from the first page.
func (p ListFailureParams) filterDashboardSource(q *gorm.DB, kind string) *gorm.DB {
	if !p.dashboardFailures() {
		return q
	}
	if p.pageIDs != nil {
		q = q.Where("id IN ?", p.pageIDs)
	}
	switch kind {
	case TaskTypeAIImage, TaskTypeAIText, TaskTypeCustomerFailure:
		return q
	case TaskTypeCollect:
		if p.Platform != "" {
			q = q.Where("LOWER(TRIM(source))=LOWER(?)", p.Platform)
		}
	case TaskTypeImage:
	default:
		if p.RestrictShopScope {
			q = q.Where("shop_id IN ?", p.AllowedShopIDs)
		}
	}
	return q.Where("status = ?", NormFailed)
}

// Only deep pages need the global key slice. Hydrate at most one page using
// the normal source mappers, classification, and tenant/mark checks.
func (s *Service) failedPage(ctx context.Context, p ListFailureParams, offset int) ([]UnifiedTaskDTO, error) {
	union, args := s.failedSources(ctx, p, true)
	if union == "" {
		return []UnifiedTaskDTO{}, nil
	}
	var keys []struct{ Kind, ID string }
	args = append(args, p.PageSize, offset)
	if err := s.DB.WithContext(ctx).Raw("SELECT kind,id FROM ("+union+") keys_page ORDER BY updated_at DESC,id DESC,kind LIMIT ? OFFSET ?", args...).Scan(&keys).Error; err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	for _, key := range keys {
		ids[key.Kind] = append(ids[key.Kind], key.ID)
	}
	rows := make([]UnifiedTaskDTO, 0, len(keys))
	now := time.Now().UTC()
	for _, tt := range taskTypesFor(p) {
		if len(ids[tt]) == 0 {
			continue
		}
		p.pageIDs = ids[tt]
		part, err := s.listOneType(ctx, tt, p, now, len(p.pageIDs), TaskSourceCursor{SourceID: tt})
		if err != nil {
			return nil, err
		}
		for i := range part {
			applyClassification(&part[i])
			if passesUnifiedFilters(part[i], p) {
				rows = append(rows, part[i])
			}
		}
	}
	sortUnifiedDesc(rows)
	return rows, nil
}
