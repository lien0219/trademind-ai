package taskcenter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproductimage"
	"github.com/trademind-ai/trademind/backend/internal/modules/aiproducttext"
	"github.com/trademind-ai/trademind/backend/internal/modules/collect"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/modules/customersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep the second detail read aligned with mergeRecoveryExtra. No raw
// vendor body is needed for these fields on PostgreSQL.
func syncRecoveryProjection(db *gorm.DB) string {
	if db.Dialector.Name() != "postgres" {
		return "output"
	}
	return `jsonb_build_object('recoveryStatus',output->'recoveryStatus','userMessage',output->'userMessage',
		'retryAttempts',output->'retryAttempts','lastErrorCode',output->'lastErrorCode','technicalCode',output->'technicalCode') AS output`
}

func adminFromGin(c *gin.Context) *uuid.UUID {
	if v, ok := c.Get(ctxkey.AdminID); ok {
		if s, ok := v.(string); ok {
			if u, err := uuid.Parse(strings.TrimSpace(s)); err == nil {
				return &u
			}
		}
	}
	return nil
}

func (s *Service) unifiedOne(ctx context.Context, tenantID int64, taskType string, id uuid.UUID, now time.Time) (UnifiedTaskDTO, error) {
	var zero UnifiedTaskDTO
	ms, err := s.fetchMarks(ctx, tenantID, taskType, []string{id.String()})
	if err != nil {
		return zero, err
	}
	switch taskType {
	case TaskTypeCollect:
		var row collect.CollectTask
		if err := s.DB.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		pids := productIDsFromCollect(&row)
		titles, err := s.batchProductTitles(ctx, tenantID, pids)
		if err != nil {
			return zero, err
		}
		return mapCollectTask(&row, titles, ms, now), nil
	case TaskTypeImage:
		var row imagetask.ImageTask
		if err := s.DB.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		var pids []uuid.UUID
		if row.ProductID != nil {
			pids = append(pids, *row.ProductID)
		}
		titles, err := s.batchProductTitles(ctx, tenantID, pids)
		if err != nil {
			return zero, err
		}
		return mapImageTask(&row, titles, ms, now), nil
	case TaskTypeOrderSync:
		var row ordersync.OrderSyncTask
		if err := syncListColumns(s.DB.WithContext(ctx), taskType).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		names, err := s.batchShopNames(ctx, tenantID, []uuid.UUID{row.ShopID})
		if err != nil {
			return zero, err
		}
		return mapOrderSyncTask(&row, names, ms, now), nil
	case TaskTypeCustomerMessageSync:
		var row customersync.CustomerMessageSyncTask
		if err := s.DB.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		names, err := s.batchShopNames(ctx, tenantID, []uuid.UUID{row.ShopID})
		if err != nil {
			return zero, err
		}
		return mapCustomerMessageSyncTask(&row, names, ms, now), nil
	case TaskTypeProductPublish:
		var row productpublish.ProductPublishTask
		if err := s.DB.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		names, err := s.batchShopNames(ctx, tenantID, []uuid.UUID{row.ShopID})
		if err != nil {
			return zero, err
		}
		titles, err := s.batchProductTitles(ctx, tenantID, []uuid.UUID{row.ProductID})
		if err != nil {
			return zero, err
		}
		return mapProductPublishTask(&row, names, titles, ms, now), nil
	case TaskTypeInventorySync:
		var row inventory.InventorySyncTask
		if err := syncListColumns(s.DB.WithContext(ctx), taskType).Where("id = ? AND tenant_id = ?", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		names, err := s.batchShopNames(ctx, tenantID, []uuid.UUID{row.ShopID})
		if err != nil {
			return zero, err
		}
		titles, err := s.batchProductTitles(ctx, tenantID, []uuid.UUID{row.ProductID})
		if err != nil {
			return zero, err
		}
		return mapInventorySyncTask(&row, names, titles, ms, now), nil
	case TaskTypeAIText:
		var row aiproducttext.AIProductTextItem
		if err := s.DB.WithContext(ctx).Where("id = ? AND product_id IN (SELECT id FROM products WHERE tenant_id = ? AND deleted_at IS NULL)", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		titles, err := s.batchProductTitles(ctx, tenantID, []uuid.UUID{row.ProductID})
		if err != nil {
			return zero, err
		}
		dto := mapAIProductTextItem(&row, titles, ms, now)
		dto.TenantID = tenantID
		return dto, nil
	case TaskTypeAIImage:
		var row aiproductimage.AIProductImageItem
		if err := s.DB.WithContext(ctx).Where("id = ? AND product_id IN (SELECT id FROM products WHERE tenant_id = ? AND deleted_at IS NULL)", id, tenantID).First(&row).Error; err != nil {
			return zero, err
		}
		prodIDs := []uuid.UUID{row.ProductID}
		titles, err := s.batchProductTitles(ctx, tenantID, prodIDs)
		if err != nil {
			return zero, err
		}
		dto := mapAIProductImageItem(&row, titles, ms, now)
		dto.TenantID = tenantID
		return dto, nil
	case TaskTypeCustomerFailure:
		var row customerchat.CustomerFailureEvent
		if err := customerFailureScope(s.DB.WithContext(ctx), ListFailureParams{TenantID: tenantID}).Where("id=?", id).First(&row).Error; err != nil {
			return zero, err
		}
		dto := mapCustomerFailureEvent(&row, ms, now)
		dto.TenantID = tenantID
		return dto, nil
	default:
		return zero, fmt.Errorf("unknown task type")
	}
}

func productIDsFromCollect(row *collect.CollectTask) []uuid.UUID {
	if row != nil && row.ResultProductID != nil {
		return []uuid.UUID{*row.ResultProductID}
	}
	return nil
}

// GetFailureDetail returns one row with optional type-specific summaries (no secrets / no big JSON).
func (s *Service) GetFailureDetail(c *gin.Context, taskTypeRaw string, id uuid.UUID) (*FailureDetailDTO, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("taskcenter: no db")
	}
	taskType, err := parseTaskType(taskTypeRaw)
	if err != nil {
		return nil, err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	base, err := s.unifiedOne(c.Request.Context(), tenantID, taskType, id, now)
	if err != nil {
		return nil, err
	}
	if err := s.ensureTaskStoreScope(c, base, false); err != nil {
		return nil, err
	}
	if err := s.ClassifyOne(c.Request.Context(), &base); err != nil {
		return nil, err
	}
	out := &FailureDetailDTO{UnifiedTaskDTO: base, Extra: map[string]any{}}
	ctx := c.Request.Context()

	switch taskType {
	case TaskTypeCollect:
		var row collect.CollectTask
		if err := s.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err == nil {
			out.Extra["sourceUrl"] = truncateRunes(row.SourceURL, 512)
			urlType, accessStatus, suggested := collectFailureContextExtras(row.SourceURL, row.ErrorMessage, base.FailureCategory, base.SuggestedAction)
			if urlType != "" {
				out.Extra["urlTypeLabel"] = urlType
			}
			if accessStatus != "" {
				out.Extra["accessStatusLabel"] = accessStatus
			}
			if suggested != "" {
				out.Extra["suggestedActionDetail"] = suggested
			}
		}
		var events []collect.CollectTaskEvent
		_ = s.DB.WithContext(ctx).
			Model(&collect.CollectTaskEvent{}).
			Where("task_id = ?", id).
			Order("created_at DESC").
			Limit(detailEventsCollectLimit).
			Find(&events).Error
		evs := make([]map[string]string, 0, len(events))
		for i := range events {
			evs = append(evs, map[string]string{
				"eventType":    truncateRunes(events[i].EventType, 96),
				"message":      truncateRunes(events[i].Message, 240),
				"errorMessage": truncateRunes(events[i].ErrorMessage, 240),
				"createdAt":    events[i].CreatedAt.UTC().Format(time.RFC3339),
			})
		}
		out.Extra["collectEvents"] = evs
	case TaskTypeImage:
		var row imagetask.ImageTask
		if err := s.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err == nil {
			out.Extra["imageTaskType"] = row.TaskType
			out.Extra["provider"] = row.Provider
			out.Extra["retryCount"] = row.RetryCount
			if row.NextRetryAt != nil {
				out.Extra["nextRetryAt"] = row.NextRetryAt.UTC().Format(time.RFC3339)
			}
		}
	case TaskTypeOrderSync:
		var row ordersync.OrderSyncTask
		if err := s.DB.WithContext(ctx).Select("mode,success_count,failed_count,"+syncRecoveryProjection(s.DB)).
			Where("id=? AND tenant_id=? AND shop_id=? AND lock_version=? AND status=?", id, tenantID, base.ShopID, base.LeaseVersion, base.Status).First(&row).Error; err != nil {
			return nil, err
		}
		out.Extra["mode"] = row.Mode
		out.Extra["successCount"] = row.SuccessCount
		out.Extra["failedCount"] = row.FailedCount
		mergeRecoveryExtra(out.Extra, row.Output)
	case TaskTypeCustomerMessageSync:
		var row customersync.CustomerMessageSyncTask
		if err := s.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err == nil {
			out.Extra["mode"] = row.Mode
			out.Extra["totalCount"] = row.TotalCount
			out.Extra["failedCount"] = row.FailedCount
		}
	case TaskTypeProductPublish:
		var row productpublish.ProductPublishTask
		if err := s.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err == nil {
			out.Extra["productId"] = row.ProductID.String()
			out.Extra["platform"] = row.Platform
			mergeRecoveryExtra(out.Extra, row.Output)
			var pub productpublish.ProductPublication
			if err := s.DB.WithContext(ctx).Where("publish_task_id = ? AND tenant_id=?", id, tenantID).Take(&pub).Error; err == nil {
				out.Extra["externalProductId"] = truncateRunes(pub.ExternalProductID, 256)
			}
		}
	case TaskTypeInventorySync:
		var row inventory.InventorySyncTask
		columns := "target_stock,product_id,batch_id,product_sku_id"
		includeRecovery := !base.ManualReviewRequired && base.Status != inventory.StatusPending && base.Status != inventory.StatusRunning
		if includeRecovery {
			columns += "," + syncRecoveryProjection(s.DB)
		}
		if err := s.DB.WithContext(ctx).Select(columns).Where("id=? AND tenant_id=? AND shop_id=? AND lock_version=? AND status=?", id, tenantID, base.ShopID, base.LeaseVersion, base.Status).First(&row).Error; err != nil {
			return nil, err
		}
		out.Extra["targetStock"] = row.TargetStock
		out.Extra["productId"] = row.ProductID.String()
		if row.BatchID != nil {
			out.Extra["batchId"] = row.BatchID.String()
		}
		if includeRecovery {
			mergeRecoveryExtra(out.Extra, row.Output)
		}
		if row.ProductSKUID != nil {
			out.Extra["productSkuId"] = row.ProductSKUID.String()
		}
	case TaskTypeAIText:
		var row aiproducttext.AIProductTextItem
		if err := s.DB.WithContext(ctx).First(&row, "id = ?", id).Error; err == nil {
			out.Extra["batchId"] = row.BatchID.String()
			out.Extra["productId"] = row.ProductID.String()
			out.Extra["operationType"] = row.OperationType
			out.Extra["operationLabel"] = aiproducttext.OperationTypeLabel(row.OperationType)
			if hasQualityWarnings(row.QualityWarnings) {
				var warnings []map[string]string
				_ = json.Unmarshal(row.QualityWarnings, &warnings)
				out.Extra["qualityWarningCount"] = len(warnings)
			}
			out.Extra["reviewUrl"] = aiTextDetailURL(row.BatchID.String(), row.ID.String())
		}
	}
	return out, nil
}

func (s *Service) deleteFailureMarks(ctx context.Context, tenantID int64, taskType, sourceID string, before time.Time) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("taskcenter: no db")
	}
	return s.DB.WithContext(ctx).
		Where("tenant_id = ? AND task_type = ? AND source_id = ? AND updated_at <= ?", tenantID, taskType, sourceID, before).
		Delete(&TaskFailureMark{}).Error
}

func (s *Service) upsertFailureMark(ctx context.Context, tenantID int64, taskType, sourceID, sourceTable, markType, remark string, admin *uuid.UUID) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("taskcenter: no db")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return upsertFailureMarkTx(tx, tenantID, taskType, sourceID, sourceTable, markType, remark, admin)
	})
}

func upsertFailureMarkTx(tx *gorm.DB, tenantID int64, taskType, sourceID, sourceTable, markType, remark string, admin *uuid.UUID) error {
	if tx == nil {
		return fmt.Errorf("taskcenter: no db transaction")
	}
	remark = truncateRunes(strings.TrimSpace(remark), 2000)
	now := time.Now().UTC()
	m := TaskFailureMark{TenantID: tenantID, TaskType: taskType, SourceID: sourceID, SourceTable: sourceTable, MarkType: markType, Remark: remark, CreatedBy: admin}
	m.CreatedAt, m.UpdatedAt = now, now
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "task_type"}, {Name: "source_id"}, {Name: "mark_type"}},
		DoUpdates: clause.AssignmentColumns([]string{"remark", "updated_at", "created_by"}),
	}).Create(&m).Error
}

// RetryFailure dispatches retry to owning module then clears marks and writes audit.
func (s *Service) RetryFailure(c *gin.Context, taskTypeRaw string, id uuid.UUID) (err error) {
	if s == nil {
		return fmt.Errorf("taskcenter: unavailable")
	}
	taskType, err := parseTaskType(taskTypeRaw)
	if err != nil {
		return err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return err
	}
	admin := adminFromGin(c)
	requestedAt := time.Now().UTC()
	base, err := s.unifiedOne(c.Request.Context(), tenantID, taskType, id, requestedAt)
	if err != nil {
		return err
	}
	if err := s.ensureTaskStoreScope(c, base, true); err != nil {
		return err
	}
	if !base.Retryable {
		return fmt.Errorf("%w: task not retryable in current status", errTaskConflict)
	}
	auditOpts := operationlog.WriteOpts{
		TenantID: tenantID, Action: "task_center.retry.requested", Resource: "task_center",
		ResourceID: taskType + "/" + id.String(), Status: "requested",
		Message: truncateRunes(fmt.Sprintf("taskType=%s id=%s", taskType, id.String()), 480),
	}
	if err := s.writeRequiredAudit(c, auditOpts); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		failedAudit := auditOpts
		failedAudit.Action = "task_center.retry.completed"
		failedAudit.Status = "failed"
		// Keep the task reference and outcome. Provider errors can contain request data.
		if auditErr := s.writeRequiredAudit(c, failedAudit); auditErr != nil {
			err = errors.Join(err, auditErr)
		}
	}()
	var execErr error
	switch taskType {
	case TaskTypeCollect:
		if s.Collect == nil {
			return fmt.Errorf("collect service unavailable")
		}
		if !s.Collect.QueueEnabled {
			return fmt.Errorf("%w: collect queue disabled; use original retry on collect page", errTaskConflict)
		}
		_, execErr = s.Collect.RetryAsync(c, id, admin)
	case TaskTypeImage:
		if s.Image == nil {
			return fmt.Errorf("image service unavailable")
		}
		execErr = s.Image.RetryEnqueue(c, id)
	case TaskTypeOrderSync:
		if s.OrderSync == nil {
			return fmt.Errorf("order sync unavailable")
		}
		_, execErr = s.OrderSync.RetryFailed(c, id, admin)
	case TaskTypeCustomerMessageSync:
		if s.CustomerSync == nil {
			return fmt.Errorf("customer message sync unavailable")
		}
		_, execErr = s.CustomerSync.RetryFailed(c, id, admin)
	case TaskTypeProductPublish:
		if s.ProductPublish == nil {
			return fmt.Errorf("product publish unavailable")
		}
		_, execErr = s.ProductPublish.RetryFailed(c, id, admin)
	case TaskTypeInventorySync:
		if s.Inventory == nil {
			return fmt.Errorf("inventory sync unavailable")
		}
		_, execErr = s.Inventory.RetryFailed(c, id, admin)
		if execErr != nil && !errors.Is(execErr, gorm.ErrRecordNotFound) {
			return errors.New(inventory.SyncDispatchMessage(execErr))
		}
	case TaskTypeAIText:
		if s.AIProductText == nil {
			return fmt.Errorf("ai product text unavailable")
		}
		if !base.Retryable {
			return fmt.Errorf("该子项当前不可重试，请在复核页处理冲突或质量提醒")
		}
		_, execErr = s.AIProductText.RegenerateItem(c, id, admin)
	default:
		return fmt.Errorf("unsupported task type for retry")
	}
	if execErr != nil {
		return execErr
	}
	if err := s.deleteFailureMarks(c.Request.Context(), tenantID, taskType, id.String(), requestedAt); err != nil {
		return err
	}
	completedAudit := auditOpts
	completedAudit.Action = "task_center.retry.completed"
	completedAudit.Status = "success"
	return s.writeRequiredAudit(c, completedAudit)
}

// BatchRetryFailure retries multiple tasks; isolated errors per row.
func (s *Service) BatchRetryFailure(c *gin.Context, req BatchRetryRequest) BatchRetryResponse {
	out := BatchRetryResponse{Results: make([]BatchRetryOneResult, 0, len(req.Items))}
	if len(req.Items) > maxBatchItems {
		for _, it := range req.Items {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: fmt.Sprintf("batch exceeds %d", maxBatchItems)})
			out.FailedCount++
		}
		return out
	}
	seen := make(map[string]bool, len(req.Items))
	for _, it := range req.Items {
		id, err := uuid.Parse(strings.TrimSpace(it.ID))
		if err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: "invalid id"})
			out.FailedCount++
			continue
		}
		tt, perr := parseTaskType(it.TaskType)
		if perr != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: "invalid taskType"})
			out.FailedCount++
			continue
		}
		key := tt + "/" + id.String()
		if seen[key] {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: false, Error: "duplicate task in retry request"})
			out.FailedCount++
			continue
		}
		seen[key] = true
		if err := s.RetryFailure(c, tt, id); err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: false, Error: err.Error()})
			out.FailedCount++
			continue
		}
		out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: true})
		out.SuccessCount++
	}
	return out
}

func sourceTableForType(taskType string) string {
	switch taskType {
	case TaskTypeCollect:
		return SourceTableCollectTasks
	case TaskTypeImage:
		return SourceTableImageTasks
	case TaskTypeOrderSync:
		return SourceTableOrderSyncTasks
	case TaskTypeCustomerMessageSync:
		return SourceTableCustomerMessageSyncTasks
	case TaskTypeProductPublish:
		return SourceTableProductPublishTasks
	case TaskTypeInventorySync:
		return SourceTableInventorySyncTasks
	case TaskTypeAIText:
		return SourceTableAIProductTextItems
	case TaskTypeAIImage:
		return SourceTableAIProductImageItems
	case TaskTypeCustomerFailure:
		return SourceTableCustomerFailureEvents
	default:
		return "unknown"
	}
}

// IgnoreFailure records an ignored mark (does not change source task).
func (s *Service) IgnoreFailure(c *gin.Context, taskType string, id uuid.UUID, remark string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("taskcenter: no db")
	}
	tt, err := parseTaskType(taskType)
	if err != nil {
		return err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return err
	}
	base, err := s.unifiedOne(c.Request.Context(), tenantID, tt, id, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := s.ensureTaskStoreScope(c, base, true); err != nil {
		return err
	}
	src := sourceTableForType(tt)
	return s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := upsertFailureMarkTx(tx, tenantID, tt, id.String(), src, MarkIgnored, remark, adminFromGin(c)); err != nil {
			return err
		}
		return s.writeRequiredAuditTx(c, tx, operationlog.WriteOpts{
			TenantID: tenantID, Action: "task_center.ignore", Resource: "task_center",
			ResourceID: tt + "/" + id.String(), Status: "success",
			Message: truncateRunes("markType="+MarkIgnored, 480),
		})
	})
}

// HandleFailure records handled mark (does not change source task).
func (s *Service) HandleFailure(c *gin.Context, taskType string, id uuid.UUID, remark string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("taskcenter: no db")
	}
	tt, err := parseTaskType(taskType)
	if err != nil {
		return err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return err
	}
	base, err := s.unifiedOne(c.Request.Context(), tenantID, tt, id, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := s.ensureTaskStoreScope(c, base, true); err != nil {
		return err
	}
	src := sourceTableForType(tt)
	return s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := upsertFailureMarkTx(tx, tenantID, tt, id.String(), src, MarkHandled, remark, adminFromGin(c)); err != nil {
			return err
		}
		return s.writeRequiredAuditTx(c, tx, operationlog.WriteOpts{
			TenantID: tenantID, Action: "task_center.handle", Resource: "task_center",
			ResourceID: tt + "/" + id.String(), Status: "success",
			Message: truncateRunes("markType="+MarkHandled, 480),
		})
	})
}

// UnmarkFailure removes ignored/handled marks for a row.
func (s *Service) UnmarkFailure(c *gin.Context, taskType string, id uuid.UUID) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("taskcenter: no db")
	}
	tt, err := parseTaskType(taskType)
	if err != nil {
		return err
	}
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		return err
	}
	base, err := s.unifiedOne(c.Request.Context(), tenantID, tt, id, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := s.ensureTaskStoreScope(c, base, true); err != nil {
		return err
	}
	return s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND task_type = ? AND source_id = ?", tenantID, tt, id.String()).Delete(&TaskFailureMark{}).Error; err != nil {
			return err
		}
		return s.writeRequiredAuditTx(c, tx, operationlog.WriteOpts{
			TenantID: tenantID, Action: "task_center.unmark", Resource: "task_center",
			ResourceID: tt + "/" + id.String(), Status: "success", Message: "cleared failure marks",
		})
	})
}

// BatchIgnoreFailures applies ignore marks in bulk (single aggregated audit row).
func (s *Service) BatchIgnoreFailures(c *gin.Context, req BatchMarkRequest) BatchRetryResponse {
	return s.batchApplyMark(c, req, MarkIgnored, "task_center.batch_ignore")
}

// BatchHandleFailures applies handled marks in bulk (single aggregated audit row).
func (s *Service) BatchHandleFailures(c *gin.Context, req BatchMarkRequest) BatchRetryResponse {
	return s.batchApplyMark(c, req, MarkHandled, "task_center.batch_handle")
}

func (s *Service) batchApplyMark(c *gin.Context, req BatchMarkRequest, markType, auditAction string) BatchRetryResponse {
	out := BatchRetryResponse{Results: make([]BatchRetryOneResult, 0, len(req.Items))}
	if len(req.Items) > maxBatchItems {
		for _, it := range req.Items {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: fmt.Sprintf("batch exceeds %d", maxBatchItems)})
			out.FailedCount++
		}
		return out
	}
	admin := adminFromGin(c)
	ctx := c.Request.Context()
	tenantID, err := adminperm.TenantIDFromGin(c)
	if err != nil {
		for _, it := range req.Items {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: "tenant context missing"})
			out.FailedCount++
		}
		return out
	}
	now := time.Now().UTC()
	for _, it := range req.Items {
		id, err := uuid.Parse(strings.TrimSpace(it.ID))
		if err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: "invalid id"})
			out.FailedCount++
			continue
		}
		tt, perr := parseTaskType(it.TaskType)
		if perr != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: it.TaskType, ID: it.ID, OK: false, Error: "invalid taskType"})
			out.FailedCount++
			continue
		}
		base, err := s.unifiedOne(ctx, tenantID, tt, id, now)
		if err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: false, Error: "not found"})
			out.FailedCount++
			continue
		}
		if err := s.ensureTaskStoreScope(c, base, true); err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: false, Error: "not found"})
			out.FailedCount++
			continue
		}
		src := sourceTableForType(tt)
		err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := upsertFailureMarkTx(tx, tenantID, tt, id.String(), src, markType, req.Remark, admin); err != nil {
				return err
			}
			return s.writeRequiredAuditTx(c, tx, operationlog.WriteOpts{
				TenantID: tenantID, Action: auditAction, Resource: "task_center",
				ResourceID: tt + "/" + id.String(), Status: "success",
				Message: truncateRunes("markType="+markType, 480),
			})
		})
		if err != nil {
			out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: false, Error: err.Error()})
			out.FailedCount++
			continue
		}
		out.Results = append(out.Results, BatchRetryOneResult{TaskType: tt, ID: id.String(), OK: true})
		out.SuccessCount++
	}
	return out
}
