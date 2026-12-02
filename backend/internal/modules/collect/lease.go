package collect

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
)

func (s *Service) collectLeaseTTL() time.Duration {
	sec := 600
	if s != nil && s.TaskLeaseTimeoutSeconds > 0 {
		sec = s.TaskLeaseTimeoutSeconds
	}
	colSec := 60
	if s != nil && s.CollectorTimeoutSeconds > 0 {
		colSec = s.CollectorTimeoutSeconds
	}
	if sec < colSec+60 {
		sec = colSec + 60
	}
	return time.Duration(sec) * time.Second
}

// tryClaimCollectTask atomically moves pending/retrying (due) to running with a lease.
func (s *Service) tryClaimCollectTask(ctx context.Context, taskID uuid.UUID, workerID string, lease time.Duration) (*CollectTask, *tasklease.ClaimResult, bool, error) {
	if s == nil || s.DB == nil {
		return nil, nil, false, fmt.Errorf("collect: no db")
	}
	claim, ok, err := tasklease.TryClaimPendingOrRetrying(ctx, s.DB, CollectTask{}.TableName(), StatusPending, StatusRetrying, StatusRunning, taskID, workerID, lease)
	if err != nil || !ok {
		return nil, nil, ok, err
	}
	var task CollectTask
	if err := s.DB.WithContext(ctx).First(&task, "id = ?", taskID).Error; err != nil {
		return nil, nil, false, err
	}
	return &task, &claim, true, nil
}

func (s *Service) startCollectLeaseRenewal(ctx context.Context, taskID uuid.UUID, workerID string, claim *tasklease.ClaimResult, leaseTTL time.Duration) (stop func()) {
	if s == nil || s.DB == nil || claim == nil {
		return func() {}
	}
	return tasklease.StartRenewal(ctx, s.DB, CollectTask{}.TableName(), StatusRunning, taskID, workerID, claim.ExecutionID, claim.LeaseVersion, leaseTTL)
}

func (s *Service) validateCollectLease(ctx context.Context, taskID uuid.UUID, workerID string, claim *tasklease.ClaimResult) error {
	if claim == nil {
		return tasklease.ErrLeaseLost
	}
	return tasklease.ValidateLease(ctx, s.DB, CollectTask{}.TableName(), StatusRunning, taskID, workerID, claim.ExecutionID, claim.LeaseVersion)
}

func (s *Service) finishCollectTask(ctx context.Context, taskID uuid.UUID, workerID string, claim *tasklease.ClaimResult, updates map[string]any) error {
	if err := s.validateCollectLease(ctx, taskID, workerID, claim); err != nil {
		slog.Warn("collect_lease_lost_on_finish", "taskId", taskID.String(), "workerId", workerID, "error", err.Error())
		return err
	}
	now := time.Now().UTC()
	updates["locked_by"] = nil
	updates["locked_until"] = nil
	updates["updated_at"] = now
	res := s.DB.WithContext(ctx).Model(&CollectTask{}).
		Where("id = ? AND locked_by = ? AND execution_id = ? AND lock_version = ?",
			taskID, workerID, claim.ExecutionID.String(), claim.LeaseVersion).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return tasklease.ErrLeaseLost
	}
	return nil
}

// RecoverLeaseExpired is invoked by the task reaper when locked_until passes.
func (s *Service) RecoverLeaseExpired(ctx context.Context, taskID uuid.UUID) error {
	now := time.Now().UTC()
	return s.recoverUnconfirmedCollectTask(ctx, taskID,
		"locked_until < ?", now, EventWorkerLeaseExpired)
}

// RecoverLegacyRunning handles historical running rows without lease metadata.
func (s *Service) RecoverLegacyRunning(ctx context.Context, taskID uuid.UUID, legacyCutoff time.Time) error {
	return s.recoverUnconfirmedCollectTask(ctx, taskID,
		"(locked_by IS NULL OR locked_until IS NULL) AND updated_at < ?", legacyCutoff, EventWorkerLeaseRecovered)
}

// No durable marker proves whether an interrupted worker already dispatched a
// request. Do not replay it automatically, and do not race a renewed lease or a
// completed import with a separate unconditional status update.
func (s *Service) recoverUnconfirmedCollectTask(ctx context.Context, taskID uuid.UUID, condition string, cutoff time.Time, event string) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("collect: no db")
	}
	var task CollectTask
	if err := s.DB.WithContext(ctx).First(&task, "id = ?", taskID).Error; err != nil {
		return err
	}
	outcome := uncertainCollectOutcome(nil)
	now := time.Now().UTC()
	res := s.DB.WithContext(ctx).Model(&CollectTask{}).
		Where("id = ? AND status = ? AND lock_version = ?", taskID, StatusRunning, task.LockVersion).
		Where(condition, cutoff).
		Updates(map[string]any{
			"status": StatusFailed, "error_message": outcome.Message, "finished_at": now,
			"next_retry_at": nil, "retry_enqueued_at": nil,
			"locked_by": nil, "locked_until": nil, "execution_id": nil, "heartbeat_at": nil,
			"updated_at": now,
		})
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	s.RecordTaskEvent(ctx, &task, TaskEventInput{
		EventType: event, FromStatus: StatusRunning, ToStatus: StatusFailed,
		Message: outcome.Message, ErrorMessage: outcome.Message,
		RetryCount: task.RetryCount, MaxRetries: s.effectiveMaxRetries(&task),
	})
	s.observeCollectWorkerEvent(&task, "worker_interrupted")
	payload := collectorRejectExtras(outcome)
	payload["retryable"] = false
	s.recordCollectTaskFailure(ctx, &task, StatusRunning, outcome.Message, payload)
	return nil
}

func (s *Service) handleCollectPanic(parent context.Context, taskID uuid.UUID, workerID string, panicVal any) {
	if s == nil || s.DB == nil {
		return
	}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	var cur CollectTask
	if err := s.DB.WithContext(ctx).First(&cur, "id = ?", taskID).Error; err != nil {
		return
	}
	if cur.Status != StatusRunning || cur.LockedBy == nil || *cur.LockedBy != workerID {
		return
	}
	msg := truncateRunes(fmt.Sprintf("collect worker panic: %v", panicVal), 8000)
	s.failTask(ctx, &cur, StatusRunning, msg, map[string]any{"panic": true}, workerID, nil)
}
