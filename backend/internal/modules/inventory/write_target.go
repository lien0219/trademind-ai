package inventory

import (
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Prepared before the HTTP call. The success transaction already owns the
// listing SKU and task. Lock their current parents and credential revision
// while committing the mirror, so that a rotated account cannot inherit it.
type inventoryWriteTarget struct {
	productUpdatedAt time.Time
	task             *InventorySyncTask
	store            *shop.Shop
	auth             shop.ProviderAuthRevision
	sku              *product.ProductSKU
	pub              *productpublish.ProductPublication
	line             *productpublish.ProductPublicationSKU
}

func (t inventoryWriteTarget) validate(db *gorm.DB, lock bool) error {
	q := db.Table("product_publication_skus AS ps").
		Joins("JOIN product_publications pp ON pp.id=ps.publication_id AND pp.deleted_at IS NULL").
		Joins("JOIN shops sh ON sh.id=pp.shop_id AND sh.tenant_id=pp.tenant_id AND sh.deleted_at IS NULL").
		Joins("JOIN products p ON p.id=pp.product_id AND p.tenant_id=pp.tenant_id AND p.deleted_at IS NULL").
		Joins("JOIN product_skus sk ON sk.id=ps.product_sku_id AND sk.product_id=p.id").
		Where("pp.id=? AND pp.tenant_id=? AND pp.platform=? AND pp.external_product_id=? AND pp.updated_at=? AND pp.status=?", t.pub.ID, t.task.TenantID, t.pub.Platform, t.pub.ExternalProductID, t.pub.UpdatedAt, t.pub.Status).
		Where("p.id=? AND p.status<>? AND sk.id=? AND sk.updated_at=? AND COALESCE(sk.sku_code,'')=?", t.task.ProductID, product.StatusArchived, t.sku.ID, t.sku.UpdatedAt, t.sku.SKUCode).
		Where("p.updated_at=?", t.productUpdatedAt).Where(map[string]any{"sk.stock": t.sku.Stock, "ps.stock": t.line.Stock}).
		Where("ps.id=? AND ps.updated_at=? AND ps.external_sku_id=? AND COALESCE(ps.bind_status,'')=?", t.line.ID, t.line.UpdatedAt, t.line.ExternalSKUID, t.line.BindStatus).
		Where("sh.id=? AND sh.updated_at=? AND sh.status=? AND sh.auth_status=? AND sh.platform=? AND COALESCE(sh.external_shop_id,'')=?", t.store.ID, t.store.UpdatedAt, t.store.Status, t.store.AuthStatus, t.store.Platform, t.store.ExternalShopID)
	if t.auth.ID != uuid.Nil {
		q = q.Joins("JOIN shop_auth_tokens tok ON tok.shop_id=sh.id AND tok.deleted_at IS NULL").
			Where("tok.id=? AND tok.platform=sh.platform AND tok.updated_at=? AND tok.token_version=? AND tok.reauthorization_required=?", t.auth.ID, t.auth.UpdatedAt, t.auth.Version, false)
	} else {
		q = q.Where("NOT EXISTS (SELECT 1 FROM shop_auth_tokens tok WHERE tok.shop_id=sh.id AND tok.deleted_at IS NULL)")
	}
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	var ids []uuid.UUID
	if err := q.Pluck("ps.id", &ids).Error; err != nil {
		return err
	}
	if len(ids) != 1 {
		return errListingChanged
	}
	return nil
}
