package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/logging"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Reuse the same bucket rules for a locked transition and a read-only
// detail snapshot. Skips have no task rows and cannot be reconstructed.
func recountBatchTasks(tx *gorm.DB, b *InventorySyncBatch) error {
	var rows []struct {
		Status string
		N      int
	}
	if err := tx.Model(&InventorySyncTask{}).Select("status, COUNT(*) AS n").Where("tenant_id=? AND batch_id=?", b.TenantID, b.ID).Group("status").Scan(&rows).Error; err != nil {
		return err
	}
	b.PendingCount, b.RunningCount, b.SuccessCount, b.FailedCount = 0, 0, 0, 0
	for _, r := range rows {
		switch r.Status {
		case StatusPending:
			b.PendingCount += r.N
		case StatusRunning:
			b.RunningCount += r.N
		case StatusSuccess:
			b.SuccessCount += r.N
		case StatusFailed, StatusCancelled:
			b.FailedCount += r.N
		default:
			return fmt.Errorf("inventory: unrecognized batch task status")
		}
	}
	return nil
}

// Task rows are locked before batches. A membership change recounts each
// affected batch once, in UUID order. Nonterminal transitions use deltas.
func reconcileInventorySyncBatch(tx *gorm.DB, tenant int64, id uuid.UUID, from, to string) (*InventorySyncBatch, error) {
	var b InventorySyncBatch
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Omit("Input", "Output", "SkippedReason").Where("tenant_id=? AND id=?", tenant, id).First(&b).Error; err != nil {
		return nil, err
	}
	before := b.Status
	counts := map[string]*int{StatusPending: &b.PendingCount, StatusRunning: &b.RunningCount, StatusSuccess: &b.SuccessCount, StatusFailed: &b.FailedCount}
	// Skips have no task rows and cannot be reconstructed.
	if b.SkippedCount < 0 {
		return nil, fmt.Errorf("inventory: invalid batch skip count")
	}
	valid := b.FailedCount >= 0 && b.PendingCount >= 0 && b.RunningCount >= 0 && b.SuccessCount >= 0 && b.TotalCount == b.PendingCount+b.RunningCount+b.SuccessCount+b.FailedCount+b.SkippedCount
	// An arithmetically balanced legacy batch can still have stale buckets.
	// Recount once at the apparent terminal transition, not on every completion.
	delta := valid && counts[from] != nil && *counts[from] > 0 && counts[to] != nil
	if delta {
		*counts[from]--
		*counts[to]++
	}
	recount := !delta || b.RunningCount+b.PendingCount == 0
	if !recount && (to == StatusFailed || to == StatusSuccess) {
		// A stale positive bucket can hide the real last completion. Probe
		// after the batch lock, in a fresh READ COMMITTED statement.
		var live []uuid.UUID
		if err := tx.Model(&InventorySyncTask{}).Where("tenant_id=? AND batch_id=? AND status IN ?", tenant, id, []string{StatusPending, StatusRunning}).
			Limit(1).Pluck("id", &live).Error; err != nil {
			return nil, err
		}
		recount = len(live) == 0
	}
	if recount {
		if err := recountBatchTasks(tx, &b); err != nil {
			return nil, err
		}
	}
	setBatchStatus(&b)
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
	out, err := json.Marshal(batchProgress(&b))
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

func setBatchStatus(b *InventorySyncBatch) {
	b.TotalCount = b.PendingCount + b.RunningCount + b.SuccessCount + b.FailedCount + b.SkippedCount
	b.Status = deriveInventorySyncBatchStatus(b.PendingCount, b.RunningCount, b.SuccessCount, b.FailedCount)
	if b.TotalCount == 0 {
		b.Status = BatchStatusCancelled
	}
}

func batchProgress(b *InventorySyncBatch) map[string]any {
	return map[string]any{"pending": b.PendingCount, "running": b.RunningCount, "success": b.SuccessCount, "failed": b.FailedCount, "status": b.Status}
}

func (s *Service) syncAudit(ctx context.Context, opts operationlog.WriteOpts) {
	if s.OpLog == nil {
		return
	}
	// Keep the shared recovery deadline across rows. An already cancelled
	// caller gets one bounded chance to record the committed operation.
	if ctx.Err() != nil {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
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
	var terminals []*InventorySyncBatch
	tenant := tasks[0].TenantID
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var next *InventorySyncBatch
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
		if move {
			if err := createSyncBatch(tx, batch); err != nil {
				return err
			}
			next = batch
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
			terminal, err := reconcileInventorySyncBatch(tx, tenant, uuid.MustParse(id), "", "")
			if err != nil {
				return err
			}
			if terminal != nil {
				terminals = append(terminals, terminal)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, b := range terminals {
		s.logTerminalBatch(ctx, b)
	}
	for i := range tasks {
		tasks[i].LockVersion++
		tasks[i].Status = StatusPending
		tasks[i].ExecutionID = nil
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
	var review string
	var accepted int
	for i, t := range tasks {
		if ctx.Err() != nil {
			// No send was attempted for the suffix. One bounded transaction
			// invalidates these exact versions without touching claimed rows.
			first = errors.Join(first, ctx.Err())
			if err := s.cancelUndispatched(ctx, b, tasks[i:]); err != nil {
				first = errors.Join(first, fmt.Errorf("cancelled, pending cleanup unconfirmed"))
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
		} else {
			if first == nil {
				first = err
			}
			if SyncResultUnknown(err.Error()) {
				review = UnknownInventoryResult
			} else if review == "" && SyncNeedsReview(err.Error()) {
				review = blockedByUnknown
			}
		}
	}
	status := "success"
	if first != nil {
		status = "failed"
	}
	s.syncAudit(ctx, operationlog.WriteOpts{TenantID: b.TenantID, AdminUserID: admin, Action: action, Resource: "inventory_sync_batch", ResourceID: b.ID.String(), Status: status,
		Message: fmt.Sprintf("committed=%d dispatched=%d unconfirmedOrFailed=%d skipped=%d", len(tasks), accepted, len(tasks)-accepted, b.SkippedCount)})
	if first != nil {
		message := fmt.Sprintf("inventory batch %s committed, dispatched %d/%d, check task results before retry", b.ID, accepted, len(tasks))
		if review != "" {
			message = review + ": " + message
		}
		return &committedSyncError{message: message, cause: first}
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
	var locked []struct {
		ID, ShopID, PublicationID, ProductID uuid.UUID
		ProductSKUID                         *uuid.UUID `gorm:"column:product_sku_id"`
		Platform                             string
	}
	if err := tx.Table("product_publication_skus AS ps").Select("ps.id, pp.shop_id, ps.publication_id, pp.product_id, ps.product_sku_id, pp.platform").
		Joins("JOIN product_publications pp ON pp.id=ps.publication_id AND pp.tenant_id=? AND pp.deleted_at IS NULL", tenant).
		Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "ps"}}).
		Where("ps.id IN ?", repository.UUIDSet(tx, ids)).Order("ps.id").Find(&locked).Error; err != nil {
		return err
	}
	if len(locked) != len(ids) {
		return gorm.ErrRecordNotFound
	}
	for _, row := range locked {
		t := selected[row.ID]
		if t == nil || t.ShopID != row.ShopID || t.ProductID != row.ProductID ||
			t.PublicationID != nil && *t.PublicationID != row.PublicationID ||
			t.ProductSKUID != nil && (row.ProductSKUID == nil || *row.ProductSKUID != *t.ProductSKUID) ||
			t.Platform != "" && !strings.EqualFold(t.Platform, row.Platform) {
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
	taskIDs := make([]uuid.UUID, len(tasks))
	for i := range tasks {
		taskIDs[i] = tasks[i].ID
	}
	return checkListingAttempts(tx, tenant, taskIDs)
}

// Preserve errors.Is for recovery callers without copying database or adapter
// details into HTTP responses for already committed work.
type committedSyncError struct {
	message string
	cause   error
}

func (e *committedSyncError) Error() string { return e.message }
func (e *committedSyncError) Unwrap() error { return e.cause }

// SyncDispatchMessage exposes only service-generated references and safe
// categories to the order exception and failure center retry endpoints.
func SyncDispatchMessage(err error) string {
	var committed *committedSyncError
	if errors.As(err, &committed) {
		return committed.message
	}
	if errors.Is(err, errListingUncertain) {
		return blockedByUnknown
	}
	if err != nil && SyncNeedsReview(err.Error()) {
		return errListingUncertain.Error()
	}
	return "inventory: check selection and task status before retry"
}

var (
	errListingChanged    = errors.New("inventory: listing binding changed")
	errListingBusy       = errors.New("inventory: listing already running")
	errListingUncertain  = errors.New(UnknownInventoryResult + ": verify platform stock")
	errListingSuperseded = errors.New("inventory: newer listing sync already succeeded")
)

// A later ordinary failure is not evidence that an earlier external
// operation was resolved. Check new submissions too, including force batches.
func checkUnresolvedListings(tx *gorm.DB, tenant int64, ids []uuid.UUID) error {
	var found []uuid.UUID
	err := tx.Model(&InventorySyncTask{}).Where("tenant_id=? AND publication_sku_id IN ? AND status=? AND SUBSTR(error_message,1,?)=?", tenant, repository.UUIDSet(tx, ids), StatusFailed, len(UnknownInventoryResult), UnknownInventoryResult).Limit(1).Pluck("id", &found).Error
	if err != nil {
		return err
	}
	if len(found) != 0 {
		return errListingUncertain
	}
	return nil
}

// Called with the listing locks held. A later failed task must not mask a
// previous unconfirmed request or a success newer than the selected target.
func checkListingAttempts(tx *gorm.DB, tenant int64, ids []uuid.UUID) error {
	// Discard ordinary failures and old successes before aggregation.
	// A review warning takes priority over every other conflict.
	var priority int
	err := tx.Table("inventory_sync_tasks AS candidate").
		Joins("JOIN inventory_sync_tasks sibling ON sibling.tenant_id=candidate.tenant_id AND sibling.publication_sku_id=candidate.publication_sku_id AND sibling.id<>candidate.id").
		Where("candidate.tenant_id=? AND candidate.id IN ?", tenant, repository.UUIDSet(tx, ids)).
		Where(`(sibling.status=? OR
			(sibling.status=? AND SUBSTR(sibling.error_message,1,?)=?) OR
			(sibling.status=? AND (candidate.created_at IS NULL OR sibling.created_at IS NULL OR sibling.created_at>=candidate.created_at OR sibling.finished_at>=candidate.created_at)))`,
			StatusRunning, StatusFailed, len(UnknownInventoryResult), UnknownInventoryResult, StatusSuccess).
		Select("COALESCE(MAX(CASE sibling.status WHEN ? THEN 3 WHEN ? THEN 2 ELSE 1 END),0)", StatusFailed, StatusRunning).Row().Scan(&priority)
	if err != nil {
		return err
	}
	switch priority {
	case 3:
		return errListingUncertain
	case 2:
		return errListingBusy
	case 1:
		return errListingSuperseded
	}
	return nil
}
