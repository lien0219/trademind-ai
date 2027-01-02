package operationdashboard

import (
	"context"

	"gorm.io/gorm"
)

func (s *Service) productTimeScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Table("products AS products")
	tx = tx.Where("products.tenant_id = ?", dashboardTenantID(q))
	tx = tx.Where("products.deleted_at IS NULL")
	tx = s.applyProductScope(tx, q)
	return q.Scope.applyProductScope(tx)
}
