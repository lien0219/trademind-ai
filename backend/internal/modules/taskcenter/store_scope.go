package taskcenter

import (
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// DashboardAlertScope reuses the same source and store authorization as ListAlerts.
func DashboardAlertScope(q *gorm.DB, tenantID int64, allowed []uuid.UUID) *gorm.DB {
	if allowed != nil && len(allowed) == 0 {
		return q.Where("1=0")
	}
	return applyTaskAlertStoreScope(q, tenantID, allowed != nil, allowed)
}

// applyTaskAlertStoreScope applies the same tenant and store boundary to alerts
// and their notification history. Only known tenant-owned source types and
// known tenant-scoped shop task tables are eligible for non-admin results.
func applyTaskAlertStoreScope(q *gorm.DB, tenantID int64, restrict bool, allowed []uuid.UUID) *gorm.DB {
	if !restrict {
		return q
	}
	condition := `(
		(task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM collect_tasks WHERE tenant_id = ?))
		OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM image_tasks WHERE tenant_id = ?))
		OR (task_type = ? AND source_id IN (SELECT CAST(i.id AS text) FROM ai_product_text_items i JOIN products p ON p.id = i.product_id WHERE p.tenant_id = ? AND p.deleted_at IS NULL))
		OR (task_type = ? AND source_id IN (SELECT CAST(i.id AS text) FROM ai_product_image_items i JOIN products p ON p.id = i.product_id WHERE p.tenant_id = ? AND p.deleted_at IS NULL))
		OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM customer_failure_events WHERE shop_id IS NULL AND conversation_id IN (SELECT id FROM customer_conversations WHERE tenant_id = ? AND deleted_at IS NULL AND shop_id IS NULL)))
	)`
	args := []any{TaskTypeCollect, tenantID, TaskTypeImage, tenantID, TaskTypeAIText, tenantID, TaskTypeAIImage, tenantID, TaskTypeCustomerFailure, tenantID}
	if len(allowed) > 0 {
		ids := repository.UUIDSet(q, allowed)
		condition += ` OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM order_sync_tasks WHERE tenant_id = ? AND shop_id IN (SELECT id FROM shops WHERE tenant_id = ? AND deleted_at IS NULL AND id IN ?)))`
		args = append(args, TaskTypeOrderSync, tenantID, tenantID, ids)
		condition += ` OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM customer_message_sync_tasks WHERE tenant_id = ? AND shop_id IN (SELECT id FROM shops WHERE tenant_id = ? AND deleted_at IS NULL AND id IN ?)))`
		args = append(args, TaskTypeCustomerMessageSync, tenantID, tenantID, ids)
		condition += ` OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM product_publish_tasks WHERE tenant_id = ? AND shop_id IN (SELECT id FROM shops WHERE tenant_id = ? AND deleted_at IS NULL AND id IN ?)))`
		args = append(args, TaskTypeProductPublish, tenantID, tenantID, ids)
		condition += ` OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM inventory_sync_tasks WHERE tenant_id = ? AND shop_id IN (SELECT id FROM shops WHERE tenant_id = ? AND deleted_at IS NULL AND id IN ?)))`
		args = append(args, TaskTypeInventorySync, tenantID, tenantID, ids)
		condition += ` OR (task_type = ? AND source_id IN (SELECT CAST(id AS text) FROM customer_failure_events WHERE shop_id IN (SELECT id FROM shops WHERE tenant_id = ? AND deleted_at IS NULL AND id IN ?) AND EXISTS (SELECT 1 FROM customer_conversations c WHERE c.id=customer_failure_events.conversation_id AND c.tenant_id=? AND c.deleted_at IS NULL AND c.shop_id=customer_failure_events.shop_id)))`
		args = append(args, TaskTypeCustomerFailure, tenantID, ids, tenantID)
	}
	// Keep the source-tenant branches and every dynamically added store branch
	// in one predicate. Without this outer group, SQL evaluates
	// `tenant_id = ? AND source_scope OR store_scope`, allowing the OR branches
	// to return alerts from other tenants.
	return q.Where("("+condition+")", args...)
}
