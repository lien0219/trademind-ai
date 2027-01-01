package product

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StockThresholdUpdates computes the status from the stock at UPDATE time,
// even when a warehouse adjustment races a threshold edit.
func StockThresholdUpdates(warning, safety int) map[string]any {
	return map[string]any{
		"warning_stock": warning, "safety_stock": safety,
		"stock_status": gorm.Expr(`CASE
			WHEN COALESCE(stock,0)<=0 THEN ?
			WHEN stock<=? THEN ?
			WHEN stock<=? THEN ?
			ELSE ? END`, StockStatusOutOfStock, safety, StockStatusBelowSafetyStock, warning, StockStatusLowStock, StockStatusNormal),
		"updated_at": time.Now().UTC(),
	}
}

// UpdateSKUStockSettings updates warning / safety lines only (not on-hand stock).
func (s *Service) UpdateSKUStockSettings(c *gin.Context, productID, skuID uuid.UUID, body SKUStockSettingsBody, adminID *uuid.UUID) (*ProductSKU, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("product: no db")
	}
	if err := ValidateSKUStockThresholds(body.WarningStock, body.SafetyStock); err != nil {
		return nil, err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return nil, err
	}
	principal, err := adminperm.LoadPrincipal(c, s.DB)
	if err != nil {
		return nil, err
	}
	if principal == nil || principal.Disabled || principal.SystemContext || principal.TenantID != tenantID {
		return nil, gorm.ErrRecordNotFound
	}
	var out ProductSKU
	tx := s.DB.WithContext(c.Request.Context()).Model(&out).Where("id=? AND product_id=?", skuID, productID)
	result := RestrictSKUStockUpdate(tx, tenantID, principal.OperableStoreIDs()).
		Clauses(clause.Returning{}).Updates(StockThresholdUpdates(body.WarningStock, body.SafetyStock))
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	if s.OpLog != nil {
		_ = s.OpLog.Write(c, operationlog.WriteOpts{
			AdminUserID: adminID,
			Action:      "inventory.stock_alert.update",
			Resource:    "product_sku",
			ResourceID:  skuID.String(),
			Status:      "success",
			Message:     fmt.Sprintf("productId=%s warning=%d safety=%d", productID.String(), body.WarningStock, body.SafetyStock),
		})
	}
	return &out, nil
}

// RestrictSKUStockUpdate scopes an UPDATE on product_skus. Visibility of a
// single listing does not grant control over other stores using the same SKU.
// Unpublished drafts still use their product's publish configuration.
func RestrictSKUStockUpdate(tx *gorm.DB, tenant int64, ids []uuid.UUID) *gorm.DB {
	tx = tx.Where("product_id IN (SELECT id FROM products WHERE tenant_id=? AND deleted_at IS NULL)", tenant)
	if ids == nil {
		return tx
	}
	if len(ids) == 0 {
		return tx.Where("1=0")
	}
	allowed := repository.UUIDSet(tx, ids)
	return tx.Where(`EXISTS (
		SELECT 1 FROM shops sh WHERE sh.tenant_id=? AND sh.deleted_at IS NULL AND sh.id IN ?
		AND (EXISTS (SELECT 1 FROM product_platform_publish_configs cfg
			WHERE cfg.product_id=product_skus.product_id AND cfg.shop_id=sh.id)
		OR EXISTS (SELECT 1 FROM product_publications pp
			WHERE pp.product_id=product_skus.product_id AND pp.shop_id=sh.id AND pp.tenant_id=sh.tenant_id AND pp.deleted_at IS NULL))
	) AND NOT EXISTS (
		SELECT 1 FROM product_publication_skus ps
		JOIN product_publications pp ON pp.id=ps.publication_id AND pp.deleted_at IS NULL
		JOIN shops sh ON sh.id=pp.shop_id AND sh.tenant_id=pp.tenant_id AND sh.deleted_at IS NULL
		WHERE ps.product_sku_id=product_skus.id AND pp.product_id=product_skus.product_id
		AND pp.tenant_id=? AND pp.shop_id NOT IN ?
	)`, tenant, allowed, tenant, allowed)
}
