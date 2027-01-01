package operationdashboard

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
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
	if err := query.Count(target).Error; err != nil {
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

// An empty restricted scope must never be converted to a tenant-wide query.
func inventoryTotals(ctx context.Context, q Query, shop *uuid.UUID, out *ProductOperationsDTO,
	count func(context.Context, inventory.AlertsListQuery, string) (int64, error)) {
	sum := &out.Summary
	base := inventory.AlertsListQuery{TenantID: dashboardTenantID(q), Platform: strings.TrimSpace(q.Platform), ShopID: shop, Page: 1, PageSize: 1}
	for _, metric := range []struct {
		key, kind string
		target    *int64
	}{
		{"lowStockSkus", inventory.AlertTypeLowStock, &sum.LowStockSKUs},
		{"outOfStockSkus", inventory.AlertTypeOutOfStock, &sum.OutOfStockSKUs},
		{"platformStockMismatchCount", inventory.AlertTypePlatformStockMismatch, &sum.PlatformStockMismatchCount},
		{"inventorySyncFailedCount", inventory.AlertTypeInventorySyncFailed, &sum.InventorySyncFailedCount},
	} {
		if shop != nil || q.Scope.IsAdmin {
			n, err := count(ctx, base, metric.kind)
			if err != nil {
				out.MetricIssues[metric.key] = unavailable
			} else {
				*metric.target = n
			}
			continue
		}
		shops := q.Scope.AllowedShopIDs
		if len(shops) == 0 {
			out.MetricIssues[metric.key] = restricted
			continue
		}
		successes := 0
		for _, id := range shops {
			if ctx.Err() != nil {
				break
			}
			if id == uuid.Nil {
				continue
			}
			scoped := base
			scoped.ShopID = &id
			n, err := count(ctx, scoped, metric.kind)
			if err == nil {
				*metric.target += n
				successes++
			}
		}
		if successes == 0 {
			out.MetricIssues[metric.key] = unavailable
		} else if successes < len(shops) {
			out.MetricIssues[metric.key] = partial
		}
	}
	out.MetricIssues.derive("inventoryAlerts", "lowStockSkus", "outOfStockSkus")
}

// Use the same scoped reads for totals and the bounded low-stock sample.
// A separate, unfiltered sample could disclose products outside the grant.
func (s *Service) inventorySummary(ctx context.Context, q Query, shop *uuid.UUID, out *ProductOperationsDTO) []RecentItem {
	var sample []RecentItem
	inventoryTotals(ctx, q, shop, out, func(ctx context.Context, query inventory.AlertsListQuery, kind string) (int64, error) {
		if s.Inventory == nil {
			return 0, errors.New("inventory unavailable")
		}
		query.AlertType = kind
		collect := kind == inventory.AlertTypeLowStock && !q.summaryOnly && len(sample) < recentLimit
		if collect {
			query.PageSize = recentLimit - len(sample)
		}
		res, err := s.Inventory.ListInventoryAlerts(ctx, query)
		if err != nil {
			return 0, err
		}
		if res == nil || res.Total < 0 {
			return 0, errors.New("invalid inventory summary")
		}
		if collect {
			for _, entry := range res.Items {
				if len(sample) == recentLimit {
					break
				}
				var ts time.Time
				if entry.LastInventoryChangeAt != nil {
					ts = *entry.LastInventoryChangeAt
				}
				if entry.LastSyncAt != nil && entry.LastSyncAt.After(ts) {
					ts = *entry.LastSyncAt
				}
				if ts.IsZero() {
					continue
				}
				sample = append(sample, RecentItem{Type: "inventory_alert", Title: clip(entry.ProductTitle, 80) + " · " + entry.SKUCode,
					Subtitle: "低库存", Status: "预警", OccurredAt: ts, Link: "/inventory/alerts"})
			}
		}
		return res.Total, nil
	})
	return sample
}

// Items reuse the same status as their source metric, including aliases.
func (m MetricIssues) item(key string) string {
	switch key {
	case "collect_today", "collect_failed", "collect":
		return m["collectFailedCount"]
	case "ai_pending_review":
		return m["aiReplySuggestionPendingCount"]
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
		if m["customerSendFailedCount"] == restricted {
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
