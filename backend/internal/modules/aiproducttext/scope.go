package aiproducttext

import (
	"context"

	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

func (s *Service) visibleProducts(ctx context.Context) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&product.Product{})
	tc, err := security.RequireTenantContext(ctx)
	if err != nil {
		return tx.Where("1 = 0")
	}
	return adminperm.RestrictProductStores(tx.Where("products.tenant_id = ?", tc.TenantID), tc.ShopScope)
}

// A batch summary and its input describe the whole selection. Never show a
// partial batch as if all its products were visible to the current operator.
func (s *Service) visibleBatches(ctx context.Context) *gorm.DB {
	tx := s.DB.WithContext(ctx).Model(&AIProductTextBatch{})
	tc, err := security.RequireTenantContext(ctx)
	if err != nil {
		return tx.Where("1 = 0")
	}
	return tx.Where("ai_product_text_batches.tenant_id = ?", tc.TenantID).
		Where(`NOT EXISTS (SELECT 1 FROM ai_product_text_items i WHERE i.batch_id = ai_product_text_batches.id AND i.deleted_at IS NULL AND i.product_id NOT IN (?))`, s.visibleProducts(ctx).Select("products.id"))
}

func (s *Service) visibleItems(ctx context.Context) *gorm.DB {
	return s.DB.WithContext(ctx).Model(&AIProductTextItem{}).Where("batch_id IN (?)", s.visibleBatches(ctx).Select("ai_product_text_batches.id"))
}
