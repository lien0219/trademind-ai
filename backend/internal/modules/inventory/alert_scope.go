package inventory

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// alertScope is shared by the read-only list, counts and sample. An unrestricted
// read has one row per SKU, a shop-scoped read one per (shop, SKU).
type alertScope struct {
	tenant   int64
	platform string
	shops    []uuid.UUID
}

func listAlertScope(q AlertsListQuery) (alertScope, error) {
	scope := alertScope{q.TenantID, strings.ToLower(strings.TrimSpace(q.Platform)), q.AllowedShopIDs}
	if q.ShopID != nil {
		if *q.ShopID == uuid.Nil || scope.shops != nil && !slices.Contains(scope.shops, *q.ShopID) {
			return alertScope{}, errors.New("inventory: invalid alert scope")
		}
		scope.shops = []uuid.UUID{*q.ShopID}
	}
	return scope, nil
}

func (a alertScope) publications(tx *gorm.DB) *gorm.DB {
	tx = tx.Table("product_publication_skus AS ps").
		Joins("JOIN product_publications pp ON pp.id = ps.publication_id AND pp.tenant_id = ? AND pp.deleted_at IS NULL", a.tenant).
		Joins("JOIN shops sh ON sh.id = pp.shop_id AND sh.tenant_id = pp.tenant_id AND sh.deleted_at IS NULL")
	if a.shops != nil {
		tx = tx.Where("pp.shop_id IN ?", a.shops)
	}
	if a.platform != "" {
		tx = tx.Where("LOWER(pp.platform) = ?", a.platform)
	}
	return tx
}

func (a alertScope) warning() string {
	if a.shops != nil {
		return "COALESCE(tso.warning_stock, sk.warning_stock)"
	}
	return "sk.warning_stock"
}

func (a alertScope) key() string {
	if a.shops != nil {
		return "sk.id, b.shop_id"
	}
	return "sk.id"
}

const (
	outOfStockSQL  = "COALESCE(sk.stock,0) <= 0"
	belowSafetySQL = "sk.safety_stock > 0 AND COALESCE(sk.stock,0) > 0 AND COALESCE(sk.stock,0) <= sk.safety_stock"
	mismatchSQL    = "(b.stock IS NOT NULL AND ABS(COALESCE(sk.stock,0) - b.stock) > ?)"
	// Any failure at the latest timestamp counts, including ties.
	latestFailureSQL = `tf.tenant_id = ? AND tf.shop_id = b.shop_id AND tf.publication_sku_id = b.id
 AND tf.status = ? AND NOT EXISTS (
 SELECT 1 FROM inventory_sync_tasks newer
 WHERE newer.tenant_id = tf.tenant_id AND newer.shop_id = tf.shop_id AND newer.publication_sku_id = tf.publication_sku_id
 AND newer.created_at > tf.created_at)`
	failedBindingSQL = "EXISTS (SELECT 1 FROM inventory_sync_tasks tf WHERE " + latestFailureSQL + ")"
)

func lowStockSQL(warning string) string {
	return "COALESCE(sk.stock,0) > 0 AND (sk.safety_stock = 0 OR COALESCE(sk.stock,0) > sk.safety_stock) AND COALESCE(sk.stock,0) <= " + warning
}

// Join the filtered bindings once. A different publication of the same SKU
// cannot satisfy the platform, shop, mismatch or latest-failure predicate.
func (a alertScope) base(ctx context.Context, s *Service, q AlertsListQuery, bindings bool) *gorm.DB {
	tx := s.buildSKUAlertBaseTX(ctx, skuAlertBaseQuery{TenantID: a.tenant, Keyword: q.Keyword, ProductID: q.ProductID, ProductSKUID: q.ProductSKUID})
	required := a.shops != nil || a.platform != "" || q.OnlyPublished
	if required || bindings {
		pubs := a.publications(s.DB.WithContext(ctx)).Select("ps.id, ps.stock, ps.product_sku_id, pp.shop_id, pp.product_id")
		join := "LEFT JOIN"
		if required {
			join = "JOIN"
		}
		tx = tx.Joins(join+" (?) AS b ON b.product_sku_id = sk.id AND b.product_id = sk.product_id", pubs)
	}
	if a.shops != nil {
		tx = tx.Joins("LEFT JOIN tenant_shop_inventory_overrides tso ON tso.tenant_id = ? AND tso.shop_id = b.shop_id", a.tenant)
	}
	return filterStockStatus(tx, q.StockStatus, a.warning())
}

func (a alertScope) filtered(ctx context.Context, s *Service, q AlertsListQuery, pol inventoryAlertPolicy) *gorm.DB {
	kind := strings.ToLower(strings.TrimSpace(q.AlertType))
	bindings := kind == AlertTypePlatformStockMismatch || kind == AlertTypeInventorySyncFailed || kind == AlertTypePlatformStockUnknown || (kind == "" && !q.IncludeNormal)
	tx := a.base(ctx, s, q, bindings)
	switch kind {
	case "low_or_out":
		return tx.Where("((" + lowStockSQL(a.warning()) + ") OR (" + outOfStockSQL + "))")
	case AlertTypeLowStock:
		return tx.Where(lowStockSQL(a.warning()))
	case AlertTypeOutOfStock:
		return tx.Where(outOfStockSQL)
	case AlertTypeBelowSafetyStock:
		return tx.Where(belowSafetySQL)
	case AlertTypePlatformStockMismatch:
		return tx.Where(mismatchSQL, pol.PlatformStockMismatchThresh)
	case AlertTypePlatformStockUnknown:
		return tx.Where("b.id IS NOT NULL AND b.stock IS NULL")
	case AlertTypeInventorySyncFailed:
		return tx.Where(failedBindingSQL, a.tenant, StatusFailed)
	case "":
		if !q.IncludeNormal {
			return tx.Where("((? AND COALESCE(sk.stock,0) <= "+a.warning()+") OR (b.id IS NOT NULL AND (b.stock IS NULL OR (? AND "+mismatchSQL+") OR "+failedBindingSQL+")))",
				pol.EnableInventoryAlerts, pol.AlertPlatformStockMismatch, pol.PlatformStockMismatchThresh, a.tenant, StatusFailed)
		}
	}
	return tx
}
