package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	douyinmetrics "github.com/trademind-ai/trademind/backend/internal/metrics/douyin"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
	platformdouyin "github.com/trademind-ai/trademind/backend/internal/providers/platform/douyinshop"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func syncChange(tx *gorm.DB, t *InventorySyncTask, version int, typ string, before, after int) error {
	return tx.Create(&InventoryChangeLog{TenantID: t.TenantID, ProductID: t.ProductID, ProductSKUID: *t.ProductSKUID,
		ChangeType: typ, BeforeStock: before, AfterStock: after, Delta: after - before, Reason: "inventory_" + typ,
		Remark: fmt.Sprintf("task=%s platform=%s", t.ID, t.Platform), CreatedBy: t.CreatedBy,
		BusinessEventKey: fmt.Sprintf("inventory_sync:%s:%d", t.ID, version)}).Error
}

// ProcessQueuedTask executes one outbound sync with DB leases + changelog side effects.
func (s *Service) ProcessQueuedTask(ctx context.Context, taskID uuid.UUID, workerID string) error {
	return s.processInventoryAttempt(ctx, taskID, workerID, nil)
}

func (s *Service) processInventoryAttempt(ctx context.Context, taskID uuid.UUID, workerID string, version *int) (result error) {
	start := time.Now()
	if s == nil || s.DB == nil {
		return fmt.Errorf("inventory: no db")
	}
	lease := s.inventoryLeaseTTL()
	taskRow, claim, ok, err := s.tryClaimInventorySyncTask(ctx, taskID, workerID, lease, version)
	if errors.Is(err, errListingChanged) || errors.Is(err, errListingBusy) || errors.Is(err, errListingSuperseded) || errors.Is(err, errListingUncertain) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		reason := err.Error()
		if errors.Is(err, errListingUncertain) {
			reason = blockedByUnknown
		}
		if _, saveErr := s.failUnclaimed(cleanup, *taskRow, reason, nil); saveErr != nil {
			slog.WarnContext(ctx, "inventory_sync_rejection_unconfirmed", "tenantId", taskRow.TenantID, "taskId", taskID, "batchId", taskRow.BatchID, "version", taskRow.LockVersion, "needsReview", SyncNeedsReview(reason))
			if errors.Is(err, errListingUncertain) {
				return errors.Join(err, saveErr)
			}
			return saveErr
		}
		return err
	}
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	defer func() {
		if recover() != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			result = s.finishUnknown(cleanup, taskRow, workerID, claim, "worker interrupted")
		}
	}()
	attempt := fmt.Sprintf("batch=%v version=%d executionId=%s", taskRow.BatchID, claim.LeaseVersion, claim.ExecutionID)
	if err := s.guardDouyinInventoryWorker(ctx, taskID, taskRow, workerID, claim); err != nil {
		return err
	}
	s.InventoryRateObserveStarted(ctx, taskRow.Platform)
	stop := s.startInventoryLeaseRenewal(ctx, taskID, workerID, claim, lease)
	defer stop()

	if s.OpLog != nil {
		s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
			AdminUserID: taskRow.CreatedBy,
			Action:      "inventory.sync.running",
			Resource:    "inventory_sync_task",
			ResourceID:  taskID.String(),
			Status:      "success",
			Message:     attempt + " " + fmt.Sprintf("taskId=%s shopId=%s platform=%s", taskID.String(), taskRow.ShopID.String(), taskRow.Platform),
		})
		if strings.TrimSpace(strings.ToLower(taskRow.Platform)) == "douyin_shop" {
			s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
				AdminUserID: taskRow.CreatedBy,
				Action:      "douyin.inventory.sync.start",
				Resource:    "inventory_sync_task",
				ResourceID:  taskID.String(),
				Status:      "success",
				Message:     fmt.Sprintf("taskId=%s shopId=%s target=%d", taskID.String(), taskRow.ShopID.String(), taskRow.TargetStock),
			})
		}
	}

	var prepared *inventoryWriteTarget
	fail := func(msg string) error {
		fin := time.Now().UTC()
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.finishInventorySyncTask(finishCtx, taskRow, workerID, claim, map[string]any{
			"status": StatusFailed, "error_message": clampStr(msg, 4000), "finished_at": fin,
		}, func(tx *gorm.DB) error {
			if taskRow.ProductSKUID == nil || taskRow.PublicationSKUID == nil {
				return nil
			}
			if prepared != nil {
				if err := prepared.validate(tx, true); err != nil {
					// A refusal is still final, but the new binding does not
					// own the previous account's failure ledger entry.
					if errors.Is(err, errListingChanged) {
						return nil
					}
					return err
				}
			}
			var row productpublish.ProductPublicationSKU
			res := tx.Select("product_publication_skus.stock").
				Joins("JOIN product_publications pp ON pp.id=product_publication_skus.publication_id AND pp.deleted_at IS NULL").
				Where("product_publication_skus.id=? AND pp.id=? AND product_publication_skus.product_sku_id=?", *taskRow.PublicationSKUID, taskRow.PublicationID, taskRow.ProductSKUID).
				Where("pp.tenant_id=? AND pp.shop_id=? AND pp.product_id=? AND pp.platform=?", taskRow.TenantID, taskRow.ShopID, taskRow.ProductID, taskRow.Platform).
				Limit(1).Find(&row)
			if res.Error != nil || row.Stock == nil {
				return res.Error
			}
			return syncChange(tx, taskRow, claim.LeaseVersion, ChangeSyncFailed, *row.Stock, *row.Stock)
		}); err != nil {
			return err
		}
		if s.OpLog != nil {
			s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
				AdminUserID: taskRow.CreatedBy,
				Action:      "inventory.sync.failed",
				Resource:    "inventory_sync_task",
				ResourceID:  taskID.String(),
				Status:      "failed",
				Message:     attempt + " " + fmt.Sprintf("taskId=%s shopId=%s platform=%s err=%s", taskID.String(), taskRow.ShopID.String(), taskRow.Platform, classifyInventoryError(msg)),
			})
			if strings.TrimSpace(strings.ToLower(taskRow.Platform)) == "douyin_shop" {
				s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
					AdminUserID: taskRow.CreatedBy,
					Action:      "douyin.inventory.sync.failed",
					Resource:    "inventory_sync_task",
					ResourceID:  taskID.String(),
					Status:      "failed",
					Message:     fmt.Sprintf("taskId=%s shopId=%s err=%s", taskID.String(), taskRow.ShopID.String(), classifyInventoryError(msg)),
				})
				if taskRow.ProductSKUID != nil {
					s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
						AdminUserID: taskRow.CreatedBy,
						Action:      "douyin.inventory.sku.failed",
						Resource:    "product_sku",
						ResourceID:  taskRow.ProductSKUID.String(),
						Status:      "failed",
						Message:     fmt.Sprintf("taskId=%s err=%s", taskID.String(), classifyInventoryError(msg)),
					})
				}
			}
		}
		if strings.TrimSpace(strings.ToLower(taskRow.Platform)) == "douyin_shop" {
			douyinmetrics.RecordInventorySync("failed")
		}
		s.ObserveInventory(taskRow.Platform, "push", "push_failure", "failure", classifyInventoryError(msg), 1, time.Since(start))

		return fmt.Errorf("%s", msg)
	}

	if taskRow.ProductSKUID == nil || *taskRow.ProductSKUID == uuid.Nil {
		return fail("task missing product SKU binding")
	}
	skuUUID := *taskRow.ProductSKUID
	var sku struct {
		product.ProductSKU `gorm:"embedded"`
		ParentUpdatedAt    time.Time
	}
	if err := s.DB.WithContext(ctx).Model(&product.ProductSKU{}).Select("product_skus.id, product_skus.sku_code, product_skus.updated_at, product_skus.stock, products.updated_at AS parent_updated_at").Joins("JOIN products ON products.id = product_skus.product_id AND products.deleted_at IS NULL AND products.status<>?", product.StatusArchived).
		First(&sku, "product_skus.id = ? AND product_skus.product_id = ? AND products.tenant_id = ?", skuUUID, taskRow.ProductID, taskRow.TenantID).Error; err != nil {
		return fail("product sku not found")
	}

	if taskRow.PublicationSKUID == nil || *taskRow.PublicationSKUID == uuid.Nil {
		return fail("missing publication sku id")
	}
	var psku productpublish.ProductPublicationSKU
	if err := s.DB.WithContext(ctx).Select("product_publication_skus.id, product_publication_skus.publication_id, product_publication_skus.product_sku_id, product_publication_skus.external_sku_id, product_publication_skus.bind_status, product_publication_skus.updated_at, product_publication_skus.stock").
		Joins("JOIN product_publications pp ON pp.id = product_publication_skus.publication_id AND pp.deleted_at IS NULL").
		Joins("JOIN products p ON p.id = pp.product_id AND p.deleted_at IS NULL").
		First(&psku, "product_publication_skus.id = ? AND pp.product_id = ? AND p.tenant_id = ?", *taskRow.PublicationSKUID, taskRow.ProductID, taskRow.TenantID).Error; err != nil {
		return fail("listing sku row not found")
	}
	var pub productpublish.ProductPublication
	if err := s.DB.WithContext(ctx).Select("id, tenant_id, shop_id, platform, external_product_id, updated_at, status").Where("id = ? AND product_id = ? AND deleted_at IS NULL", psku.PublicationID, taskRow.ProductID).First(&pub).Error; err != nil {
		return fail("publication snapshot not found")
	}
	if psku.ProductSKUID == nil || *psku.ProductSKUID != skuUUID || taskRow.PublicationID != nil && pub.ID != *taskRow.PublicationID ||
		strings.EqualFold(pub.Status, "archived") || pub.TenantID != taskRow.TenantID || pub.ShopID != taskRow.ShopID || !strings.EqualFold(pub.Platform, taskRow.Platform) {
		return fail("inventory publication binding changed")
	}
	if err := productpublish.ValidateDouyinSKUBindingForInventorySync(pub.Platform, psku.ExternalSKUID, psku.BindStatus); err != nil {
		return fail("inventory sku binding unavailable")
	}
	pl := strings.TrimSpace(strings.ToLower(taskRow.Platform))
	extPID := strings.TrimSpace(pub.ExternalProductID)
	extSK := strings.TrimSpace(psku.ExternalSKUID)
	if extSK == "" {
		return fail("external sku id missing")
	}
	if extPID == "" && pl != "amazon" {
		return fail("external product id missing")
	}

	shopRow, auth, revision, err := s.Shops.ProviderAuthSnapshot(ctx, taskRow.TenantID, taskRow.ShopID)
	if err != nil {
		return fail("inventory shop authorization unavailable")
	}
	if shopRow == nil || shopRow.TenantID != taskRow.TenantID || !strings.EqualFold(shopRow.Platform, pl) {
		return fail("inventory shop binding changed")
	}
	prov := platformp.Get(strings.TrimSpace(taskRow.Platform))
	if err := ValidateShopInventoryPush(shopRow, auth, prov); err != nil {
		return fail("inventory push unavailable for shop")
	}
	syncer, okProv := platformp.AsInventorySync(prov)
	if !okProv || syncer == nil {
		return fail("inventory sync adapter missing")
	}

	options := map[string]any{}
	if len(taskRow.Input) > 0 {
		var envelope map[string]any
		if err := json.Unmarshal(taskRow.Input, &envelope); err != nil {
			return fail("invalid inventory task input")
		}
		if raw, exists := envelope["options"]; exists {
			switch t := raw.(type) {
			case map[string]any:
				options = platformp.TrimRawMap(t, 16, 200)
			}
		}
	}

	timeout := s.TaskTimeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	target := inventoryWriteTarget{task: taskRow, store: shopRow, auth: revision, sku: &sku.ProductSKU, productUpdatedAt: sku.ParentUpdatedAt, pub: &pub, line: &psku}
	prepared = &target
	if err := target.validate(s.DB.WithContext(runCtx), false); err != nil {
		return fail("inventory binding changed before provider call")
	}
	if err := s.validateInventoryLease(runCtx, taskRow, workerID, claim); err != nil {
		if !errors.Is(err, tasklease.ErrLeaseLost) {
			return fail("inventory lease check failed before provider call")
		}
		return err
	}
	res, err := syncer.SyncInventory(runCtx, platformp.SyncInventoryRequest{
		ShopID:            taskRow.ShopID,
		Platform:          pl,
		Auth:              auth,
		PublicationID:     pub.ID,
		PublicationSKUID:  psku.ID,
		ExternalProductID: extPID,
		ExternalSKUID:     extSK,
		SKUCode:           strings.TrimSpace(sku.SKUCode),
		Stock:             taskRow.TargetStock,
		Options:           options,
	})
	saveCtx, stopSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stopSave()
	ctx = saveCtx
	if err != nil {
		if inventoryOutcomeUncertain(err) {
			s.ObserveInventory(taskRow.Platform, "push", "unknown_result", "unknown_result", "provider_unconfirmed", 1, time.Since(start))
			return s.finishUnknown(ctx, taskRow, workerID, claim, "provider response unconfirmed")
		}
		if errors.Is(err, platformp.ErrPlatformInventorySyncPermissionDenied) {
			return fail("inventory push permission denied")
		}
		if notSent, _ := platformp.InventoryFailureKnown(err); notSent {
			return fail("inventory provider request not sent")
		}
		var de *platformdouyin.Error
		if errors.As(err, &de) {
			return fail("inventory provider rejected request: " + de.Code)
		}
		return fail("inventory provider rejected request")
	}
	if res == nil || res.Stock < 0 || res.Stock != taskRow.TargetStock || strings.TrimSpace(res.ExternalSKUID) != extSK ||
		strings.TrimSpace(res.ExternalProductID) != extPID {
		return s.finishUnknown(ctx, taskRow, workerID, claim, "provider response mismatch")
	}
	if st := strings.TrimSpace(res.Status); !strings.EqualFold(st, "success") {
		if strings.EqualFold(st, "failed") {
			return fail("provider reported failure")
		}
		return s.finishUnknown(ctx, taskRow, workerID, claim, "provider status unconfirmed")
	}
	stockOut := res.Stock
	outJSON, err := json.Marshal(map[string]any{"status": "success", "appliedStock": stockOut, "skuCode": strings.TrimSpace(sku.SKUCode), "providerSummary": platformp.TrimRawMap(res.RawSummary, 12, 200)})
	if err != nil {
		return s.finishUnknown(ctx, taskRow, workerID, claim, "provider summary invalid")
	}
	fin := time.Now().UTC()
	err = s.finishInventorySyncTask(ctx, taskRow, workerID, claim, map[string]any{"status": StatusSuccess, "finished_at": fin, "output": datatypes.JSON(outJSON), "error_message": ""}, func(tx *gorm.DB) error {
		if err := target.validate(tx, true); err != nil {
			return err
		}
		r := tx.Model(&productpublish.ProductPublicationSKU{}).Where("id=? AND publication_id=? AND product_sku_id=? AND external_sku_id=? AND updated_at=?", psku.ID, pub.ID, skuUUID, psku.ExternalSKUID, psku.UpdatedAt).
			Where("COALESCE(bind_status,'')=?", psku.BindStatus).
			Updates(map[string]any{"stock": stockOut, "updated_at": fin})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return fmt.Errorf("listing changed during sync")
		}
		return syncChange(tx, taskRow, claim.LeaseVersion, ChangeSyncSuccess, derefStock(psku.Stock), stockOut)
	})
	if err != nil {
		if errors.Is(err, tasklease.ErrLeaseLost) {
			return unknownWriteError(ctx, taskRow, claim, err)
		}
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		return s.finishUnknown(cleanup, taskRow, workerID, claim, "provider accepted, local persistence unconfirmed")
	}
	if s.OpLog != nil {
		s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
			AdminUserID: taskRow.CreatedBy,
			Action:      "inventory.sync.success",
			Resource:    "inventory_sync_task",
			ResourceID:  taskID.String(),
			Status:      "success",
			Message:     attempt + " " + fmt.Sprintf("taskId=%s shop=%s target=%d mirrored=%d", taskID, taskRow.ShopID, taskRow.TargetStock, stockOut),
		})
		if strings.TrimSpace(strings.ToLower(taskRow.Platform)) == "douyin_shop" {
			s.syncAudit(ctx, operationlog.WriteOpts{TenantID: taskRow.TenantID,
				AdminUserID: taskRow.CreatedBy,
				Action:      "douyin.inventory.sync.success",
				Resource:    "inventory_sync_task",
				ResourceID:  taskID.String(),
				Status:      "success",
				Message: fmt.Sprintf("taskId=%s shop=%s sku=%s target=%d",
					taskID.String(), taskRow.ShopID.String(), extSK, taskRow.TargetStock),
			})
			douyinmetrics.RecordInventorySync("success")
		}
	}
	s.ObserveInventory(taskRow.Platform, "push", "push", "success", "", 1, time.Since(start))

	return nil
}

func unknownWriteError(ctx context.Context, t *InventorySyncTask, claim *tasklease.ClaimResult, err error) error {
	slog.WarnContext(ctx, "inventory_sync_unknown_write_failed", "tenantId", t.TenantID, "taskId", t.ID, "batchId", t.BatchID, "version", claim.LeaseVersion, "executionId", claim.ExecutionID, "leaseLost", errors.Is(err, tasklease.ErrLeaseLost))
	return &committedSyncError{message: fmt.Sprintf("%s: inventory task %s committed, refresh task list", UnknownInventoryResult, t.ID), cause: err}
}

func (s *Service) finishUnknown(ctx context.Context, t *InventorySyncTask, workerID string, claim *tasklease.ClaimResult, reason string) error {
	msg := UnknownInventoryResult + ": " + reason + ", verify platform stock before any new operation"
	if err := s.finishInventorySyncTask(ctx, t, workerID, claim, map[string]any{"status": StatusFailed, "finished_at": time.Now().UTC(), "error_message": msg}, nil); err != nil {
		return unknownWriteError(ctx, t, claim, err)
	}
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: t.TenantID, AdminUserID: t.CreatedBy, Action: "inventory.sync.failed", Resource: "inventory_sync_task", ResourceID: t.ID.String(), Status: "failed", Message: fmt.Sprintf("%s batch=%v version=%d executionId=%s", msg, t.BatchID, claim.LeaseVersion, claim.ExecutionID)})
	return errors.New(msg)
}

// Unclassified errors after calling an adapter never establish a refusal.
func inventoryOutcomeUncertain(err error) bool {
	if err == nil {
		return false
	}
	var de *platformdouyin.Error
	if errors.Is(err, platformp.ErrInventoryUnconfirmed) || errors.As(err, &de) && de.UnknownResult {
		return true
	}
	_, known := platformp.InventoryFailureKnown(err)
	return !known
}
