package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/logging"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Task rows are locked before batches. A membership change recounts each
// affected batch once, in UUID order. Worker transitions use constant work.
func reconcileInventorySyncBatch(tx *gorm.DB, tenant int64, id uuid.UUID, from, to string) (*InventorySyncBatch, error) {
	var b InventorySyncBatch
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id=? AND id=?", tenant, id).First(&b).Error; err != nil {
		return nil, err
	}
	before := b.Status
	counts := map[string]*int{StatusPending: &b.PendingCount, StatusRunning: &b.RunningCount, StatusSuccess: &b.SuccessCount, StatusFailed: &b.FailedCount}
	valid := b.TotalCount == b.PendingCount+b.RunningCount+b.SuccessCount+b.FailedCount+b.SkippedCount
	if valid && counts[from] != nil && *counts[from] > 0 && counts[to] != nil {
		*counts[from]--
		*counts[to]++
	} else {
		var rows []struct {
			Status string
			N      int
		}
		if err := tx.Model(&InventorySyncTask{}).Select("status, COUNT(*) AS n").Where("tenant_id=? AND batch_id=?", tenant, id).Group("status").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, n := range counts {
			*n = 0
		}
		for _, r := range rows {
			if r.Status == StatusCancelled {
				b.FailedCount += r.N
				continue
			}
			if counts[r.Status] == nil {
				return nil, fmt.Errorf("inventory: unrecognized batch task status")
			}
			*counts[r.Status] += r.N
		}
	}
	b.TotalCount = b.PendingCount + b.RunningCount + b.SuccessCount + b.FailedCount + b.SkippedCount
	b.Status = deriveInventorySyncBatchStatus(b.PendingCount, b.RunningCount, b.SuccessCount, b.FailedCount)
	if b.TotalCount == 0 {
		b.Status = BatchStatusCancelled
	}
	now := time.Now().UTC()
	wasActive := before == BatchStatusPending || before == BatchStatusRunning
	if b.Status == BatchStatusRunning {
		b.FinishedAt = nil
		if !wasActive {
			b.StartedAt = nil
		}
	} else if b.FinishedAt == nil {
		b.FinishedAt = &now
	}
	// A queue failure can finish a batch before any worker starts.
	if b.StartedAt == nil && b.RunningCount > 0 {
		b.StartedAt = &now
	}
	out, err := json.Marshal(map[string]any{"pending": b.PendingCount, "running": b.RunningCount, "success": b.SuccessCount, "failed": b.FailedCount, "status": b.Status})
	if err != nil {
		return nil, err
	}
	r := tx.Model(&b).Where("tenant_id=?", tenant).Updates(map[string]any{
		"pending_count": b.PendingCount, "running_count": b.RunningCount, "success_count": b.SuccessCount, "failed_count": b.FailedCount,
		"total_count": b.TotalCount, "status": b.Status, "updated_at": now, "started_at": b.StartedAt, "finished_at": b.FinishedAt, "output": datatypes.JSON(out)})
	if r.Error != nil {
		return nil, r.Error
	}
	if r.RowsAffected != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	if wasActive && b.Status != BatchStatusRunning {
		return &b, nil
	}
	return nil, nil
}

func (s *Service) syncAudit(ctx context.Context, opts operationlog.WriteOpts) {
	if s.OpLog == nil {
		return
	}
	if ctx.Err() != nil {
		bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		ctx = bounded
	}
	opts.RequestID = logging.RequestIDFromContext(ctx)
	if err := s.OpLog.WriteBackground(ctx, opts); err != nil {
		slog.WarnContext(ctx, "inventory_sync_audit_failed", "action", opts.Action, "resourceId", opts.ResourceID, "requestId", opts.RequestID)
	}
}

func (s *Service) logTerminalBatch(ctx context.Context, b *InventorySyncBatch) {
	if b == nil {
		return
	}
	status := "success"
	if b.Status != BatchStatusSuccess {
		status = "failed"
	}
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: b.TenantID, AdminUserID: b.CreatedBy, Action: "inventory.sync_batch." + b.Status, Resource: "inventory_sync_batch", ResourceID: b.ID.String(), Status: status,
		Message: fmt.Sprintf("status=%s total=%d skipped=%d success=%d failed=%d", b.Status, b.TotalCount, b.SkippedCount, b.SuccessCount, b.FailedCount)})
}

// All retries (including task center and order exceptions) use one commit
// boundary. A stale selection aborts before any queue or provider call.
func (s *Service) retryInventoryGroup(ctx context.Context, tasks []InventorySyncTask, batch *InventorySyncBatch, move bool, admin *uuid.UUID) error {
	if len(tasks) == 0 || (move && batch == nil) {
		return fmt.Errorf("inventory: missing retry selection")
	}
	ids := []string{}
	tenant := tasks[0].TenantID
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var next *InventorySyncBatch
		if move {
			if err := createSyncBatch(tx, batch); err != nil {
				return err
			}
			next = batch
		}
		// Recheck active shops even for unrestricted tenant administrators.
		var active []uuid.UUID
		shops := make(map[uuid.UUID]bool)
		var storeIDs []uuid.UUID
		for _, t := range tasks {
			if t.TenantID != tenant {
				return gorm.ErrRecordNotFound
			}
			if !shops[t.ShopID] {
				shops[t.ShopID] = true
				storeIDs = append(storeIDs, t.ShopID)
			}
		}
		if err := tx.Table("shops").Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id=? AND deleted_at IS NULL AND id IN ?", tenant, repository.UUIDSet(tx, storeIDs)).Order("id").Pluck("id", &active).Error; err != nil {
			return err
		}
		if len(active) != len(shops) {
			return gorm.ErrRecordNotFound
		}
		if err := s.checkRetryBindings(ctx, tx, tenant, tasks); err != nil {
			return err
		}
		for _, t := range tasks {
			if err := claimSyncRetry(tx, t, next); err != nil {
				return err
			}
			if t.BatchID != nil {
				ids = append(ids, t.BatchID.String())
			}
		}
		slices.Sort(ids)
		for _, id := range slices.Compact(ids) {
			if _, err := reconcileInventorySyncBatch(tx, tenant, uuid.MustParse(id), "", ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := range tasks {
		tasks[i].LockVersion++
		tasks[i].Status = StatusPending
	}
	if batch == nil {
		return s.dispatchSyncRetry(ctx, tasks[0], tasks[0].BatchID, admin)
	}
	return s.dispatchInventoryBatch(ctx, *batch, tasks, admin, true)
}

func (s *Service) dispatchSyncRetry(ctx context.Context, task InventorySyncTask, bid *uuid.UUID, admin *uuid.UUID) error {
	old := task.BatchID
	task.BatchID = bid
	return s.dispatchInventoryTask(ctx, task, old, admin, true)
}

func (s *Service) dispatchInventoryBatch(ctx context.Context, b InventorySyncBatch, tasks []InventorySyncTask, admin *uuid.UUID, retry bool) error {
	action := "inventory.sync_batch.create"
	if retry {
		action = "inventory.sync_batch.retry_failed"
	}
	var first error
	var accepted int
	for i, t := range tasks {
		if ctx.Err() != nil {
			// No send was attempted for the suffix. One bounded transaction
			// invalidates these exact versions without touching claimed rows.
			first = ctx.Err()
			if err := s.cancelUndispatched(ctx, b, tasks[i:]); err != nil {
				first = fmt.Errorf("cancelled, pending cleanup unconfirmed")
				slog.WarnContext(ctx, "inventory_sync_batch_cleanup_failed", "batchId", b.ID, "remaining", len(tasks)-i)
			}
			break
		}
		var err error
		if retry {
			err = s.dispatchSyncRetry(ctx, t, &b.ID, admin)
		} else {
			err = s.enqueueOrRunInventoryTask(ctx, t)
		}
		if err == nil {
			accepted++
		} else if first == nil {
			first = err
		}
	}
	status := "success"
	if first != nil {
		status = "failed"
	}
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: b.TenantID, AdminUserID: admin, Action: action, Resource: "inventory_sync_batch", ResourceID: b.ID.String(), Status: status,
		Message: fmt.Sprintf("committed=%d dispatched=%d unconfirmedOrFailed=%d skipped=%d", len(tasks), accepted, len(tasks)-accepted, b.SkippedCount)})
	if first != nil {
		return fmt.Errorf("inventory batch %s committed, dispatched %d/%d, check task results before retry: %w", b.ID, accepted, len(tasks), first)
	}
	return nil
}

func (s *Service) cancelUndispatched(ctx context.Context, b InventorySyncBatch, remaining []InventorySyncTask) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var terminal *InventorySyncBatch
	err := s.DB.WithContext(cleanup).Transaction(func(tx *gorm.DB) error {
		for chunk := range slices.Chunk(remaining, 100) {
			keys := make([][]any, 0, len(chunk))
			for _, t := range chunk {
				keys = append(keys, []any{t.ID, t.LockVersion})
			}
			now := time.Now().UTC()
			if err := tx.Model(&InventorySyncTask{}).Where("tenant_id=? AND batch_id=? AND status=? AND (id, lock_version) IN ?", b.TenantID, b.ID, StatusPending, keys).
				Updates(map[string]any{"status": StatusFailed, "error_message": "inventory dispatch cancelled before send", "updated_at": now, "finished_at": now}).Error; err != nil {
				return err
			}
		}
		var err error
		terminal, err = reconcileInventorySyncBatch(tx, b.TenantID, b.ID, "", "")
		return err
	})
	if err == nil {
		s.logTerminalBatch(cleanup, terminal)
	}
	return err
}

// Serialize retry against new task creation for the same listing. A later
// attempt may already be queued even if this specific task is still failed.
func (s *Service) checkRetryBindings(ctx context.Context, tx *gorm.DB, tenant int64, tasks []InventorySyncTask) error {
	var ids []uuid.UUID
	selected := make(map[uuid.UUID]*InventorySyncTask)
	for i := range tasks {
		t := &tasks[i]
		if t.PublicationSKUID == nil {
			continue
		}
		id := *t.PublicationSKUID
		if selected[id] != nil {
			return fmt.Errorf("inventory: select only one failed task per listing")
		}
		selected[id] = t
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	var locked []struct{ ID, ShopID uuid.UUID }
	if err := tx.Table("product_publication_skus AS ps").Select("ps.id, pp.shop_id").
		Joins("JOIN product_publications pp ON pp.id=ps.publication_id AND pp.tenant_id=? AND pp.deleted_at IS NULL", tenant).
		Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "ps"}}).
		Where("ps.id IN ?", repository.UUIDSet(tx, ids)).Order("ps.id").Find(&locked).Error; err != nil {
		return err
	}
	if len(locked) != len(ids) {
		return gorm.ErrRecordNotFound
	}
	for _, row := range locked {
		if selected[row.ID] == nil || selected[row.ID].ShopID != row.ShopID {
			return gorm.ErrRecordNotFound
		}
	}
	scoped := *s
	scoped.DB = tx
	busy, err := scoped.blockingPublicationSKUSet(ctx, tenant, ids)
	if err != nil {
		return err
	}
	if len(busy) != 0 {
		return fmt.Errorf("inventory: listing already scheduled")
	}
	// A different task for the same listing can finish between selection and
	// claim. Do not replay an old stock target over a newer success or an
	// unconfirmed external write.
	latest, err := scoped.latestAlertTasks(ctx, tenant, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		last, ok := latest[id]
		if !ok {
			return gorm.ErrRecordNotFound
		}
		if SyncResultUnknown(last.ErrorMessage) {
			return fmt.Errorf("%s: verify platform stock", UnknownInventoryResult)
		}
		if last.TaskID != selected[id].ID && last.Status == StatusSuccess {
			return fmt.Errorf("inventory: newer listing sync already succeeded")
		}
	}
	return nil
}
