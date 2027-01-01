package operationdashboard

import (
	"context"
	"time"

	"gorm.io/gorm"
)

func (s *Service) productTimeScope(ctx context.Context, q Query) *gorm.DB {
	tx := s.DB.WithContext(ctx).Table("products AS products")
	tx = tx.Where("products.tenant_id = ?", dashboardTenantID(q))
	tx = tx.Where("products.deleted_at IS NULL")
	tx = s.applyProductScope(tx, q)
	return q.Scope.applyProductScope(tx)
}

// Avoid a second scan for an empty or unavailable count.
func scanOptionalMaxTime(tx *gorm.DB, count int64) *time.Time {
	if count <= 0 {
		return nil
	}
	var rows []struct{ UpdatedAt time.Time }
	if err := readRecent(tx.Order("updated_at DESC").Limit(1), "last_failure", "updated_at", &rows); err != nil || len(rows) == 0 {
		return nil
	}
	return &rows[0].UpdatedAt
}
