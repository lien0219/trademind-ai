package operationdashboard

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

// MetricIssues is keyed by Summary JSON field. A missing entry means the
// count is complete. Never expose SQL, store IDs or provider errors here.
type MetricIssues map[string]string

const (
	unavailable = "unavailable"
	partial     = "partial"
	restricted  = "restricted"
)

func (m MetricIssues) count(key string, query *gorm.DB, target *int64) {
	n, err := dashboardRead(query.Statement.Context, key, func(ctx context.Context) (int64, error) {
		var n int64
		err := query.WithContext(ctx).Count(&n).Error
		return n, err
	})
	if err == nil {
		*target = n
	} else {
		m[key] = unavailable
	}
}

func (m MetricIssues) issue(keys ...string) string {
	var result string
	for _, key := range keys {
		switch m[key] {
		case restricted:
			return restricted
		case unavailable:
			result = unavailable
		case partial:
			if result == "" {
				result = partial
			}
		}
	}
	return result
}

func (m MetricIssues) derive(key string, inputs ...string) {
	if status := m.issue(inputs...); status != "" {
		m[key] = status
	}
}

// A slow optional dependency has its own deadline. The parent still owns
// request cancellation. Log fixed source names, never SQL or error contents.
func dashboardRead[T any](ctx context.Context, source string, load func(context.Context) (T, error)) (T, error) {
	started := time.Now()
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}
	budget := 4 * time.Second
	if end, ok := ctx.Deadline(); ok && source != "products" {
		// Leave room for later sources, then stop starting optional queries
		// while the handler can still return the partial response.
		left := time.Until(end) - 500*time.Millisecond
		if left <= 0 {
			var zero T
			return zero, context.DeadlineExceeded
		}
		budget = min(budget, left/3)
	}
	child, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var result T
	err := child.Err()
	if err == nil {
		result, err = load(child)
		if err == nil {
			err = child.Err()
		}
	}
	elapsed := time.Since(started)
	if err != nil || elapsed >= time.Second {
		status := "slow"
		switch {
		case errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled:
			status = "canceled"
		case errors.Is(err, context.DeadlineExceeded) || child.Err() == context.DeadlineExceeded:
			status = "timeout"
		case err != nil:
			status = "error"
		}
		logRead(ctx, source, status, "duration_ms", elapsed.Milliseconds())
	}
	return result, err
}

func logRead(ctx context.Context, source, status string, detail ...any) {
	fields := []any{"source", source, "status", status}
	if tc := security.FromContext(ctx); tc != nil && tc.RequestID != "" {
		fields = append(fields, "traceId", tc.RequestID)
	}
	slog.WarnContext(ctx, "dashboard source", append(fields, detail...)...)
}

// Use one statement for each failure total and its card timestamp.
func (m MetricIssues) failureCount(key string, tx *gorm.DB, n *int64, summary bool) *time.Time {
	if summary {
		m.count(key, tx, n)
		return nil
	}
	var row struct {
		N    int64
		Last *repository.ReadTime
	}
	_, err := dashboardRead(tx.Statement.Context, key, func(child context.Context) (struct{}, error) {
		return struct{}{}, tx.WithContext(child).Select("COUNT(*) AS n,MAX(updated_at) AS last").Scan(&row).Error
	})
	if err != nil {
		m[key] = unavailable
		return nil
	}
	*n = row.N
	return (*time.Time)(row.Last)
}

func inventoryTotals(ctx context.Context, q Query, shop *uuid.UUID, out *ProductOperationsDTO,
	read func(context.Context, inventory.AlertSummaryQuery) (inventory.AlertSummary, error)) []RecentItem {
	query := inventory.AlertSummaryQuery{TenantID: dashboardTenantID(q), Platform: strings.TrimSpace(q.Platform), AllShops: q.Scope.IsAdmin, ShopIDs: q.Scope.AllowedShopIDs}
	if shop != nil {
		query.AllShops = false
		query.ShopIDs = []uuid.UUID{*shop}
	}
	if !q.summaryOnly {
		query.SampleLimit = recentLimit
	}
	sum := &out.Summary
	denied := !query.AllShops && len(query.ShopIDs) == 0 || q.Scope.denyInventory
	var result inventory.AlertSummary
	var err error
	if !denied {
		result, err = dashboardRead(ctx, "inventory", func(ctx context.Context) (inventory.AlertSummary, error) { return read(ctx, query) })
	}
	incomplete := result.SampleFailed
	for _, metric := range []struct {
		key    string
		count  inventory.AlertCount
		target *int64
	}{
		{"lowStockSkus", result.Low, &sum.LowStockSKUs},
		{"outOfStockSkus", result.Out, &sum.OutOfStockSKUs},
		{"platformStockMismatchCount", result.Mismatch, &sum.PlatformStockMismatchCount},
		{"inventorySyncFailedCount", result.SyncFailed, &sum.InventorySyncFailedCount},
	} {
		switch {
		case denied:
			out.MetricIssues[metric.key] = restricted
		case err != nil && (err != context.DeadlineExceeded || result.Batches == 0) || metric.count.SuccessfulBatches == 0 || metric.count.Total < 0:
			out.MetricIssues[metric.key] = unavailable
		default:
			*metric.target = metric.count.Total
			// An optional sample may hit the deadline after all counts succeeded.
			if metric.count.FailedBatches > 0 || metric.count.SuccessfulBatches < result.Batches {
				out.MetricIssues[metric.key] = partial
			}
		}
		incomplete = incomplete || metric.count.FailedBatches > 0
	}
	if incomplete && err == nil {
		logRead(ctx, "inventory", partial, "batches", result.Batches, "sample_failed", result.SampleFailed)
	}
	out.MetricIssues.derive("inventoryAlerts", "lowStockSkus", "outOfStockSkus")
	if q.summaryOnly || denied {
		return nil
	}
	if result.SampleFailed || err != nil || out.MetricIssues["lowStockSkus"] != "" {
		out.RecentIssue = partial
	}
	var recent []RecentItem
	for _, r := range result.Recent {
		recent = append(recent, RecentItem{Type: "inventory_alert", Title: clip(r.ProductTitle, 80) + " · " + r.SKUCode, Subtitle: "低库存", Status: "预警", OccurredAt: r.OccurredAt, Link: "/inventory/alerts?alertType=low_stock"})
	}
	return recent
}

func (b *RecentBuckets) track(err error) {
	if err != nil {
		b.incomplete = true
	}
}

func readRecent[T any](tx *gorm.DB, source, fields string, dst *[]T) error {
	if fields != "" {
		tx = tx.Select(fields)
	}
	rows, err := dashboardRead(tx.Statement.Context, "recent."+source, func(ctx context.Context) ([]T, error) {
		var rows []T
		err := tx.WithContext(ctx).Scan(&rows).Error
		return rows, err
	})
	if err == nil {
		*dst = rows
	}
	return err
}

// Items reuse the same status as their source metric, including aliases.
func (m MetricIssues) item(key string) string {
	switch key {
	case "draft", "product_drafts":
		return m["draftTotal"]
	case "missing_ai_title":
		return m["missingAiTitleCount"]
	case "missing_ai_description":
		return m["missingAiDescriptionCount"]
	case "readiness_pass":
		return m["readinessPassedCount"]
	case "published":
		return m["published"]
	case "product", "readiness_blocked":
		return m["readinessBlocked"]
	case "collect_today", "collect_failed", "collect":
		return m["collectFailedCount"]
	case "ai_pending_review":
		return m.issue("aiPendingProducts", "aiReplySuggestionPendingCount")
	case "ai_text_review":
		return m["aiBatchRunningCount"]
	case "ai_image_review":
		return m["imageTaskPending"]
	case "ai_text_failed":
		return m["aiTaskFailedCount"]
	case "ai_image_failed":
		return m["imageTaskFailed"]
	case "publish_failed", "publish":
		return m["publishFailedTasks"]
	case "order_exceptions", "order_sku_unmatched", "order":
		return m["orderExceptionTotal"]
	case "low_stock", "inventory_alerts":
		return m["inventoryAlerts"]
	case "inventory_sync_failed":
		return m["inventorySyncFailedCount"]
	case "inventory":
		return m.issue("inventoryAlerts", "inventorySyncFailedCount")
	case "customer":
		if m["customerSendFailedCount"] == restricted && m["customerPendingReplyCount"] != "" {
			return m["customerPendingReplyCount"]
		}
		return m.issue("customerPendingReplyCount", "customerSendFailedCount")
	case "customer_send_failed":
		return m["customerSendFailedCount"]
	case "customer_pending":
		return m["customerPendingReplyCount"]
	case "failed_tasks", "tasks":
		return m["failedTaskTotal"]
	case "config_risk", "config_incomplete":
		return m["configRiskCount"]
	case "collected":
		return m["collectedProductsCount"]
	case "ai_text":
		return m["aiTextCompletedCount"]
	case "ai_image":
		return m["imageProcessedProducts"]
	default:
		return ""
	}
}
