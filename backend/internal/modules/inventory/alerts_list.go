package inventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

type alertSKUScan struct {
	ShopID       uuid.UUID `gorm:"column:shop_id"`
	ID           uuid.UUID `gorm:"column:id"`
	ProductID    uuid.UUID `gorm:"column:product_id"`
	SKUCode      string    `gorm:"column:sku_code"`
	SKUName      string    `gorm:"column:sku_name"`
	Stock        *int      `gorm:"column:stock"`
	WarningStock int       `gorm:"column:warning_stock"`
	SafetyStock  int       `gorm:"column:safety_stock"`
	ProductTitle string    `gorm:"column:product_title"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

type pubJoinScan struct {
	PublicationSKUID  uuid.UUID  `gorm:"column:publication_sku_id"`
	ProductSKUID      *uuid.UUID `gorm:"column:product_sku_id"`
	ShopID            uuid.UUID  `gorm:"column:shop_id"`
	ShopName          string     `gorm:"column:shop_name"`
	Platform          string     `gorm:"column:platform"`
	ExternalProductID string     `gorm:"column:external_product_id"`
	ExternalSKUID     string     `gorm:"column:external_sku_id"`
	SKUCode           string     `gorm:"column:sku_code"`
	BindStatus        string     `gorm:"column:bind_status"`
	PlatformStock     *int       `gorm:"column:platform_stock"`
	LastSyncedAt      *time.Time `gorm:"column:last_synced_at"`
}

type latestTaskScan struct {
	PublicationSKUID uuid.UUID  `gorm:"column:publication_sku_id"`
	TaskID           uuid.UUID  `gorm:"column:id"`
	Status           string     `gorm:"column:status"`
	ErrorMessage     string     `gorm:"column:error_message"`
	FinishedAt       *time.Time `gorm:"column:finished_at"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
}

func clipErr(msg string, max int) string {
	msg = strings.TrimSpace(msg)
	if max <= 0 || len(msg) <= max {
		return msg
	}
	return msg[:max] + "…"
}

// skuAlertBaseQuery is the shared JOIN/WHERE scope for inventory alert-style SKU listings.
type skuAlertBaseQuery struct {
	TenantID     int64
	Keyword      string
	ProductID    *uuid.UUID
	ProductSKUID *uuid.UUID
}

func (s *Service) buildSKUAlertBaseTX(ctx context.Context, q skuAlertBaseQuery) *gorm.DB {
	tx := s.DB.WithContext(ctx).Table("product_skus AS sk").
		Select(`sk.id, sk.product_id, sk.sku_code, sk.sku_name, sk.stock, sk.warning_stock, sk.safety_stock, sk.updated_at, p.title AS product_title`).
		Joins("INNER JOIN products p ON p.id = sk.product_id AND p.deleted_at IS NULL")
	tx = tx.Where("p.tenant_id = ?", q.TenantID)
	if pid := q.ProductID; pid != nil && *pid != uuid.Nil {
		tx = tx.Where("sk.product_id = ?", *pid)
	}
	if sid := q.ProductSKUID; sid != nil && *sid != uuid.Nil {
		tx = tx.Where("sk.id = ?", *sid)
	}
	kw := strings.TrimSpace(q.Keyword)
	if kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		tx = tx.Where("LOWER(p.title) LIKE ? OR LOWER(sk.sku_code) LIKE ? OR LOWER(sk.sku_name) LIKE ?", like, like, like)
	}
	return tx
}

func filterStockStatus(tx *gorm.DB, status, warningLine string) *gorm.DB {
	switch strings.TrimSpace(status) {
	case product.StockStatusOutOfStock:
		tx = tx.Where(outOfStockSQL)
	case product.StockStatusBelowSafetyStock:
		tx = tx.Where(belowSafetySQL)
	case product.StockStatusLowStock:
		tx = tx.Where(lowStockSQL(warningLine))
	case product.StockStatusNormal:
		tx = tx.Where("COALESCE(sk.stock,0) > 0 AND COALESCE(sk.stock,0) > COALESCE(sk.safety_stock,0) AND COALESCE(sk.stock,0) > " + warningLine)
	}
	return tx
}

func (s *Service) latestAlertTasks(ctx context.Context, tenantID int64, pubIDs []uuid.UUID) (map[uuid.UUID]latestTaskScan, error) {
	out := map[uuid.UUID]latestTaskScan{}
	if len(pubIDs) == 0 {
		return out, nil
	}
	for len(pubIDs) > 0 {
		n := min(len(pubIDs), 512)
		var rows []latestTaskScan
		err := s.DB.WithContext(ctx).Raw(`
 SELECT publication_sku_id, id, status, error_message, finished_at, created_at FROM (
 SELECT tf.publication_sku_id, tf.id, tf.status, tf.error_message, tf.finished_at, tf.created_at,
 ROW_NUMBER() OVER (PARTITION BY tf.publication_sku_id ORDER BY tf.created_at DESC, CASE WHEN tf.status = ? THEN 0 ELSE 1 END, tf.id DESC) AS rn
 FROM inventory_sync_tasks tf
 JOIN product_publication_skus ps ON ps.id = tf.publication_sku_id
 JOIN product_publications pp ON pp.id = ps.publication_id AND pp.tenant_id = tf.tenant_id AND pp.shop_id = tf.shop_id AND pp.deleted_at IS NULL
 WHERE tf.publication_sku_id IN ? AND tf.tenant_id = ?
 ) ranked WHERE rn = 1`, StatusFailed, pubIDs[:n], tenantID).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.PublicationSKUID] = r
		}
		pubIDs = pubIDs[n:]
	}
	return out, nil
}

func (s *Service) loadMaxLogTimeBySKU(ctx context.Context, tenantID int64, skuIDs []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	out := map[uuid.UUID]time.Time{}
	if len(skuIDs) == 0 || s == nil || s.DB == nil {
		return out, nil
	}
	if s.DB.Dialector.Name() == "sqlite" && !s.DB.Migrator().HasColumn(&InventoryChangeLog{}, "product_sku_id") {
		return out, nil
	}
	type row struct {
		SK uuid.UUID           `gorm:"column:product_sku_id"`
		Tm repository.ReadTime `gorm:"column:tm"`
	}
	var rows []row
	if err := s.DB.WithContext(ctx).Model(&InventoryChangeLog{}).
		Select("product_sku_id, MAX(created_at) AS tm").
		Where("tenant_id = ? AND product_sku_id IN ?", tenantID, skuIDs).
		Group("product_sku_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.SK] = time.Time(r.Tm)
	}
	return out, nil
}

func platformLineStatus(localStock int, platformStock *int, mismatchTh int, mismatchEnabled bool) string {
	if platformStock == nil {
		return PlatformStockUnknown
	}
	if !mismatchEnabled {
		return PlatformStockSynced
	}
	d := uint(max(localStock, *platformStock)) - uint(min(localStock, *platformStock))
	if d > uint(mismatchTh) {
		return PlatformStockMismatch
	}
	return PlatformStockSynced
}

func appendUnique(slice []string, v string) []string {
	for _, x := range slice {
		if x == v {
			return slice
		}
	}
	return append(slice, v)
}

// Explicit filters count stock facts independently of notification switches.
func explicitAlertFilter(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case AlertTypeLowStock, AlertTypeOutOfStock, AlertTypeBelowSafetyStock, AlertTypePlatformStockMismatch, AlertTypePlatformStockUnknown, AlertTypeInventorySyncFailed, "low_or_out":
		return true
	}
	return false
}

// ListInventoryAlerts pages SKU rows with stock / platform / sync alert context.
func (s *Service) ListInventoryAlerts(ctx context.Context, q AlertsListQuery) (*AlertsListResult, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	page, ps := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if ps < 1 || ps > 100 {
		ps = 20
	}
	if q.AllowedShopIDs != nil && len(q.AllowedShopIDs) == 0 && q.ShopID == nil {
		return &AlertsListResult{Items: []InventoryAlertEntry{}, Page: page, PageSize: ps}, nil
	}
	pol, err := s.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return nil, err
	}
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (*AlertsListResult, error) {
		scoped := *s
		scoped.DB = tx
		return scoped.alertPage(ctx, q, pol, page, ps)
	})
}

func (s *Service) alertPage(ctx context.Context, q AlertsListQuery, pol inventoryAlertPolicy, page, ps int) (*AlertsListResult, error) {
	scope, err := listAlertScope(q)
	if err != nil {
		return nil, err
	}
	th := pol.PlatformStockMismatchThresh
	var kinds []string
	q.AlertType = strings.ToLower(strings.TrimSpace(q.AlertType))
	if q.AlertType != "" {
		kinds = []string{q.AlertType}
	}
	base := scope.match(ctx, s, q, pol, kinds, true)
	var total int64
	if err := countAlertKeys(ctx, s.DB, base, scope.key(), &total); err != nil {
		return nil, err
	}

	if total == 0 || int64(page-1) > (total-1)/int64(ps) {
		return &AlertsListResult{Items: []InventoryAlertEntry{}, Total: total, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}, nil
	}
	offset := (page - 1) * ps
	var scans []alertSKUScan
	columns := "DISTINCT " + scope.key() + ", sk.product_id, sk.sku_code, sk.sku_name, sk.stock, " + scope.warning() + " AS warning_stock, sk.safety_stock, sk.updated_at, p.title AS product_title"
	if err := base.Select(columns).Order("sk.updated_at DESC, " + scope.key()).Offset(offset).Limit(ps).Scan(&scans).Error; err != nil {
		return nil, err
	}

	skuIDs := make([]uuid.UUID, 0, len(scans))
	for _, r := range scans {
		skuIDs = append(skuIDs, r.ID)
	}

	type alertKey struct{ sku, shop uuid.UUID }
	pubBySKU := map[alertKey][]pubJoinScan{}
	var pubIDs []uuid.UUID
	if len(skuIDs) > 0 {
		var pubs []pubJoinScan
		tx := scope.publications(s.DB.WithContext(ctx)).
			Select(`ps.id AS publication_sku_id, ps.product_sku_id, ps.stock AS platform_stock, ps.sku_code,
   ps.external_sku_id, pp.shop_id, sh.shop_name, pp.platform, pp.external_product_id, pp.last_synced_at`).
			Joins("JOIN product_skus sk ON sk.id = ps.product_sku_id AND sk.product_id = pp.product_id").
			Where("ps.product_sku_id IN ?", skuIDs)
		if scope.shops != nil {
			pairs := make([][]any, 0, len(scans))
			for _, row := range scans {
				pairs = append(pairs, []any{row.ID, row.ShopID})
			}
			tx = tx.Where("(ps.product_sku_id, pp.shop_id) IN ?", pairs)
		}
		if err := tx.Order("pp.shop_id, ps.id").Scan(&pubs).Error; err != nil {
			return nil, err
		}
		for _, p := range pubs {
			if p.ProductSKUID == nil {
				continue
			}
			key := alertKey{sku: *p.ProductSKUID}
			if scope.shops != nil {
				key.shop = p.ShopID
			}
			pubBySKU[key] = append(pubBySKU[key], p)
			pubIDs = append(pubIDs, p.PublicationSKUID)
		}
	}
	taskByPub, err := s.latestAlertTasks(ctx, q.TenantID, pubIDs)
	if err != nil {
		return nil, err
	}
	lastLog, err := s.loadMaxLogTimeBySKU(ctx, q.TenantID, skuIDs)
	if err != nil {
		return nil, err
	}

	items := make([]InventoryAlertEntry, 0, len(scans))
	for _, row := range scans {
		st := product.CalculateSKUStockStatus(derefStock(row.Stock), row.WarningStock, row.SafetyStock)
		alerts := make([]string, 0, 6)
		if pol.EnableInventoryAlerts || explicitAlertFilter(q.AlertType) {
			switch st {
			case product.StockStatusOutOfStock:
				if pol.AlertOutOfStock || explicitAlertFilter(q.AlertType) {
					alerts = append(alerts, AlertTypeOutOfStock)
				}
			case product.StockStatusBelowSafetyStock:
				alerts = append(alerts, AlertTypeBelowSafetyStock)
			case product.StockStatusLowStock:
				alerts = append(alerts, AlertTypeLowStock)
			}
		}

		stocks := make([]PlatformStockAlertEntry, 0, len(pubBySKU[alertKey{row.ID, row.ShopID}]))
		var worstFail *latestTaskScan
		for _, p := range pubBySKU[alertKey{row.ID, row.ShopID}] {
			pl := strings.TrimSpace(strings.ToLower(p.Platform))
			pst := platformLineStatus(derefStock(row.Stock), p.PlatformStock, th, pol.AlertPlatformStockMismatch || q.AlertType == AlertTypePlatformStockMismatch)
			switch pst {
			case PlatformStockUnknown:
				alerts = appendUnique(alerts, AlertTypePlatformStockUnknown)
			case PlatformStockMismatch:
				alerts = appendUnique(alerts, AlertTypePlatformStockMismatch)
			}
			ent := PlatformStockAlertEntry{
				PublicationSKUID:    p.PublicationSKUID,
				ShopID:              p.ShopID,
				ShopName:            p.ShopName,
				Platform:            pl,
				ExternalProductID:   p.ExternalProductID,
				ExternalSKUID:       p.ExternalSKUID,
				PlatformStock:       p.PlatformStock,
				PlatformStockStatus: pst,
				LastSyncedAt:        p.LastSyncedAt,
			}
			if t, ok := taskByPub[p.PublicationSKUID]; ok {
				tidVal := t.TaskID
				ent.LastSyncTaskID = &tidVal
				ent.LastSyncStatus = t.Status
				ent.LastSyncError = clipErr(t.ErrorMessage, 520)
				ca := t.CreatedAt
				ent.LastSyncAt = &ca
				if t.Status == StatusFailed {
					alerts = appendUnique(alerts, AlertTypeInventorySyncFailed)
					cp := t
					if worstFail == nil || cp.CreatedAt.After(worstFail.CreatedAt) {
						worstFail = &cp
					}
				}
			}
			stocks = append(stocks, ent)
		}

		entry := InventoryAlertEntry{
			ProductID:             row.ProductID,
			ProductTitle:          row.ProductTitle,
			ProductSKUID:          row.ID,
			SKUCode:               row.SKUCode,
			SKUName:               row.SKUName,
			Stock:                 derefStock(row.Stock),
			WarningStock:          row.WarningStock,
			SafetyStock:           row.SafetyStock,
			StockStatus:           st,
			AlertTypes:            alerts,
			PublicationCount:      len(stocks),
			PlatformStocks:        stocks,
			LastInventoryChangeAt: ptrTime(lastLog[row.ID]),
		}
		if worstFail != nil {
			tid := worstFail.TaskID
			entry.LastSyncTaskID = &tid
			entry.LastSyncStatus = worstFail.Status
			entry.LastSyncError = clipErr(worstFail.ErrorMessage, 520)
			ca := worstFail.CreatedAt
			entry.LastSyncAt = &ca
		}
		items = append(items, entry)
	}

	return &AlertsListResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   ps,
		TotalPages: pagesOf(total, ps),
	}, nil
}

func ptrTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
