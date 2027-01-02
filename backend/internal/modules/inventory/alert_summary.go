package inventory

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// AlertSummaryQuery requires explicit opt-in to tenant-wide SKU counting.
type AlertSummaryQuery struct {
	TenantID    int64
	Platform    string
	AllShops    bool
	ShopIDs     []uuid.UUID
	SampleLimit int
}

type AlertCount struct {
	Total                            int64
	SuccessfulBatches, FailedBatches int
}

type LowStockSample struct {
	ProductTitle, SKUCode string
	OccurredAt            time.Time
}

type AlertSummary struct {
	Low, Out, Mismatch, SyncFailed AlertCount
	Recent                         []LowStockSample
	SampleFailed                   bool
	Batches                        int
}

const alertShopBatchSize = 128

func (c *AlertCount) record(n int64, err error) {
	if err != nil || n < 0 {
		c.FailedBatches++
		return
	}
	c.Total += n
	c.SuccessfulBatches++
}

// ReadAlertSummary keeps the sync history query independent of local stock.
// No retries or fan-out. Each batch returns three scalar rows plus an optional
// bounded sample, regardless of how many publications a SKU has.
func (s *Service) ReadAlertSummary(ctx context.Context, q AlertSummaryQuery) (AlertSummary, error) {
	var out AlertSummary
	if s == nil || s.DB == nil || q.TenantID < 0 || q.AllShops && q.ShopIDs != nil {
		return out, errors.New("inventory: invalid summary scope")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	var shops []uuid.UUID
	if !q.AllShops {
		seen := make(map[uuid.UUID]bool, len(q.ShopIDs))
		for _, id := range q.ShopIDs {
			if id == uuid.Nil || seen[id] {
				continue
			}
			seen[id] = true
			shops = append(shops, id)
		}
		if len(shops) == 0 {
			return out, errors.New("inventory: missing alert shops")
		}
	}
	pol, err := s.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return out, err
	}
	out.Batches = max(1, (len(shops)+alertShopBatchSize-1)/alertShopBatchSize)
	remaining := min(q.SampleLimit, 10)
	for {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		size := min(len(shops), alertShopBatchSize)
		batch := AlertsListQuery{TenantID: q.TenantID, Platform: q.Platform, AllowedShopIDs: shops[:size]}
		scope, err := listAlertScope(batch)
		if err != nil {
			return out, err
		}
		var counts struct{ Low, EmptyStock int64 }
		err = scope.stockTotals(ctx, s).Scan(&counts).Error
		out.Low.record(counts.Low, err)
		out.Out.record(counts.EmptyStock, err)
		for _, metric := range []struct {
			kind  string
			count *AlertCount
		}{
			{AlertTypePlatformStockMismatch, &out.Mismatch}, {AlertTypeInventorySyncFailed, &out.SyncFailed},
		} {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			batch.AlertType = metric.kind
			base := scope.match(ctx, s, batch, pol, []string{metric.kind}, false)
			var n int64
			queryErr := countAlertKeys(ctx, s.DB, base, scope.key(), &n)
			metric.count.record(n, queryErr)
		}
		if remaining > 0 && err == nil && counts.Low > 0 && pol.EnableInventoryAlerts && ctx.Err() == nil {
			limit := min(remaining, int(counts.Low))
			sample, sampleErr := scope.lowStockSample(ctx, s, limit)
			remaining -= limit
			if sampleErr != nil {
				out.SampleFailed = true
			} else {
				out.Recent = append(out.Recent, sample...)
			}
		}
		shops = shops[size:]
		if len(shops) == 0 {
			break
		}
	}
	return out, ctx.Err()
}

func countAlertKeys(ctx context.Context, db, base *gorm.DB, key string, n *int64) error {
	keys := base.Session(&gorm.Session{}).Select("DISTINCT " + key)
	return db.WithContext(ctx).Raw("SELECT COUNT(*) FROM (?) AS alert_keys", keys).Scan(n).Error
}

func (a alertScope) stockTotals(ctx context.Context, s *Service) *gorm.DB {
	base := a.base(ctx, s, AlertsListQuery{}, false, true)
	if a.shops == nil && a.platform == "" {
		return base.Select("COUNT(CASE WHEN " + lowStockSQL(a.warning()) + " THEN 1 END) AS low, COUNT(CASE WHEN " + outOfStockSQL + " THEN 1 END) AS empty_stock")
	}
	// Deduplicate before counting, not after transferring a group per SKU.
	keys := base.Select("CASE WHEN " + lowStockSQL(a.warning()) + " THEN 1 END AS low_stock, CASE WHEN " + outOfStockSQL + " THEN 1 END AS empty_stock").Where("((" + lowStockSQL(a.warning()) + ") OR (" + outOfStockSQL + "))")
	return s.DB.WithContext(ctx).Raw("SELECT COUNT(low_stock) AS low, COUNT(empty_stock) AS empty_stock FROM (?) AS local_alerts", keys)
}

func (a alertScope) lowStockSample(ctx context.Context, s *Service, limit int) ([]LowStockSample, error) {
	keys := a.base(ctx, s, AlertsListQuery{}, false, true).Where(lowStockSQL(a.warning())).
		Select("DISTINCT " + a.key() + ", sk.updated_at").Order("sk.updated_at DESC, " + a.key()).Limit(limit)
	// Resolve timestamps only for the bounded keys. Global stock logs are SKU
	// facts. A failed platform task must belong to the sampled binding.
	pubs := a.publications(s.DB.WithContext(ctx)).Select("ps.id, ps.product_sku_id, pp.shop_id, pp.product_id")
	filter := "b.product_sku_id = sample.id AND b.product_id = sk.product_id"
	if a.shops != nil {
		filter += " AND b.shop_id = sample.shop_id"
	}
	var rows []struct {
		ProductTitle, SKUCode string
		Changed, Failed       *repository.ReadTime
	}
	err := s.DB.WithContext(ctx).Raw(`SELECT p.title AS product_title, sk.sku_code,
 (SELECT l.created_at FROM inventory_change_logs l
  WHERE l.tenant_id = ? AND l.product_sku_id = sample.id ORDER BY l.created_at DESC LIMIT 1) AS changed,
 (SELECT tf.created_at FROM (?) b JOIN inventory_sync_tasks tf ON `+latestFailureSQL+`
  WHERE `+filter+` ORDER BY tf.created_at DESC LIMIT 1) AS failed
 FROM (?) AS sample JOIN product_skus sk ON sk.id = sample.id
 JOIN products p ON p.id = sk.product_id AND p.tenant_id = ?
 ORDER BY sample.updated_at DESC, sample.id`, a.tenant, pubs, a.tenant, StatusFailed, keys, a.tenant).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	var result []LowStockSample
	for _, r := range rows {
		at, failed := (*time.Time)(r.Changed), (*time.Time)(r.Failed)
		if failed != nil && (at == nil || failed.After(*at)) {
			at = failed
		}
		if at != nil && !at.IsZero() {
			result = append(result, LowStockSample{r.ProductTitle, r.SKUCode, *at})
		}
	}
	return result, nil
}
