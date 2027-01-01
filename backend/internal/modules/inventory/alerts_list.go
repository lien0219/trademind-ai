package inventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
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
	TenantID      int64
	Keyword       string
	ProductID     *uuid.UUID
	ProductSKUID  *uuid.UUID
	ProductSKUIDs []uuid.UUID
	Platform      string
	ShopID        *uuid.UUID
	StockStatus   string
	OnlyPublished bool
}

func (s *Service) buildSKUAlertBaseTX(ctx context.Context, q skuAlertBaseQuery) *gorm.DB {
	tx := s.DB.WithContext(ctx).Table("product_skus AS sk").
		Select(`sk.id, sk.product_id, sk.sku_code, sk.sku_name, sk.stock, sk.warning_stock, sk.safety_stock, sk.updated_at, p.title AS product_title`).
		Joins("INNER JOIN products p ON p.id = sk.product_id AND p.deleted_at IS NULL")
	tx = tx.Where("p.tenant_id = ?", q.TenantID)
	if pid := q.ProductID; pid != nil && *pid != uuid.Nil {
		tx = tx.Where("sk.product_id = ?", *pid)
	}
	if len(q.ProductSKUIDs) > 0 {
		tx = tx.Where("sk.id IN ?", q.ProductSKUIDs)
	} else if sid := q.ProductSKUID; sid != nil && *sid != uuid.Nil {
		tx = tx.Where("sk.id = ?", *sid)
	}
	kw := strings.TrimSpace(q.Keyword)
	if kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		tx = tx.Where("LOWER(p.title) LIKE ? OR LOWER(sk.sku_code) LIKE ? OR LOWER(sk.sku_name) LIKE ?", like, like, like)
	}
	pl := strings.TrimSpace(strings.ToLower(q.Platform))
	if pl != "" {
		tx = tx.Joins(`INNER JOIN product_publication_skus pps_pf ON pps_pf.product_sku_id = sk.id`).
			Joins(`INNER JOIN product_publications pp_pf ON pp_pf.id = pps_pf.publication_id AND pp_pf.tenant_id = ? AND pp_pf.deleted_at IS NULL`, q.TenantID).
			Where("LOWER(pp_pf.platform) = ?", pl)
	}
	if shop := q.ShopID; shop != nil && *shop != uuid.Nil {
		tx = tx.Joins("LEFT JOIN tenant_shop_inventory_overrides tso ON tso.tenant_id = ? AND tso.shop_id = ?", q.TenantID, *shop).
			Select(`sk.id, sk.product_id, sk.sku_code, sk.sku_name, sk.stock,
                COALESCE(tso.warning_stock, sk.warning_stock) AS warning_stock,
                sk.safety_stock, sk.updated_at, p.title AS product_title`)
		tx = tx.Joins(`INNER JOIN product_publication_skus pps_shop ON pps_shop.product_sku_id = sk.id`).
			Joins(`INNER JOIN product_publications pp_shop ON pp_shop.id = pps_shop.publication_id AND pp_shop.tenant_id = ? AND pp_shop.deleted_at IS NULL AND pp_shop.shop_id = ?`, q.TenantID, *shop)
	}
	if q.OnlyPublished {
		tx = tx.Where(`EXISTS (
			SELECT 1 FROM product_publication_skus ppsx
			INNER JOIN product_publications ppx ON ppx.id = ppsx.publication_id AND ppx.tenant_id = ? AND ppx.deleted_at IS NULL
			WHERE ppsx.product_sku_id = sk.id
		)`, q.TenantID)
	}
	warningLine := "sk.warning_stock"
	if q.ShopID != nil && *q.ShopID != uuid.Nil {
		warningLine = "COALESCE(tso.warning_stock, sk.warning_stock)"
	}
	return filterStockStatus(tx, q.StockStatus, warningLine)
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
		tx = tx.Where("COALESCE(sk.stock,0) > " + warningLine)
	}
	return tx
}

// applyAlertsSQLAlertTypesOR restricts to SKUs matching any of the given alert dimensions (OR).
func (s *Service) applyAlertsSQLAlertTypesOR(tx *gorm.DB, alertTypes []string, th int, tenantID int64) *gorm.DB {
	if len(alertTypes) == 0 {
		return tx
	}
	parts := make([]string, 0, len(alertTypes))
	args := make([]any, 0, 4)
	for _, raw := range alertTypes {
		at := strings.TrimSpace(strings.ToLower(raw))
		if at == "" {
			continue
		}
		switch at {
		case AlertTypeOutOfStock:
			parts = append(parts, outOfStockSQL)
		case AlertTypeLowStock:
			parts = append(parts, `(COALESCE(sk.stock,0) > 0
			AND (sk.safety_stock = 0 OR COALESCE(sk.stock,0) > sk.safety_stock)
			AND COALESCE(sk.stock,0) <= sk.warning_stock)`)
		case AlertTypeBelowSafetyStock:
			parts = append(parts, belowSafetySQL)
		case AlertTypePlatformStockUnknown:
			parts = append(parts, `EXISTS (
			SELECT 1 FROM product_publication_skus ppsu
			INNER JOIN product_publications ppu ON ppu.id = ppsu.publication_id AND ppu.tenant_id = ? AND ppu.deleted_at IS NULL
			WHERE ppsu.product_sku_id = sk.id AND ppsu.stock IS NULL
		)`)
			args = append(args, tenantID)
		case AlertTypePlatformStockMismatch:
			parts = append(parts, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM product_publication_skus ppsm
			INNER JOIN product_publications ppm ON ppm.id = ppsm.publication_id AND ppm.tenant_id = ? AND ppm.deleted_at IS NULL
			WHERE ppsm.product_sku_id = sk.id AND ppsm.stock IS NOT NULL
				AND ABS(COALESCE(sk.stock,0) - ppsm.stock) > %d
		)`, th))
			args = append(args, tenantID)
		case AlertTypeInventorySyncFailed:
			parts = append(parts, `EXISTS (
			SELECT 1 FROM product_publication_skus ppsf
			INNER JOIN inventory_sync_tasks tf ON tf.publication_sku_id = ppsf.id AND tf.tenant_id = ?
			WHERE ppsf.product_sku_id = sk.id
				AND tf.status = ?
				AND NOT EXISTS (
					SELECT 1 FROM inventory_sync_tasks tf2
					WHERE tf2.tenant_id = ? AND tf2.publication_sku_id = ppsf.id AND tf2.created_at > tf.created_at
				)
		)`)
			args = append(args, tenantID, StatusFailed, tenantID)
		default:
			continue
		}
	}
	if len(parts) == 0 {
		return tx
	}
	return tx.Where("("+strings.Join(parts, " OR ")+")", args...)
}

func (s *Service) applyAlertsSQLAlertType(tx *gorm.DB, alertType string, th int, tenantID int64, shopScoped ...bool) *gorm.DB {
	warningLine := "sk.warning_stock"
	if len(shopScoped) > 0 && shopScoped[0] {
		warningLine = "COALESCE(tso.warning_stock, sk.warning_stock)"
	}
	at := strings.TrimSpace(strings.ToLower(alertType))
	switch at {
	case AlertTypeOutOfStock:
		return tx.Where(outOfStockSQL)
	case AlertTypeLowStock:
		return tx.Where(lowStockSQL(warningLine))
	case AlertTypeBelowSafetyStock:
		return tx.Where(belowSafetySQL)
	case AlertTypePlatformStockUnknown:
		return tx.Where(`EXISTS (
			SELECT 1 FROM product_publication_skus ppsu
			INNER JOIN product_publications ppu ON ppu.id = ppsu.publication_id AND ppu.tenant_id = ? AND ppu.deleted_at IS NULL
			WHERE ppsu.product_sku_id = sk.id AND ppsu.stock IS NULL
		)`, tenantID)
	case AlertTypePlatformStockMismatch:
		return tx.Where(fmt.Sprintf(`EXISTS (
			SELECT 1 FROM product_publication_skus ppsm
			INNER JOIN product_publications ppm ON ppm.id = ppsm.publication_id AND ppm.tenant_id = ? AND ppm.deleted_at IS NULL
			WHERE ppsm.product_sku_id = sk.id AND ppsm.stock IS NOT NULL
				AND ABS(COALESCE(sk.stock,0) - ppsm.stock) > %d
		)`, th), tenantID)
	case AlertTypeInventorySyncFailed:
		return tx.Where(`EXISTS (
			SELECT 1 FROM product_publication_skus ppsf
			INNER JOIN inventory_sync_tasks tf ON tf.publication_sku_id = ppsf.id AND tf.tenant_id = ?
			WHERE ppsf.product_sku_id = sk.id
				AND tf.status = ?
				AND NOT EXISTS (
					SELECT 1 FROM inventory_sync_tasks tf2
					WHERE tf2.tenant_id = ? AND tf2.publication_sku_id = ppsf.id AND tf2.created_at > tf.created_at
				)
		)`, tenantID, StatusFailed, tenantID)
	default:
		return tx
	}
}

func (s *Service) applyNonNormalAlertScope(tx *gorm.DB, pol inventoryAlertPolicy, mismatchTh int, tenantID int64, shopScoped ...bool) *gorm.DB {
	warningLine := "sk.warning_stock"
	if len(shopScoped) > 0 && shopScoped[0] {
		warningLine = "COALESCE(tso.warning_stock, sk.warning_stock)"
	}
	local := "(FALSE)"
	if pol.EnableInventoryAlerts {
		local = "COALESCE(sk.stock, 0) <= " + warningLine
	}
	platMismatch := "FALSE"
	if pol.AlertPlatformStockMismatch {
		platMismatch = fmt.Sprintf("(pps0.stock IS NOT NULL AND ABS(COALESCE(sk.stock,0) - pps0.stock) > %d)", mismatchTh)
	}
	q := `
(
  (` + local + `)
  OR EXISTS (
    SELECT 1 FROM product_publication_skus pps0
    INNER JOIN product_publications pp0 ON pp0.id = pps0.publication_id AND pp0.tenant_id = ? AND pp0.deleted_at IS NULL
    WHERE pps0.product_sku_id = sk.id
    AND (
      pps0.stock IS NULL
      OR (` + platMismatch + `)
      OR EXISTS (
        SELECT 1 FROM inventory_sync_tasks t0
        WHERE t0.tenant_id = ? AND t0.publication_sku_id = pps0.id
          AND t0.status = ?
          AND NOT EXISTS (
            SELECT 1 FROM inventory_sync_tasks t1
            WHERE t1.tenant_id = ? AND t1.publication_sku_id = pps0.id
              AND t1.created_at > t0.created_at
          )
      )
    )
  )
)`
	return tx.Where(q, tenantID, tenantID, StatusFailed, tenantID)
}

func (s *Service) loadLatestTasksByPubSKU(ctx context.Context, tenantID int64, pubIDs []uuid.UUID) map[uuid.UUID]latestTaskScan {
	out := map[uuid.UUID]latestTaskScan{}
	if len(pubIDs) == 0 {
		return out
	}
	var rows []latestTaskScan
	_ = s.DB.WithContext(ctx).Raw(`
SELECT DISTINCT ON (publication_sku_id)
  publication_sku_id, id, status, error_message, finished_at, created_at
FROM inventory_sync_tasks
WHERE publication_sku_id IN ?
  AND tenant_id = ?
ORDER BY publication_sku_id, created_at DESC
`, pubIDs, tenantID).Scan(&rows).Error
	for _, r := range rows {
		out[r.PublicationSKUID] = r
	}
	return out
}

func (s *Service) latestAlertTasks(ctx context.Context, tenantID int64, pubIDs []uuid.UUID) (map[uuid.UUID]latestTaskScan, error) {
	out := map[uuid.UUID]latestTaskScan{}
	if len(pubIDs) == 0 {
		return out, nil
	}
	var rows []latestTaskScan
	err := s.DB.WithContext(ctx).Raw(`
 SELECT publication_sku_id, id, status, error_message, finished_at, created_at FROM (
 SELECT tf.publication_sku_id, tf.id, tf.status, tf.error_message, tf.finished_at, tf.created_at,
 ROW_NUMBER() OVER (PARTITION BY tf.publication_sku_id ORDER BY tf.created_at DESC, CASE WHEN tf.status = ? THEN 0 ELSE 1 END, tf.id DESC) AS rn
 FROM inventory_sync_tasks tf
 JOIN product_publication_skus ps ON ps.id = tf.publication_sku_id
 JOIN product_publications pp ON pp.id = ps.publication_id AND pp.tenant_id = tf.tenant_id AND pp.shop_id = tf.shop_id AND pp.deleted_at IS NULL
 WHERE tf.publication_sku_id IN ? AND tf.tenant_id = ?
 ) ranked WHERE rn = 1`, StatusFailed, pubIDs, tenantID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.PublicationSKUID] = r
	}
	return out, nil
}

func (s *Service) loadMaxLogTimeBySKU(ctx context.Context, tenantID int64, skuIDs []uuid.UUID) map[uuid.UUID]time.Time {
	out := map[uuid.UUID]time.Time{}
	if len(skuIDs) == 0 || s == nil || s.DB == nil {
		return out
	}
	if !s.DB.Migrator().HasColumn(&InventoryChangeLog{}, "product_sku_id") {
		return out
	}
	type row struct {
		SK uuid.UUID `gorm:"column:product_sku_id"`
		Tm time.Time `gorm:"column:tm"`
	}
	var rows []row
	_ = s.DB.WithContext(ctx).Model(&InventoryChangeLog{}).
		Select("product_sku_id, MAX(created_at) AS tm").
		Where("tenant_id = ? AND product_sku_id IN ?", tenantID, skuIDs).
		Group("product_sku_id").
		Scan(&rows).Error
	for _, r := range rows {
		out[r.SK] = r.Tm
	}
	return out
}

func platformLineStatus(localStock int, platformStock *int, mismatchTh int, mismatchEnabled bool) string {
	if platformStock == nil {
		return PlatformStockUnknown
	}
	if !mismatchEnabled {
		return PlatformStockSynced
	}
	d := localStock - *platformStock
	if d < 0 {
		d = -d
	}
	if d > mismatchTh {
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
	scope, err := listAlertScope(q)
	if err != nil {
		return nil, err
	}
	th := pol.PlatformStockMismatchThresh
	base := scope.filtered(ctx, s, q, pol)
	var total int64
	if err := countAlertKeys(ctx, s.DB, base, scope.key(), &total); err != nil {
		return nil, err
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
	lastLog := s.loadMaxLogTimeBySKU(ctx, q.TenantID, skuIDs)

	items := make([]InventoryAlertEntry, 0, len(scans))
	for _, row := range scans {
		st := product.CalculateSKUStockStatus(derefStock(row.Stock), row.WarningStock, row.SafetyStock)
		alerts := make([]string, 0, 6)
		if pol.EnableInventoryAlerts {
			switch st {
			case product.StockStatusOutOfStock:
				if pol.AlertOutOfStock {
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
			pst := platformLineStatus(derefStock(row.Stock), p.PlatformStock, th, pol.AlertPlatformStockMismatch)
			switch pst {
			case PlatformStockUnknown:
				alerts = appendUnique(alerts, AlertTypePlatformStockUnknown)
			case PlatformStockMismatch:
				if pol.AlertPlatformStockMismatch {
					alerts = appendUnique(alerts, AlertTypePlatformStockMismatch)
				}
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
		if q.IncludeNormal || len(entry.AlertTypes) > 0 || explicitAlertFilter(q.AlertType) {
			items = append(items, entry)
		}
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
