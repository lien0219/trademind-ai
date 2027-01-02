package taskcenter

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/config"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/customersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/pkg/pagination"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// Service aggregates read models across task tables and dispatches retries.
type Service struct {
	// Initialized only on a single-tenant, single-snapshot service copy.
	shopLabels, productLabels map[uuid.UUID]string
	DB                        *gorm.DB
	Cfg                       *config.Config
	OpLog                     *operationlog.Service
	Settings                  *settings.Service
	Collect                   *collect.Service
	Image                     *imagetask.Service
	OrderSync                 *ordersync.Service
	CustomerSync              *customersync.Service
	ProductPublish            *productpublish.Service
	Inventory                 *inventory.Service
	AIProductText             *aiproducttext.Service
}

// ListFailureParams binds list query options.
type ListFailureParams struct {
	pageIDs          []string
	shopSet          map[uuid.UUID]struct{}
	TaskType         string // single-type filter (empty=all)
	Status           string // raw status on source row
	NormalizedStatus string // filter mapped norm
	Platform         string
	ShopID           string
	Keyword          string
	IncludeResolved  bool
	IncludeMarked    bool // when false (default), hide rows with ignored OR handled marks
	RequireIgnored   bool
	RequireHandled   bool
	Start            *time.Time
	End              *time.Time
	Page             int
	PageSize         int
	Cursor           string
	Limit            int
	UseCursor        bool

	FailureCategory   string
	Severity          string
	RecoveryStatus    string
	AllowedShopIDs    []uuid.UUID
	RestrictShopScope bool
	TenantID          int64
	TenantScopeSet    bool
}

func (p *ListFailureParams) indexShops() {
	if !p.RestrictShopScope || len(p.AllowedShopIDs) == 0 {
		return
	}
	p.shopSet = make(map[uuid.UUID]struct{}, len(p.AllowedShopIDs))
	for _, id := range p.AllowedShopIDs {
		p.shopSet[id] = struct{}{}
	}
}

func taskCursorScope(p ListFailureParams) (filterFingerprint string, shopScopeHash string) {
	allowed := make([]string, 0, len(p.AllowedShopIDs))
	for _, id := range p.AllowedShopIDs {
		allowed = append(allowed, id.String())
	}
	sort.Strings(allowed)
	shopScope := strings.TrimSpace(p.ShopID)
	shopScopeHash = pagination.Fingerprint(map[string]any{
		"shopId":         shopScope,
		"allowedShopIds": allowed,
		"restricted":     p.RestrictShopScope,
	})
	filterFingerprint = pagination.Fingerprint(map[string]any{
		"tenantId":          p.TenantID,
		"taskType":          p.TaskType,
		"status":            p.Status,
		"normalizedStatus":  p.NormalizedStatus,
		"platform":          p.Platform,
		"shopId":            shopScope,
		"keyword":           p.Keyword,
		"includeResolved":   p.IncludeResolved,
		"includeMarked":     p.IncludeMarked,
		"requireIgnored":    p.RequireIgnored,
		"requireHandled":    p.RequireHandled,
		"start":             p.Start,
		"end":               p.End,
		"failureCategory":   p.FailureCategory,
		"severity":          p.Severity,
		"recoveryStatus":    p.RecoveryStatus,
		"allowedShopIds":    allowed,
		"restrictShopScope": p.RestrictShopScope,
		"sort":              "sort_key_desc_id_desc",
	})
	return filterFingerprint, shopScopeHash
}

func (s *Service) applyTenantListFilter(q *gorm.DB, p ListFailureParams) *gorm.DB {
	if p.TenantScopeSet || p.TenantID > 0 {
		return q.Where("tenant_id = ?", p.TenantID)
	}
	return q
}

func (s *Service) Summary(ctx context.Context, p ListFailureParams) (FailuresSummary, error) {
	if s == nil || s.DB == nil {
		return FailuresSummary{}, fmt.Errorf("taskcenter: no db")
	}
	if p.TenantID < 0 || !p.TenantScopeSet && p.TenantID == 0 {
		return FailuresSummary{}, errTaskTenantMissing
	}
	p.indexShops()
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (FailuresSummary, error) {
		scoped := *s
		scoped.DB = tx
		scoped.shopLabels, scoped.productLabels = map[uuid.UUID]string{}, map[uuid.UUID]string{}
		return scoped.summarize(ctx, p, time.Now().UTC())
	})
}

func passesUnifiedFilters(d UnifiedTaskDTO, p ListFailureParams) bool {
	if !p.IncludeResolved && isResolvedFamily(d.NormalizedStatus) {
		return false
	}
	if !normMatchesFilter(d, p.NormalizedStatus) {
		return false
	}
	if !statusMatchesFilter(d, p.Status) {
		return false
	}
	if p.Platform != "" && !strings.EqualFold(strings.TrimSpace(p.Platform), strings.TrimSpace(d.Platform)) {
		return false
	}
	if p.ShopID != "" && !strings.EqualFold(strings.TrimSpace(p.ShopID), strings.TrimSpace(d.ShopID)) {
		return false
	}
	if p.RestrictShopScope && strings.TrimSpace(d.ShopID) != "" {
		shopRaw := strings.TrimSpace(d.ShopID)
		if shopRaw == "" {
			return false
		}
		sid, err := uuid.Parse(shopRaw)
		if err != nil {
			return false
		}
		_, allowed := p.shopSet[sid]
		if p.shopSet == nil {
			allowed = slices.Contains(p.AllowedShopIDs, sid)
		}
		if !allowed {
			return false
		}
	}
	if wf := strings.TrimSpace(p.FailureCategory); wf != "" && !strings.EqualFold(wf, strings.TrimSpace(d.FailureCategory)) {
		return false
	}
	if ws := strings.TrimSpace(p.Severity); ws != "" && !strings.EqualFold(ws, strings.TrimSpace(d.Severity)) {
		return false
	}
	if wr := strings.TrimSpace(p.RecoveryStatus); wr != "" && !strings.EqualFold(wr, strings.TrimSpace(d.RecoveryStatus)) {
		return false
	}
	if !keywordMatches(p.Keyword, d.Title, d.ErrorMessage, d.ID, d.Platform, d.ShopName, d.RelatedResourceTitle, d.RelatedResourceID, d.FailureCategory) {
		return false
	}
	return true
}

func (s *Service) marksSubquery(tx *gorm.DB, taskType string, idSQL string, tenantID int64) *gorm.DB {
	return tx.Session(&gorm.Session{NewDB: true}).Table("task_failure_marks AS m").Select("1").
		Where("m.task_type = ?", taskType).
		Where("m.tenant_id = ?", tenantID).
		Where("m.source_id = "+idSQL).
		Where("m.mark_type IN ?", []string{MarkIgnored, MarkHandled})
}

func (s *Service) applyMarkFilters(db *gorm.DB, taskType string, idSQL string, p ListFailureParams) *gorm.DB {
	return s.markedRows(p.filterSource(db, taskType), taskType, idSQL, p)
}

func (s *Service) markedRows(db *gorm.DB, taskType string, idSQL string, p ListFailureParams) *gorm.DB {
	switch {
	case p.RequireIgnored:
		sub := db.Session(&gorm.Session{NewDB: true}).Table("task_failure_marks AS m").Select("1").
			Where("m.task_type = ?", taskType).
			Where("m.tenant_id = ?", p.TenantID).
			Where("m.source_id = "+idSQL).
			Where("m.mark_type = ?", MarkIgnored)
		db = db.Where("EXISTS (?)", sub)
	case p.RequireHandled:
		sub := db.Session(&gorm.Session{NewDB: true}).Table("task_failure_marks AS m").Select("1").
			Where("m.task_type = ?", taskType).
			Where("m.tenant_id = ?", p.TenantID).
			Where("m.source_id = "+idSQL).
			Where("m.mark_type = ?", MarkHandled)
		db = db.Where("EXISTS (?)", sub)
	default:
		if !p.IncludeMarked {
			db = db.Where("NOT EXISTS (?)", s.marksSubquery(s.DB, taskType, idSQL, p.TenantID))
		}
	}
	return db
}

func (s *Service) applyTimeRange(db *gorm.DB, p ListFailureParams) *gorm.DB {
	if p.Start != nil {
		db = db.Where("updated_at >= ?", *p.Start)
	}
	if p.End != nil {
		db = db.Where("updated_at <= ?", *p.End)
	}
	return db
}

func failureRowFilter(db *gorm.DB, now time.Time, includeResolved bool) *gorm.DB {
	if includeResolved {
		return db
	}
	q := `
		status IN ?
		OR (
			status = 'running'
			AND locked_until IS NOT NULL
			AND locked_by IS NOT NULL
			AND TRIM(locked_by) <> ''
			AND locked_until <= ?
		)`
	args := []any{[]string{"failed", "retrying", "partial_success"}, now}
	// Stale retries are a subset of retrying. The classifier uses the same fixed now.
	return db.Where("("+strings.TrimSpace(q)+")", args...)
}

func (s *Service) fetchMarks(ctx context.Context, tenantID int64, taskType string, ids []string) (markSet, error) {
	out := markSet{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []TaskFailureMark
	if err := s.DB.WithContext(ctx).Select("task_type", "source_id", "mark_type").
		Where("tenant_id = ? AND task_type = ? AND source_id IN ? AND mark_type IN ?", tenantID, taskType, ids, []string{MarkIgnored, MarkHandled}).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		k := markKey(rows[i].TaskType, rows[i].SourceID)
		mf := out[k]
		switch rows[i].MarkType {
		case MarkIgnored:
			mf.Ignored = true
		case MarkHandled:
			mf.Handled = true
		}
		out[k] = mf
	}
	return out, nil
}

// Deduplicate IDs within each window. Keep at most one window of labels
// between reads. Never retain names or missing rows across requests.
func labelWindow(cache map[uuid.UUID]string, ids []uuid.UUID) (map[uuid.UUID]string, []uuid.UUID) {
	out := make(map[uuid.UUID]string, len(ids))
	// A cache miss may belong to another tenant. Only the scoped query
	// can add it to the result, even when a valid label is empty.
	requested := make(map[uuid.UUID]struct{})
	var missing []uuid.UUID
	for _, id := range ids {
		if label, ok := cache[id]; ok {
			out[id] = label
			continue
		}
		if _, seen := requested[id]; !seen {
			requested[id] = struct{}{}
			missing = append(missing, id)
		}
	}
	return out, missing
}

func rememberLabels(cache, labels map[uuid.UUID]string) {
	if cache == nil {
		return
	}
	if len(cache)+len(labels) > taskReadBatch {
		clear(cache)
	}
	for id, label := range labels {
		if len(cache) >= taskReadBatch {
			break
		}
		cache[id] = label
	}
}

func (s *Service) batchShopNames(ctx context.Context, tenantID int64, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	if s == nil || s.DB == nil || len(ids) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	out, ids := labelWindow(s.shopLabels, ids)
	if len(ids) == 0 {
		return out, nil
	}
	var rows []shop.Shop
	if err := s.DB.WithContext(ctx).
		Model(&shop.Shop{}).
		Select("id", "shop_name").
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		out[rows[i].ID] = rows[i].ShopName
	}
	rememberLabels(s.shopLabels, out)
	return out, nil
}

func (s *Service) batchProductTitles(ctx context.Context, tenantID int64, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out, ids := labelWindow(s.productLabels, ids)
	if len(ids) == 0 {
		return out, nil
	}
	var rows []product.Product
	if err := s.DB.WithContext(ctx).
		Model(&product.Product{}).
		Select("id", "title").
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		out[rows[i].ID] = rows[i].Title
	}
	rememberLabels(s.productLabels, out)
	return out, nil
}

func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func normMatchesFilter(dto UnifiedTaskDTO, want string) bool {
	want = strings.TrimSpace(strings.ToLower(want))
	if want == "" {
		return true
	}
	return strings.EqualFold(dto.NormalizedStatus, want)
}

func statusMatchesFilter(dto UnifiedTaskDTO, want string) bool {
	want = strings.TrimSpace(strings.ToLower(want))
	if want == "" {
		return true
	}
	return strings.EqualFold(dto.Status, want)
}

func keywordMatches(kw string, fields ...string) bool {
	kw = strings.TrimSpace(strings.ToLower(kw))
	if kw == "" {
		return true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), kw) {
			return true
		}
	}
	return false
}

func taskTypesFor(p ListFailureParams) []string {
	all := []string{
		TaskTypeCollect, TaskTypeImage, TaskTypeOrderSync,
		TaskTypeCustomerMessageSync, TaskTypeProductPublish, TaskTypeInventorySync,
		TaskTypeAIText, TaskTypeAIImage, TaskTypeCustomerFailure,
	}
	tt := strings.TrimSpace(p.TaskType)
	if tt == "" {
		return all
	}
	for _, a := range all {
		if strings.EqualFold(a, tt) {
			return []string{a}
		}
	}
	return nil
}

func parseTaskType(s string) (string, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	switch s {
	case TaskTypeCollect, TaskTypeImage, TaskTypeOrderSync,
		TaskTypeCustomerMessageSync, TaskTypeProductPublish, TaskTypeInventorySync, TaskTypeAIText, TaskTypeAIImage, TaskTypeCustomerFailure:
		return s, nil
	default:
		return "", fmt.Errorf("%w: unknown taskType", errTaskInvalidRequest)
	}
}

func (s *Service) ListFailures(ctx context.Context, p ListFailureParams) (ListFailuresResult, error) {
	var zero ListFailuresResult
	if s == nil || s.DB == nil {
		return zero, fmt.Errorf("taskcenter: no db")
	}
	if p.TenantID < 0 || !p.TenantScopeSet && p.TenantID == 0 {
		return zero, errTaskTenantMissing
	}
	if p.UseCursor && p.Limit > 0 {
		p.PageSize = p.Limit
	}
	page, pageSize := clampPage(p.Page, p.PageSize)
	p.Page, p.PageSize = page, pageSize
	types := taskTypesFor(p)
	if len(types) == 0 {
		return zero, fmt.Errorf("%w: invalid taskType", errTaskInvalidRequest)
	}

	p.indexShops()
	filterFingerprint, shopScopeHash := taskCursorScope(p)
	var mergeCur *TaskMergeCursorPayload
	if p.UseCursor && strings.TrimSpace(p.Cursor) != "" {
		decoded, err := decodeTaskMergeCursor(p.Cursor, p.TenantID, shopScopeHash, filterFingerprint)
		if err != nil {
			return zero, err
		}
		mergeCur = &decoded
	}

	offset := 0
	if !p.UseCursor {
		if page-1 > pagination.MaxOffset/pageSize {
			return zero, pagination.ErrOffsetTooDeep
		}
		offset = (page - 1) * pageSize
	}
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (ListFailuresResult, error) {
		scoped := *s
		scoped.DB = tx
		scoped.shopLabels, scoped.productLabels = map[uuid.UUID]string{}, map[uuid.UUID]string{}
		now := time.Now().UTC()
		var stream map[string]bool
		if !(p.dashboardFailures() && offset > 0) {
			stream = make(map[string]bool)
		}
		summary, err := scoped.summarizeSources(ctx, p, now, stream)
		if err != nil {
			return zero, err
		}
		out := ListFailuresResult{List: []UnifiedTaskDTO{}, Limit: pageSize, Summary: summary}
		if len(stream) == 0 {
			for _, n := range summary.ByType {
				out.Total += n
			}
			if out.Total <= int64(offset) {
				return out, nil
			}
		}
		if p.dashboardFailures() && offset > 0 {
			out.List, err = scoped.failedPage(ctx, p, offset)
			out.HasMore = int64(offset+pageSize) < out.Total
		} else {
			var cursors map[string]TaskSourceCursor
			out.List, cursors, out.HasMore, err = scoped.mergeTaskSources(ctx, p, mergeCur, offset, now, &out.Summary, stream)
			if len(stream) > 0 {
				for _, n := range out.Summary.ByType {
					out.Total += n
				}
				if !p.UseCursor {
					out.HasMore = int64(offset+pageSize) < out.Total
				}
			}
			if err == nil && p.UseCursor {
				out.NextCursor, err = buildNextMergeCursor(out.HasMore, p.TenantID, shopScopeHash, filterFingerprint, cursors, types)
			}
		}
		if err != nil {
			return zero, err
		}
		if !p.UseCursor && int64(len(out.List)) != max(0, min(int64(pageSize), out.Total-int64(offset))) {
			return zero, fmt.Errorf("taskcenter: inconsistent failure page")
		}
		if err := scoped.attachAlertStatuses(ctx, out.List); err != nil {
			return zero, err
		}
		return out, nil
	})
}

func (su *FailuresSummary) fillFromMerged(rows []UnifiedTaskDTO) {
	if su == nil {
		return
	}
	if su.ByType == nil {
		su.ByType = map[string]int64{}
	}
	if su.ByPlatform == nil {
		su.ByPlatform = map[string]int64{}
	}
	latest := su.LatestFailedAt
	for i := range rows {
		d := rows[i]
		su.ByType[d.TaskType]++
		if strings.TrimSpace(d.Platform) != "" {
			su.ByPlatform[d.Platform]++
		}
		if d.Retryable {
			su.RetryableCount++
		}
		switch d.NormalizedStatus {
		case NormFailed:
			su.TotalFailed++
			if d.FinishedAt != nil {
				if latest == nil || d.FinishedAt.After(*latest) {
					t := *d.FinishedAt
					latest = &t
				}
			} else if latest == nil || d.UpdatedAt.After(*latest) {
				t := d.UpdatedAt
				latest = &t
			}
		case NormRetrying:
			su.RetryingTotal++
		case NormStale:
			su.StaleTotal++
		case NormLeaseExpired:
			su.LeaseExpiredTotal++
		}
	}
	su.LatestFailedAt = latest
}
