package taskcenter

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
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
	p.NormalizedStatus = NormFailed
	for _, kind := range taskTypesFor(p) {
		if !sourceApplicable(kind, p) {
			continue
		}
		tx := s.sourceRows(ctx, kind, p, time.Time{})
		parts = append(parts, "?")
		if keys {
			tx = tx.Select("CAST(? AS text) AS kind, id, updated_at", kind)
		} else {
			tx = tx.Select("CAST(? AS text) AS kind, COUNT(*) AS n", kind)
		}
		args = append(args, tx)
	}
	return strings.Join(parts, " UNION ALL "), args
}

func sourceApplicable(kind string, p ListFailureParams) bool {
	switch kind {
	case TaskTypeAIText, TaskTypeAIImage, TaskTypeImage:
		return p.ShopID == "" && p.Platform == ""
	case TaskTypeCollect:
		return p.ShopID == ""
	}
	return true
}

// table is drawn only from the fixed task-type whitelist.
func (s *Service) sourceRows(ctx context.Context, kind string, p ListFailureParams, now time.Time) *gorm.DB {
	table := sourceTableForType(kind)
	tx := s.applyTimeRange(s.DB.WithContext(ctx).Table(table), p)
	switch kind {
	case TaskTypeAIText, TaskTypeAIImage:
		tx = tx.Where("product_id IN (SELECT id FROM products WHERE tenant_id=? AND deleted_at IS NULL)", p.TenantID)
		if kind == TaskTypeAIText {
			tx = aiTextFailureRowFilter(tx.Model(&aiproducttext.AIProductTextItem{}), p.IncludeResolved)
		} else {
			tx = aiImageFailureRowFilter(tx.Model(&aiproductimage.AIProductImageItem{}), p.IncludeResolved)
		}
	case TaskTypeCustomerFailure:
		tx = customerFailureScope(tx, p).Where("status=?", customerchat.FailureEventStatusOpen)
	default:
		tx = s.applyTenantListFilter(tx, p)
		if !p.IncludeResolved && p.NormalizedStatus == NormPartialSuccess {
			tx = tx.Where("status=?", NormPartialSuccess)
		} else if !p.IncludeResolved && (p.NormalizedStatus == NormRetrying || p.NormalizedStatus == NormStale) {
			// Keep the per-source stale cutoff in normalizeFromLease.
			tx = tx.Where("status=?", NormRetrying)
		} else if p.NormalizedStatus != NormFailed {
			tx = failureRowFilter(tx, now, p.IncludeResolved)
			if !p.IncludeResolved && p.NormalizedStatus == NormLeaseExpired {
				tx = tx.Where("status=?", "running")
			}
		}
	}
	if kind != TaskTypeImage && kind != TaskTypeCollect && kind != TaskTypeAIText && kind != TaskTypeAIImage {
		if kind != TaskTypeCustomerFailure {
			// The existing background scan may cover several tenants. Resolve
			// ownership from each task, including for explicitly scoped reads.
			tx = tx.Where("EXISTS (SELECT 1 FROM shops sh WHERE sh.id=" + table + ".shop_id AND sh.tenant_id=" + table + ".tenant_id AND sh.deleted_at IS NULL)")
		}
		if p.ShopID != "" {
			tx = tx.Where("shop_id=?", p.ShopID)
		}
		if p.Platform != "" {
			tx = tx.Where("LOWER(TRIM(platform))=LOWER(?)", p.Platform)
		}
	}
	return s.applyMarkFilters(tx, kind, "CAST("+table+".id AS text)", p)
}

// Apply authorization and all safe SQL predicates before each keyset limit.
// Keywords can also match derived labels, shop names and product titles.
func (p ListFailureParams) filterSource(q *gorm.DB, kind string) *gorm.DB {
	if p.pageIDs != nil {
		q = q.Where("id IN ?", p.pageIDs)
	}
	if p.Status != "" {
		q = q.Where("LOWER(TRIM(status))=LOWER(?)", p.Status)
	}
	switch kind {
	case TaskTypeAIImage, TaskTypeAIText, TaskTypeImage:
		if p.Platform != "" || p.ShopID != "" {
			return q.Where("1=0")
		}
	case TaskTypeCollect:
		if p.ShopID != "" {
			return q.Where("1=0")
		}
		if p.Platform != "" {
			q = q.Where("LOWER(TRIM(source))=LOWER(?)", p.Platform)
		}
	case TaskTypeCustomerFailure:
		return q
	default:
		if p.RestrictShopScope {
			q = q.Where("shop_id IN ?", repository.UUIDSet(q, p.AllowedShopIDs))
		}
	}
	if p.NormalizedStatus == NormFailed && kind != TaskTypeAIImage && kind != TaskTypeAIText {
		q = q.Where("status=?", NormFailed)
	}
	return q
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
