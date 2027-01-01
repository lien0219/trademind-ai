package operationdashboard

import (
	"context"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"gorm.io/gorm"
)

// Query local completeness only once. The draft list owns the rules. Both
// projections use the same tenant, product range and authorized store links.
func (s *Service) productCounts(ctx context.Context, q Query, sum *Summary) error {
	scoped := s.productTimeScope(ctx, q)
	if q.healthOnly {
		return product.FilterDraftStep(scoped, product.OperationStepPublishCheck).Count(&sum.ReadinessBlocked).Error
	}
	var start, end *time.Time = q.Start, q.End
	if start == nil && end == nil {
		today := startOfDayUTC(time.Now().UTC())
		start = &today
	}
	created := "TRUE"
	args := []any{product.StatusArchived, descShort, []string{"1688", "pinduoduo", "pdd", "taobao", "custom", "aliexpress"}}
	if start != nil {
		created += " AND products.created_at>=?"
		args = append(args, *start)
	}
	if end != nil {
		created += " AND products.created_at<=?"
		args = append(args, *end)
	}
	facts := scoped.Select("products.status, ("+product.DraftPublishBlockedSQL()+") AS blocked,"+`
 products.status <> ? AS active,
 TRIM(COALESCE(products.ai_title,'')) <> '' AS has_title,
 TRIM(COALESCE(products.ai_description,'')) <> '' AS has_description,
 (TRIM(COALESCE(products.title,'')) <> '' OR TRIM(COALESCE(products.original_title,'')) <> '') AS has_source_title,
 LENGTH(TRIM(COALESCE(products.description,''))) < ? AS short_description,
 (TRIM(COALESCE(products.source_url,'')) <> '' OR products.source IN ?) AS collected, (`+created+") AS newly_created", args...)
	var counts struct {
		Collected, NewlyCreated                                                         int64
		Total, Draft, Ready, Published, Archived                                        int64
		Blocked, Warning, Complete, Publishable                                         int64
		MissingTitle, MissingDescription, Pending, TitleDone, DescriptionDone, TextDone int64
	}
	err := s.DB.WithContext(ctx).Raw(`WITH facts AS MATERIALIZED (?) SELECT
 COUNT(*) AS total,
 COUNT(CASE WHEN active AND collected THEN 1 END) AS collected,
 COUNT(CASE WHEN newly_created THEN 1 END) AS newly_created,
 COUNT(CASE WHEN status=? THEN 1 END) AS draft,
 COUNT(CASE WHEN status=? THEN 1 END) AS ready,
 COUNT(CASE WHEN status=? THEN 1 END) AS published,
 COUNT(CASE WHEN status=? THEN 1 END) AS archived,
 COUNT(CASE WHEN blocked THEN 1 END) AS blocked,
 COUNT(CASE WHEN active AND NOT blocked AND (NOT has_title OR (NOT has_description AND short_description)) THEN 1 END) AS warning,
 COUNT(CASE WHEN active AND NOT blocked AND has_title AND (has_description OR NOT short_description) THEN 1 END) AS complete,
 COUNT(CASE WHEN status IN ? AND NOT blocked THEN 1 END) AS publishable,
 COUNT(CASE WHEN active AND NOT has_title AND has_source_title THEN 1 END) AS missing_title,
 COUNT(CASE WHEN active AND NOT has_description AND short_description THEN 1 END) AS missing_description,
 COUNT(CASE WHEN active AND ((NOT has_title AND has_source_title) OR (NOT has_description AND short_description)) THEN 1 END) AS pending,
 COUNT(CASE WHEN active AND has_title THEN 1 END) AS title_done,
 COUNT(CASE WHEN active AND has_description THEN 1 END) AS description_done,
 COUNT(CASE WHEN active AND has_title AND has_description THEN 1 END) AS text_done FROM facts`,
		facts, product.StatusDraft, product.StatusReady, product.StatusPublished, product.StatusArchived, []string{product.StatusDraft, product.StatusReady}).Scan(&counts).Error
	if err != nil {
		return err
	}
	sum.CollectedProducts, sum.TodayNewProducts = counts.Collected, counts.NewlyCreated
	sum.TotalProducts, sum.DraftProducts, sum.ReadyProducts = counts.Total, counts.Draft, counts.Ready
	sum.PublishedProducts, sum.ArchivedProducts = counts.Published, counts.Archived
	sum.ReadinessBlocked, sum.ReadinessWarningProducts, sum.ReadinessReadyProducts, sum.Publishable = counts.Blocked, counts.Warning, counts.Complete, counts.Publishable
	sum.MissingAiTitleCount, sum.MissingAiDescriptionCount, sum.AiPendingProducts = counts.MissingTitle, counts.MissingDescription, counts.Pending
	sum.AiTitleCompleted, sum.AiDescCompleted, sum.AiTextCompleted = counts.TitleDone, counts.DescriptionDone, counts.TextDone
	return nil
}

type statusMetric struct {
	status, key string
	count       *int64
}

func (m MetricIssues) mark(issue string, keys ...string) {
	for _, key := range keys {
		m[key] = issue
	}
}

func (m MetricIssues) statusCounts(tx *gorm.DB, metrics ...statusMetric) {
	statuses := make([]string, len(metrics))
	for i, metric := range metrics {
		statuses[i] = metric.status
	}
	var rows []struct {
		Status string
		N      int64
	}
	_, err := dashboardRead(tx.Statement.Context, metrics[0].key, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, tx.WithContext(ctx).Select("status, COUNT(*) AS n").Where("status IN ?", statuses).Group("status").Scan(&rows).Error
	})
	for _, metric := range metrics {
		if err != nil {
			m[metric.key] = unavailable
			continue
		}
		for _, row := range rows {
			if row.Status == metric.status {
				*metric.count = row.N
			}
		}
	}
}
