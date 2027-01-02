package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"github.com/trademind-ai/trademind/backend/internal/pkg/safefields"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
	"gorm.io/gorm"
)

func (s *Service) shopNameLookup(ctx context.Context, tenantID int64, shopID uuid.UUID) string {
	var sh shop.Shop
	if err := s.DB.WithContext(ctx).First(&sh, "id = ? AND tenant_id = ?", shopID, tenantID).Error; err != nil {
		return ""
	}
	return sh.ShopName
}

// Enrich only the selected task page. Missing historical labels do not
// trigger per-row fallbacks or allow linking to a foreign SKU.
func (s *Service) taskPage(ctx context.Context, keys *gorm.DB) ([]TaskDTO, error) {
	var rows []struct {
		InventorySyncTask      `gorm:"embedded"`
		Label, Code, StoreName string
	}
	const columns = "id,tenant_id,product_id,product_sku_id,publication_id,publication_sku_id,shop_id,platform,task_type," +
		"status,mode,target_stock,started_at,finished_at,error_message,input,output,created_by,batch_id,batch_no,created_at,updated_at"
	err := s.DB.WithContext(ctx).Raw(`SELECT t.*,p.title AS label,sk.sku_code AS code,sh.shop_name AS store_name FROM (?) AS t
		LEFT JOIN products p ON p.id=t.product_id AND p.tenant_id=t.tenant_id AND p.deleted_at IS NULL
		LEFT JOIN product_skus sk ON sk.id=t.product_sku_id AND sk.product_id=p.id
		LEFT JOIN shops sh ON sh.id=t.shop_id AND sh.tenant_id=t.tenant_id AND sh.deleted_at IS NULL
		ORDER BY t.created_at DESC,t.id DESC`, keys.Select(columns)).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]TaskDTO, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		items = append(items, taskToDTO(&r.InventorySyncTask, r.Code, r.Label, r.StoreName))
	}
	return items, nil
}

// Preserve business keys, SKU codes and complete ID arrays. Historical
// provider summaries and options may contain nested credentials.
func syncPayload(raw []byte) any {
	var data any
	if len(raw) == 0 || json.Unmarshal(raw, &data) != nil {
		return nil
	}
	return maskSyncSecrets(data)
}

var syncKeySeparators = strings.NewReplacer("_", "", "-", "", ".", "")

func maskSyncSecrets(value any) any {
	switch x := value.(type) {
	case string:
		return SyncDiagnostic(x)
	case []any:
		for i, child := range x {
			x[i] = maskSyncSecrets(child)
		}
	case map[string]any:
		for k, child := range x {
			key := strings.ToLower(strings.TrimSpace(k))
			compact := syncKeySeparators.Replace(key)
			sensitive := strings.Contains(compact, "token") || strings.Contains(compact, "credential") ||
				strings.Contains(compact, "accesskey") || strings.Contains(compact, "signature") ||
				compact == "sign" || compact == "dsn" || compact == "connectionstring"
			for _, marker := range safefields.DefaultSensitiveKeys {
				if key == marker || marker != "code" && strings.Contains(key, marker) {
					sensitive = true
					break
				}
			}
			if sensitive {
				x[k] = "****"
			} else {
				x[k] = maskSyncSecrets(child)
			}
		}
	}
	return value
}

// SyncDiagnostic removes credential-bearing legacy text without losing
// the review prefix used by inventory, order exceptions and task center.
func SyncDiagnostic(message string) string {
	if message == "" {
		return ""
	}
	lower := strings.ToLower(message)
	for _, marker := range []string{"bearer ", "authorization:", "authorization=", "accesskey", "access_key", "access-key", "signature=", "signature:", "sign=", "sign:", "rediss://", "mysql://", "connectionstring", "dsn=", "cookie\"", "token=", "token:", "token\"", "cookie:", "cookie=", "password", "api_key", "apikey", "api-key", "secret", "postgres://", "postgresql://", "redis://"} {
		if strings.Contains(lower, marker) {
			switch {
			case strings.HasPrefix(message, blockedByUnknown):
				return blockedByUnknown
			case SyncResultUnknown(message):
				return UnknownInventoryResult
			default:
				return "[redacted sensitive content]"
			}
		}
	}
	return message
}

func taskToDTO(t *InventorySyncTask, code, ptitle, storeName string) TaskDTO {
	return TaskDTO{
		ID:               t.ID,
		ProductID:        t.ProductID,
		ProductTitle:     ptitle,
		ProductSKUID:     t.ProductSKUID,
		SKUCode:          code,
		PublicationID:    t.PublicationID,
		PublicationSKUID: t.PublicationSKUID,
		ShopID:           t.ShopID,
		ShopName:         storeName,
		Platform:         t.Platform,
		TaskType:         t.TaskType,
		Status:           t.Status,
		Mode:             t.Mode,
		TargetStock:      t.TargetStock,
		StartedAt:        t.StartedAt,
		FinishedAt:       t.FinishedAt,
		ErrorMessage:     SyncDiagnostic(t.ErrorMessage),
		Input:            syncPayload(t.Input),
		Output:           syncPayload(t.Output),
		CreatedBy:        t.CreatedBy,
		BatchID:          t.BatchID,
		BatchNo:          t.BatchNo,
		CreatedAt:        t.CreatedAt,
		UpdatedAt:        t.UpdatedAt,
	}
}

// GetDTO returns one task envelope with tenant scope.
func (s *Service) GetDTO(ctx context.Context, tenantID int64, id uuid.UUID, skuUUID uuid.UUID, skuCode string) (TaskDTO, error) {
	out, err := s.readTask(ctx, tenantID, id, nil)
	if err == nil && strings.TrimSpace(skuCode) != "" && out.ProductSKUID != nil && *out.ProductSKUID == skuUUID {
		out.SKUCode = skuCode
	}
	return out, err
}

func scopeSyncTasks(tx *gorm.DB, tenant int64, allowed []uuid.UUID) *gorm.DB {
	tx = tx.Model(&InventorySyncTask{}).Where("tenant_id=?", tenant)
	if allowed != nil {
		tx = tx.Where("shop_id IN (SELECT id FROM shops WHERE tenant_id=? AND deleted_at IS NULL AND id IN ?)", tenant, repository.UUIDSet(tx, allowed))
	}
	return tx
}

func (s *Service) readTask(ctx context.Context, tenant int64, id uuid.UUID, allowed []uuid.UUID) (TaskDTO, error) {
	rows, err := s.taskPage(ctx, scopeSyncTasks(s.DB.WithContext(ctx), tenant, allowed).Where("id=?", id))
	if err != nil {
		return TaskDTO{}, err
	}
	if len(rows) == 0 {
		return TaskDTO{}, gorm.ErrRecordNotFound
	}
	return rows[0], nil
}

// ListPublicationSKUs lists listing SKU rows mapped to one product draft.
func (s *Service) ListPublicationSKUs(ctx context.Context, tenantID int64, productID uuid.UUID, productSKUFilter *uuid.UUID) ([]PublicationSKUListingRow, error) {
	return s.listPublicationSKUs(ctx, tenantID, productID, productSKUFilter, nil)
}

func (s *Service) listPublicationSKUs(ctx context.Context, tenantID int64, productID uuid.UUID, productSKUFilter *uuid.UUID, allowed []uuid.UUID) ([]PublicationSKUListingRow, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	type rowLite struct {
		ID                uuid.UUID  `gorm:"column:id"`
		PublicationID     uuid.UUID  `gorm:"column:publication_id"`
		ProductSKUIDCol   *uuid.UUID `gorm:"column:product_sku_id"`
		ExternalSKU       string     `gorm:"column:external_sku_id"`
		SKUCode           string     `gorm:"column:sku_code"`
		Stock             *int       `gorm:"column:stock"`
		BindStatus        string     `gorm:"column:bind_status"`
		BindConfidence    int        `gorm:"column:bind_confidence"`
		BindMessage       string     `gorm:"column:bind_message"`
		LastSyncedAt      *time.Time `gorm:"column:last_synced_at"`
		ShopUID           uuid.UUID  `gorm:"column:shop_uid"`
		ShopName          string     `gorm:"column:shop_name"`
		PlatformRaw       string     `gorm:"column:plat"`
		ExternalProductID string     `gorm:"column:ext_pid"`
	}
	tx := s.DB.WithContext(ctx).Table("product_publication_skus AS ps").
		Select(`ps.id, ps.publication_id, ps.product_sku_id, ps.external_sku_id, ps.sku_code, ps.stock,
			ps.bind_status, ps.bind_confidence, ps.bind_message, ps.last_synced_at,
			pp.shop_id AS shop_uid, sh.shop_name, pp.platform AS plat, pp.external_product_id AS ext_pid`).
		Joins(`JOIN product_publications pp ON pp.id = ps.publication_id AND pp.product_id = ? AND pp.tenant_id=? AND pp.deleted_at IS NULL`, productID, tenantID).
		Joins(`JOIN products p ON p.id = pp.product_id AND p.tenant_id = ? AND p.deleted_at IS NULL`, tenantID).
		Joins(`JOIN shops sh ON sh.id = pp.shop_id AND sh.deleted_at IS NULL AND sh.tenant_id = ?`, tenantID)
	if allowed != nil {
		tx = tx.Where("pp.shop_id IN ?", repository.UUIDSet(tx, allowed))
	}
	tx = tx.Where("(ps.product_sku_id IS NULL OR EXISTS (SELECT 1 FROM product_skus sk WHERE sk.id=ps.product_sku_id AND sk.product_id=pp.product_id))")
	if productSKUFilter != nil && *productSKUFilter != uuid.Nil {
		tx = tx.Where("ps.product_sku_id = ?", *productSKUFilter)
	}
	var rows []rowLite
	if err := tx.Order("pp.updated_at DESC, ps.created_at ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]PublicationSKUListingRow, 0, len(rows))
	for _, r := range rows {
		pl := strings.TrimSpace(strings.ToLower(r.PlatformRaw))
		prov := platformp.Get(pl)
		cap := ""
		if prov != nil {
			cap = platformp.ImplementationStatusForCapability(prov, platformp.CapInventorySync)
		}
		out = append(out, PublicationSKUListingRow{
			PublicationSKUID:  r.ID,
			PublicationID:     r.PublicationID,
			ProductSKUID:      r.ProductSKUIDCol,
			ShopID:            r.ShopUID,
			ShopName:          r.ShopName,
			Platform:          pl,
			ExternalProductID: r.ExternalProductID,
			ExternalSKUID:     r.ExternalSKU,
			SKUCode:           r.SKUCode,
			PlatformStock:     r.Stock,
			InventoryCap:      cap,
			BindStatus:        strings.TrimSpace(r.BindStatus),
			BindConfidence:    r.BindConfidence,
			BindMessage:       strings.TrimSpace(r.BindMessage),
			LastSyncedAt:      r.LastSyncedAt,
		})
	}
	return out, nil
}

// ListSKUChangeLogs pages ledger rows for one SKU snapshot line.
func (s *Service) ListSKUChangeLogs(ctx context.Context, tenantID int64, productID uuid.UUID, skuID uuid.UUID, page, ps int) (*PaginatedLogs, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	if page < 1 {
		page = 1
	}
	if ps < 1 || ps > 100 {
		ps = 20
	}
	tx := s.DB.WithContext(ctx).Model(&InventoryChangeLog{}).
		Where("tenant_id = ? AND product_id = ? AND product_sku_id = ?", tenantID, productID, skuID)
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, err
	}
	offset := (page - 1) * ps
	var rows []InventoryChangeLog
	if err := tx.Order("created_at DESC").Offset(offset).Limit(ps).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]ChangeLogDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, ChangeLogDTO{
			ID:             r.ID,
			CreatedAt:      r.CreatedAt,
			ChangeType:     r.ChangeType,
			BeforeStock:    r.BeforeStock,
			AfterStock:     r.AfterStock,
			Delta:          r.Delta,
			Reason:         r.Reason,
			Remark:         r.Remark,
			CreatedBy:      r.CreatedBy,
			RefOrderID:     r.RefOrderID,
			RefOrderItemID: r.RefOrderItemID,
		})
	}
	return &PaginatedLogs{Items: items, Total: total, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}, nil
}

// ListGlobalLogs audits inventory_change_logs across SKUs.
func (s *Service) ListGlobalLogs(ctx context.Context, q GlobalLogsQuery) (*PaginatedLogs, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	page := q.Page
	ps := q.PageSize
	if page < 1 {
		page = 1
	}
	if ps < 1 || ps > 100 {
		ps = 20
	}
	tx := s.DB.WithContext(ctx).Model(&InventoryChangeLog{})
	tx = tx.Where("tenant_id = ?", q.TenantID)
	if q.ProductID != nil && *q.ProductID != uuid.Nil {
		tx = tx.Where("product_id = ?", *q.ProductID)
	}
	if q.ProductSKUID != nil && *q.ProductSKUID != uuid.Nil {
		tx = tx.Where("product_sku_id = ?", *q.ProductSKUID)
	}
	if q.RefOrderID != nil && *q.RefOrderID != uuid.Nil {
		tx = tx.Where("ref_order_id = ?", *q.RefOrderID)
	}
	if strings.TrimSpace(q.ChangeType) != "" {
		tx = tx.Where("change_type = ?", strings.TrimSpace(q.ChangeType))
	}
	if q.Start != nil {
		tx = tx.Where("created_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("created_at <= ?", *q.End)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, err
	}
	offset := (page - 1) * ps
	var rows []InventoryChangeLog
	if err := tx.Order("created_at DESC").Offset(offset).Limit(ps).Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]ChangeLogDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, ChangeLogDTO{
			ID:             r.ID,
			CreatedAt:      r.CreatedAt,
			ChangeType:     r.ChangeType,
			BeforeStock:    r.BeforeStock,
			AfterStock:     r.AfterStock,
			Delta:          r.Delta,
			Reason:         r.Reason,
			Remark:         r.Remark,
			CreatedBy:      r.CreatedBy,
			RefOrderID:     r.RefOrderID,
			RefOrderItemID: r.RefOrderItemID,
		})
	}
	return &PaginatedLogs{Items: items, Total: total, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}, nil
}

// ListTasks paginates outbound rows with tenant scope.
func (s *Service) ListTasks(c *gin.Context, q ListQuery) (*ListTasksResult, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	tid, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return nil, err
	}
	p, err := adminperm.LoadPrincipal(c, s.DB)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Disabled || p.SystemContext || p.TenantID != tid {
		return nil, gorm.ErrRecordNotFound
	}
	return repository.ReadSnapshot(c.Request.Context(), s.DB, func(tx *gorm.DB) (*ListTasksResult, error) {
		svc := *s
		svc.DB = tx
		return svc.listTasks(c.Request.Context(), tid, p.AllowedStoreIDs(), q)
	})
}

func (s *Service) listTasks(ctx context.Context, tenant int64, allowed []uuid.UUID, q ListQuery) (*ListTasksResult, error) {
	page := q.Page
	ps := q.PageSize
	if page < 1 {
		page = 1
	}
	if ps < 1 || ps > 100 {
		ps = 20
	}
	tx := scopeSyncTasks(s.DB.WithContext(ctx), tenant, allowed)
	if q.ProductID != nil && *q.ProductID != uuid.Nil {
		tx = tx.Where("product_id = ?", *q.ProductID)
	}
	if q.ProductSKUID != nil && *q.ProductSKUID != uuid.Nil {
		tx = tx.Where("product_sku_id = ?", *q.ProductSKUID)
	}
	if q.ShopID != nil && *q.ShopID != uuid.Nil {
		tx = tx.Where("shop_id = ?", *q.ShopID)
	}
	if q.BatchID != nil && *q.BatchID != uuid.Nil {
		tx = tx.Where("batch_id = ?", *q.BatchID)
	}
	if strings.TrimSpace(q.Platform) != "" {
		tx = tx.Where("platform = ?", strings.TrimSpace(strings.ToLower(q.Platform)))
	}
	if strings.TrimSpace(q.Status) != "" {
		tx = tx.Where("status = ?", strings.TrimSpace(q.Status))
	}
	if q.Start != nil {
		tx = tx.Where("created_at >= ?", *q.Start)
	}
	if q.End != nil {
		tx = tx.Where("created_at <= ?", *q.End)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, err
	}
	items := []TaskDTO{}
	if total > 0 && int64(page-1) <= (total-1)/int64(ps) {
		var err error
		items, err = s.taskPage(ctx, tx.Order("created_at DESC,id DESC").Offset((page-1)*ps).Limit(ps))
		if err != nil {
			return nil, err
		}
	}
	return &ListTasksResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   ps,
		TotalPages: pagesOf(total, ps),
	}, nil
}

// Retry requests operate on the exact failed attempt selected by the user.
// Never move a concurrent winner's task to another batch, even if it failed again.
const retryColumns = "id, tenant_id, shop_id, platform, status, batch_id, updated_at, lock_version, error_message, publication_sku_id, publication_id, product_id, product_sku_id, created_by"

func claimSyncRetry(tx *gorm.DB, task InventorySyncTask, next *InventorySyncBatch) error {
	if SyncNeedsReview(task.ErrorMessage) {
		return fmt.Errorf("%s: verify platform stock", UnknownInventoryResult)
	}
	if task.Status != StatusFailed {
		return fmt.Errorf("only failed tasks can be retried")
	}
	q := tx.Model(&InventorySyncTask{}).
		Where("tenant_id=? AND id=? AND shop_id=? AND status=? AND updated_at=? AND lock_version=?", task.TenantID, task.ID, task.ShopID, StatusFailed, task.UpdatedAt, task.LockVersion)
	if task.BatchID == nil {
		q = q.Where("batch_id IS NULL")
	} else {
		q = q.Where("batch_id=?", *task.BatchID)
	}
	updates := map[string]any{
		"status": StatusPending, "error_message": "", "started_at": nil, "finished_at": nil,
		"lock_version": gorm.Expr("lock_version + 1"), "heartbeat_at": nil, "execution_id": nil, "locked_by": nil, "locked_until": nil, "updated_at": time.Now().UTC(),
	}
	if task.ErrorMessage != "" {
		// Keep original provider output verbatim. For failures without output
		// retain a bounded diagnostic, never a second copy of a provider body.
		evidence, err := json.Marshal(map[string]any{"previousFailure": classifyInventoryError(task.ErrorMessage), "previousVersion": task.LockVersion, "previousBatchId": task.BatchID})
		if err != nil {
			return err
		}
		updates["output"] = gorm.Expr("COALESCE(output, ?)", string(evidence))
	}
	if next != nil {
		updates["batch_id"], updates["batch_no"] = next.ID, next.BatchNo
	}
	result := q.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("inventory task state changed")
	}
	return nil
}

// RetryInventorySyncTask resets a failed task to pending and enqueues / runs inline.
func (s *Service) RetryInventorySyncTask(c *gin.Context, taskID uuid.UUID, admin *uuid.UUID) (*TaskDTO, error) {
	tid, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return nil, err
	}
	p, err := adminperm.LoadPrincipal(c, s.DB)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Disabled || p.SystemContext || p.TenantID != tid {
		return nil, gorm.ErrRecordNotFound
	}
	ctx := c.Request.Context()
	allowed := p.OperableStoreIDs()
	var found InventorySyncTask
	if err := scopeSyncTasks(s.DB.WithContext(ctx), tid, allowed).Select(retryColumns).First(&found, "id=?", taskID).Error; err != nil {
		return nil, err
	}
	if err := s.retryInventoryGroup(ctx, []InventorySyncTask{found}, nil, false, admin); err != nil {
		return nil, err
	}
	out, err := s.readTask(ctx, tid, taskID, allowed)
	if err != nil {
		return nil, &committedSyncError{message: fmt.Sprintf("inventory task %s committed, refresh task list", taskID), cause: err}
	}
	return &out, nil
}

// RetryFailed requeues failed rows preserving Input snapshot.
func (s *Service) RetryFailed(c *gin.Context, taskID uuid.UUID, admin *uuid.UUID) (*TaskDTO, error) {
	return s.RetryInventorySyncTask(c, taskID, admin)
}
