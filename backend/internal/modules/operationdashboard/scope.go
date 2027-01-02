package operationdashboard

import (
	"errors"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// Scope carries RBAC store filters for dashboard aggregation.
type Scope struct {
	denyInventory, denyOrders, denyTasks, denyConfig, denyAlerts, denyCustomer bool
	CanViewCustomer                                                            bool
	AllowedShopIDs                                                             []uuid.UUID // nil = admin (all stores)
	IsAdmin                                                                    bool
	TenantID                                                                   *int64
}

var errDashboardScope = errors.New("dashboard scope unavailable")

func scopeFromContext(c *gin.Context, db *gorm.DB) (Scope, error) {
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return Scope{}, errDashboardScope
	}
	p, err := adminperm.LoadPrincipal(c, db)
	if err != nil || p == nil || p.Disabled || p.TenantID != tenantID {
		return Scope{}, errDashboardScope
	}
	return Scope{
		denyInventory: !p.Can(adminperm.PermInventoryView), denyOrders: !p.Can(adminperm.PermOrderView),
		denyCustomer: !p.Can(adminperm.PermCustomerView),
		denyAlerts:   !p.Can(adminperm.PermAlertsRead) && !p.Can(adminperm.PermTaskRetry),
		denyTasks:    !p.Can(adminperm.PermTaskRetry), denyConfig: !p.Can(adminperm.PermSettingsManage),
		IsAdmin: p.IsAdmin(), CanViewCustomer: p.Can(adminperm.PermCustomerView),
		AllowedShopIDs: p.AllowedStoreIDs(), TenantID: &tenantID,
	}, nil
}

func (sc Scope) permitsShop(id uuid.UUID) bool {
	return id != uuid.Nil && (sc.IsAdmin || slices.Contains(sc.AllowedShopIDs, id))
}

func (sc Scope) applyShopColumn(tx *gorm.DB, column string) *gorm.DB {
	if tx == nil || sc.IsAdmin {
		return tx
	}
	if len(sc.AllowedShopIDs) == 0 {
		return tx.Where("1 = 0")
	}
	col := column
	if col == "" {
		col = "shop_id"
	}
	return tx.Where(col+" IN ?", repository.UUIDSet(tx, sc.AllowedShopIDs))
}

func (sc Scope) applyProductScope(tx *gorm.DB) *gorm.DB {
	if tx == nil || sc.IsAdmin {
		return tx
	}
	if len(sc.AllowedShopIDs) == 0 {
		return tx.Where("1 = 0")
	}
	return tx.Where(`products.id IN (
		SELECT product_id FROM product_platform_publish_configs WHERE shop_id IN ?
		UNION ALL
		SELECT product_id FROM product_publications WHERE tenant_id = ? AND shop_id IN ? AND deleted_at IS NULL
	)`, repository.UUIDSet(tx, sc.AllowedShopIDs), sc.TenantID, repository.UUIDSet(tx, sc.AllowedShopIDs))
}

// applyProductIDScope restricts a child query that carries a product ID but
// does not join the products table itself. Unassigned products stay hidden
// from scoped roles because they have no authorized shop linkage.
func (sc Scope) applyProductIDScope(tx *gorm.DB, tenantID int64, column string) *gorm.DB {
	if tx == nil || sc.IsAdmin {
		return tx
	}
	if len(sc.AllowedShopIDs) == 0 {
		return tx.Where("1 = 0")
	}
	if column == "" {
		column = "product_id"
	}
	return tx.Where(column+` IN (
		SELECT p.id FROM products p
		WHERE p.tenant_id = ? AND p.deleted_at IS NULL AND p.id IN (
			SELECT product_id FROM product_platform_publish_configs WHERE shop_id IN ?
			UNION ALL
			SELECT product_id FROM product_publications WHERE tenant_id = ? AND shop_id IN ? AND deleted_at IS NULL
		)
	)`, tenantID, repository.UUIDSet(tx, sc.AllowedShopIDs), sc.TenantID, repository.UUIDSet(tx, sc.AllowedShopIDs))
}

// applyBatchScope restricts batches through their product-linked tasks. A
// batch is visible to a scoped role only when at least one task belongs to an
// authorized product in the current tenant.
func (sc Scope) applyBatchScope(tx *gorm.DB, tenantID int64) *gorm.DB {
	if tx == nil || sc.IsAdmin {
		return tx
	}
	if len(sc.AllowedShopIDs) == 0 {
		return tx.Where("1 = 0")
	}
	return tx.Where(`(
		EXISTS (
			SELECT 1 FROM ai_tasks at
			JOIN products p ON p.id = at.product_id
			WHERE at.batch_id = ai_operation_batches.id
			  AND p.tenant_id = ? AND p.deleted_at IS NULL
			  AND p.id IN (
				SELECT product_id FROM product_platform_publish_configs WHERE shop_id IN ?
				UNION ALL
				SELECT product_id FROM product_publications WHERE tenant_id = ? AND shop_id IN ? AND deleted_at IS NULL
			  )
		)
		OR EXISTS (
			SELECT 1 FROM image_tasks it
			JOIN products p2 ON p2.id = it.product_id AND it.tenant_id = p2.tenant_id
			WHERE it.batch_id = ai_operation_batches.id
			  AND p2.tenant_id = ? AND p2.deleted_at IS NULL
			  AND p2.id IN (
				SELECT product_id FROM product_platform_publish_configs WHERE shop_id IN ?
				UNION ALL
				SELECT product_id FROM product_publications WHERE tenant_id = ? AND shop_id IN ? AND deleted_at IS NULL
			  )
		)
	)`, tenantID, repository.UUIDSet(tx, sc.AllowedShopIDs), tenantID, repository.UUIDSet(tx, sc.AllowedShopIDs), tenantID, repository.UUIDSet(tx, sc.AllowedShopIDs), sc.TenantID, repository.UUIDSet(tx, sc.AllowedShopIDs))
}
