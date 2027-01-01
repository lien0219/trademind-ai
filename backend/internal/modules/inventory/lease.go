package inventory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Service) inventoryLeaseTTL() time.Duration {
	if s != nil && s.TaskTimeout > 0 {
		return s.TaskTimeout
	}
	return 120 * time.Second
}

// A failed attempt with unknown external outcome requires manual reconciliation.
// Never let a retry route interpret it as a confirmed platform rejection.
const UnknownInventoryResult = "INVENTORY_SYNC_RESULT_UNKNOWN"

// Keep the existing review prefix for older clients. This attempt did not
// reach the provider. Only its predecessor has an uncertain external effect.
const blockedByUnknown = UnknownInventoryResult + ": not sent, previous result unresolved"

func SyncResultUnknown(message string) bool {
	return SyncNeedsReview(message) && !strings.HasPrefix(message, blockedByUnknown)
}

func SyncNeedsReview(message string) bool {
	return strings.HasPrefix(message, UnknownInventoryResult)
}

func (s *Service) tryClaimInventorySyncTask(ctx context.Context, taskID uuid.UUID, workerID string, lease time.Duration, version *int) (*InventorySyncTask, *tasklease.ClaimResult, bool, error) {
	var task InventorySyncTask
	var claim tasklease.ClaimResult
	var ok bool
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Same lock order as retry: listing, task, batch. Force-created and
		// out-of-order deliveries may have distinct task IDs for one listing.
		var locked []uuid.UUID
		pending := tx.Model(&InventorySyncTask{}).Select("publication_sku_id").Where("id=? AND status=?", taskID, StatusPending)
		if version != nil {
			pending = pending.Where("lock_version=?", *version)
		}
		if err := tx.Table("product_publication_skus").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id IN (?)", pending).Pluck("id", &locked).Error; err != nil {
			return err
		}
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status=?", taskID, StatusPending)
		if version != nil {
			q = q.Where("lock_version=?", *version)
		}
		row := q.Limit(1).Find(&task)
		if row.Error != nil || row.RowsAffected == 0 {
			return row.Error
		}
		if task.PublicationSKUID != nil {
			if len(locked) != 1 || locked[0] != *task.PublicationSKUID {
				return errListingChanged
			}
			if err := checkListingAttempts(tx, task.TenantID, []uuid.UUID{task.ID}); err != nil {
				return err
			}
		}
		var err error
		claim, ok, err = tasklease.TryClaim(ctx, tx, task.TableName(), StatusPending, StatusRunning, taskID, workerID, lease)
		if err != nil || !ok {
			return err
		}
		if task.BatchID != nil {
			_, err = reconcileInventorySyncBatch(tx, task.TenantID, *task.BatchID, StatusPending, StatusRunning)
		}
		return err
	})
	return &task, &claim, ok && err == nil, err
}

func (s *Service) startInventoryLeaseRenewal(ctx context.Context, taskID uuid.UUID, workerID string, claim *tasklease.ClaimResult, leaseTTL time.Duration) (stop func()) {
	if s == nil || s.DB == nil || claim == nil {
		return func() {}
	}
	return tasklease.StartRenewal(ctx, s.DB, InventorySyncTask{}.TableName(), StatusRunning, taskID, workerID, claim.ExecutionID, claim.LeaseVersion, leaseTTL)
}

func (s *Service) validateInventoryLease(ctx context.Context, taskID uuid.UUID, workerID string, claim *tasklease.ClaimResult) error {
	if claim == nil {
		return tasklease.ErrLeaseLost
	}
	return tasklease.ValidateLease(ctx, s.DB, InventorySyncTask{}.TableName(), StatusRunning, taskID, workerID, claim.ExecutionID, claim.LeaseVersion)
}

// The guarded update is the first write. Mirror, ledger and counters commit
// with it or roll back together. Provider I/O never runs in this transaction.
func (s *Service) finishInventorySyncTask(ctx context.Context, task *InventorySyncTask, workerID string, claim *tasklease.ClaimResult, updates map[string]any, apply func(*gorm.DB) error) error {
	if claim == nil {
		return tasklease.ErrLeaseLost
	}
	var terminal *InventorySyncBatch
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		updates["locked_by"], updates["locked_until"], updates["updated_at"] = nil, nil, now
		r := tx.Model(&InventorySyncTask{}).Where("id=? AND tenant_id=? AND status=? AND locked_by=? AND execution_id=? AND lock_version=? AND locked_until>=?", task.ID, task.TenantID, StatusRunning, workerID, claim.ExecutionID.String(), claim.LeaseVersion, now).Updates(updates)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return tasklease.ErrLeaseLost
		}
		if apply != nil {
			if err := apply(tx); err != nil {
				return err
			}
		}
		if task.BatchID != nil {
			var err error
			terminal, err = reconcileInventorySyncBatch(tx, task.TenantID, *task.BatchID, StatusRunning, updates["status"].(string))
			return err
		}
		return nil
	})
	if err == nil {
		s.logTerminalBatch(ctx, terminal)
	}
	return err
}

func (s *Service) failUnclaimed(ctx context.Context, task InventorySyncTask, msg string, cutoff *time.Time) (bool, error) {
	return s.recoverAttempt(ctx, task, StatusPending, msg, cutoff)
}

func (s *Service) recoverAttempt(ctx context.Context, t InventorySyncTask, from, msg string, cutoff *time.Time) (bool, error) {
	var terminal *InventorySyncBatch
	var changed bool
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		q := tx.Model(&InventorySyncTask{}).Where("id=? AND tenant_id=? AND status=? AND lock_version=?", t.ID, t.TenantID, from, t.LockVersion)
		if cutoff != nil {
			q = q.Where("updated_at < ?", *cutoff)
		}
		if from == StatusRunning {
			if cutoff == nil {
				q = q.Where("locked_until < ?", now)
			} else {
				q = q.Where("(locked_by IS NULL OR locked_until IS NULL)")
			}
		}
		r := q.Updates(map[string]any{"status": StatusFailed, "error_message": msg, "finished_at": now, "locked_by": nil, "locked_until": nil, "updated_at": now})
		if r.Error != nil || r.RowsAffected == 0 {
			return r.Error
		}
		changed = true
		if t.BatchID != nil {
			var err error
			terminal, err = reconcileInventorySyncBatch(tx, t.TenantID, *t.BatchID, from, StatusFailed)
			return err
		}
		return nil
	})
	if err != nil || !changed {
		return false, err
	}
	s.logTerminalBatch(ctx, terminal)
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: t.TenantID, AdminUserID: t.CreatedBy, Action: "inventory.sync.failed", Resource: "inventory_sync_task", ResourceID: t.ID.String(), Status: "failed", Message: fmt.Sprintf("%s batch=%v version=%d", msg, t.BatchID, t.LockVersion)})
	return true, nil
}

func (s *Service) recoverRunning(ctx context.Context, id uuid.UUID, cutoff *time.Time) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("inventory: no db")
	}
	var t InventorySyncTask
	if err := s.DB.WithContext(ctx).First(&t, "id=?", id).Error; err != nil {
		return err
	}
	if t.Status != StatusRunning {
		return nil
	}
	_, err := s.recoverAttempt(ctx, t, StatusRunning, UnknownInventoryResult+": worker lease expired, verify platform stock", cutoff)
	return err
}

func (s *Service) RecoverLeaseExpired(ctx context.Context, id uuid.UUID) error {
	return s.recoverRunning(ctx, id, nil)
}
func (s *Service) RecoverLegacyRunning(ctx context.Context, id uuid.UUID, cutoff time.Time) error {
	return s.recoverRunning(ctx, id, &cutoff)
}

// RecoverPending uses the existing, opt-in reaper. A stale queue delivery
// is harmless after this transition. There is no automatic provider replay.
func (s *Service) RecoverPending(ctx context.Context, cutoff time.Time) error {
	var rows []InventorySyncTask
	if err := s.DB.WithContext(ctx).Select("id,tenant_id,batch_id,lock_version,created_by").Where("status=? AND updated_at<?", StatusPending, cutoff).Order("updated_at,id").Limit(50).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) > 0 && s.QueueEnabled {
		// Age alone cannot distinguish a lost delivery from slow consumers.
		// Do not scan or mutate the Redis list to search for task IDs.
		if s.Redis == nil || s.Redis.Client == nil {
			return ErrRedisQueueUnavailable
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		depth, err := s.Redis.LLen(probe, s.normalizedQueueName()).Result()
		cancel()
		if err != nil {
			return fmt.Errorf("inventory: queue depth unavailable: %w", err)
		}
		if depth > 0 {
			slog.WarnContext(ctx, "inventory_sync_pending_backlog", "ready", depth, "oldestTaskId", rows[0].ID, "candidates", len(rows))
			return nil
		}
	}
	var failures error
	for _, t := range rows {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		if _, err := s.failUnclaimed(ctx, t, "inventory dispatch expired before worker claim", &cutoff); err != nil {
			failures = errors.Join(failures, fmt.Errorf("inventory pending task %s: %w", t.ID, err))
		}
	}
	return failures
}
