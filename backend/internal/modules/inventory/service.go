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
	"github.com/trademind-ai/trademind/backend/internal/modules/idempotency"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"github.com/trademind-ai/trademind/backend/internal/modules/worker"
	"github.com/trademind-ai/trademind/backend/internal/pkg/metrics"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
	"github.com/trademind-ai/trademind/backend/internal/rdb"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Service orchestrates append-only ledger rows + outbound provider inventory_sync tasks.
type Service struct {
	DB           *gorm.DB
	Redis        *rdb.Client
	Shops        *shop.Service
	Settings     *settings.Service
	OpLog        *operationlog.Service
	Idempotency  *idempotency.Service
	Metrics      *metrics.Catalog
	Warehouses   *warehouse.Service
	QueueEnabled bool
	QueueName    string
	TaskTimeout  time.Duration
}

func (s *Service) normalizedQueueName() string {
	q := strings.TrimSpace(s.QueueName)
	if q == "" {
		return "inventory:sync:tasks"
	}
	return q
}

func clampStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max]
}

func derefStock(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func pagesOf(total int64, ps int) int {
	if ps < 1 {
		ps = 20
	}
	pages := int(total) / ps
	if int(total)%ps != 0 {
		pages++
	}
	if pages == 0 && total > 0 {
		pages = 1
	}
	return pages
}

func ptrUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func taskInputSnap(mode string, target int, publicationSKUID uuid.UUID, productSKUID *uuid.UUID, pubID uuid.UUID,
	shop uuid.UUID, options map[string]any, batchID *uuid.UUID, batchNo string,
) datatypes.JSON {
	m := map[string]any{
		"taskType":     TaskTypeInventorySync,
		"mode":         mode,
		"targetStock":  target,
		"stockVersion": target,
		"shopId":       shop.String(),
	}
	if publicationSKUID != uuid.Nil {
		m["publicationSkuId"] = publicationSKUID.String()
	}
	if pubID != uuid.Nil {
		m["publicationId"] = pubID.String()
	}
	if productSKUID != nil && *productSKUID != uuid.Nil {
		m["productSkuId"] = productSKUID.String()
	}
	if batchID != nil && *batchID != uuid.Nil {
		m["batchId"] = batchID.String()
	}
	if strings.TrimSpace(batchNo) != "" {
		m["batchNo"] = strings.TrimSpace(batchNo)
	}
	if len(options) > 0 {
		m["options"] = platformp.TrimRawMap(options, 12, 200)
	}
	b, _ := json.Marshal(m)
	return b
}

func (s *Service) enqueue(ctx context.Context, taskID uuid.UUID, version int) error {
	if s.Redis == nil || s.Redis.Client == nil {
		return ErrRedisQueueUnavailable
	}
	msg := QueueMessage{TaskID: taskID.String(), Version: version}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return s.Redis.LPush(ctx, s.normalizedQueueName(), string(b)).Err()
}

func (s *Service) persistTaskAndMaybeRun(ctx context.Context, t *InventorySyncTask, admin *uuid.UUID) error {
	if t == nil {
		return fmt.Errorf("task nil")
	}
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scoped := *s
		scoped.DB = tx
		if t.PublicationSKUID != nil {
			var id uuid.UUID
			if err := tx.Table("product_publication_skus").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND publication_id=? AND product_sku_id=?", *t.PublicationSKUID, t.PublicationID, t.ProductSKUID).Row().Scan(&id); err != nil {
				return err
			}
			dup, err := scoped.hasDuplicateInventorySync(ctx, t.TenantID, id, t.TargetStock)
			if err != nil {
				return err
			}
			if dup {
				return fmt.Errorf("%s", errInventoryPushInProgress)
			}
			if err := checkUnresolvedListings(tx, t.TenantID, []uuid.UUID{id}); err != nil {
				return err
			}
		}
		var job *pushAcquire
		if t.Mode == ModeManual && s.Idempotency != nil && t.ProductSKUID != nil && t.PublicationSKUID != nil {
			scoped.Idempotency = s.Idempotency.WithDB(tx)
			var err error
			job, _, err = scoped.acquireInventoryPush(ctx, t.Platform, t.ShopID, *t.ProductSKUID, *t.PublicationSKUID, t.TargetStock, admin)
			if err != nil || job == nil {
				return err
			}
		}
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		return scoped.completeInventoryPush(ctx, job, t.ID)
	}); err != nil {
		return err
	}
	if t.ID == uuid.Nil {
		return nil
	}
	return s.dispatchInventoryTask(ctx, *t, nil, admin, false)
}

func (s *Service) hasDuplicateInventorySync(ctx context.Context, tenantID int64, pubSKUID uuid.UUID, target int) (bool, error) {
	if s == nil || s.DB == nil || pubSKUID == uuid.Nil {
		return false, nil
	}
	var ids []uuid.UUID
	err := s.DB.WithContext(ctx).Model(&InventorySyncTask{}).
		Where("tenant_id = ? AND publication_sku_id = ? AND target_stock = ? AND status IN ?", tenantID, pubSKUID, target, []string{StatusPending, StatusRunning}).
		Limit(1).Pluck("id", &ids).Error
	return len(ids) != 0, err
}

func (s *Service) dispatchInventoryTask(ctx context.Context, t InventorySyncTask, previous, admin *uuid.UUID, retry bool) error {
	err := s.enqueueOrRunInventoryTask(ctx, t)
	action, status := "inventory.sync.create", "success"
	if retry {
		action = "inventory.sync.retry"
	}
	if err != nil {
		status = "failed"
	}
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: t.TenantID, AdminUserID: admin, Action: action, Resource: "inventory_sync_task", ResourceID: t.ID.String(), Status: status,
		Message: fmt.Sprintf("committed=true queue=%t version=%d previousBatch=%v batch=%v", s.QueueEnabled, t.LockVersion, previous, t.BatchID)})
	return err
}

func (s *Service) enqueueOrRunInventoryTask(ctx context.Context, t InventorySyncTask) error {
	// A lost LPUSH reply does not prove that no worker received the job.
	// Invalidate only this still-unclaimed attempt. Never run it a second way.
	var err error
	reason := "inventory dispatch not confirmed"
	if !s.QueueEnabled {
		run, cancel := context.WithTimeout(ctx, s.inventoryLeaseTTL())
		defer cancel()
		err = s.processInventoryAttempt(run, t.ID, worker.GenerateInlineWorkerID(worker.TypeInventorySync), &t.LockVersion)
	} else {
		send, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err = send.Err(); err == nil {
			err = s.enqueue(send, t.ID, t.LockVersion)
			if err == ErrRedisQueueUnavailable {
				reason = "inventory dispatch queue unavailable before send"
			}
		} else {
			reason = "inventory dispatch cancelled before send"
		}
	}
	if err == nil {
		return nil
	}
	// The worker has already handled the rejection or attempted to record
	// an unknown outcome. Never downgrade it to an ordinary queue failure.
	if !s.QueueEnabled && (errors.Is(err, errListingUncertain) || SyncNeedsReview(err.Error())) {
		message := fmt.Sprintf("inventory task %s committed, refresh task list", t.ID)
		if errors.Is(err, errListingUncertain) || !SyncResultUnknown(err.Error()) {
			message = blockedByUnknown + ": " + message
		} else {
			message = UnknownInventoryResult + ": " + message
		}
		return &committedSyncError{message: message, cause: err}
	}
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	changed, saveErr := s.failUnclaimed(cleanup, t, reason, nil)
	slog.WarnContext(cleanup, "inventory_sync_dispatch_unconfirmed", "tenantId", t.TenantID, "taskId", t.ID, "batchId", t.BatchID, "version", t.LockVersion, "unclaimed", changed, "cleanupFailed", saveErr != nil)
	if saveErr != nil {
		return &committedSyncError{message: fmt.Sprintf("inventory task %s dispatch and status unconfirmed", t.ID), cause: saveErr}
	}
	return &committedSyncError{message: fmt.Sprintf("inventory task %s dispatch not confirmed, check task status", t.ID), cause: err}
}
