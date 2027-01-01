package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/worker"
	"github.com/trademind-ai/trademind/backend/internal/pkg/taskqueue"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasktenant"
	"gorm.io/gorm"
)

// StartWorker runs Redis BRPOP consumers until ctx cancelled.
func StartWorker(ctx context.Context, wg *sync.WaitGroup, log *slog.Logger, svc *Service, queueName string, concurrency int, reg *worker.Registry) {
	if svc == nil || svc.Redis == nil || svc.Redis.Client == nil {
		return
	}
	if queueName == "" {
		queueName = "inventory:sync:tasks"
	}
	concurrency = normalizeConcurrency(concurrency)

	group, err := taskqueue.RegisterConsumerGroup(ctx, svc.Redis.Client, queueName)
	if err != nil {
		if log != nil {
			log.Warn("inventory_sync_consumer_group_register_failed", "category", classifyInventoryError(err.Error()))
		}
		return
	}
	if _, err := group.RecoverIfIdle(ctx); err != nil && log != nil {
		log.Warn("inventory_sync_queue_recovery_failed", "category", classifyInventoryError(err.Error()))
	}
	var slots sync.WaitGroup
	slots.Add(1) // registration barrier; prevents cleanup from racing the loop below
	wg.Add(1)
	go func() {
		defer wg.Done()
		slots.Wait()
		SetInventorySyncWorkersRunning(false)
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := group.Stop(cleanup); err != nil && log != nil {
			log.Warn("inventory_sync_consumer_group_stop_failed", "category", classifyInventoryError(err.Error()))
		}
	}()

	for i := 0; i < concurrency; i++ {
		consumer, err := group.RegisterSlot(ctx)
		if err != nil {
			if log != nil {
				log.Warn("inventory_sync_consumer_slot_register_failed", "worker", i+1, "category", classifyInventoryError(err.Error()))
			}
			continue
		}
		SetInventorySyncWorkersRunning(true)
		slots.Add(1)
		wg.Add(1)
		go func(slot int, consumer *taskqueue.ConsumerSlot) {
			defer wg.Done()
			defer slots.Done()
			defer func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := consumer.Stop(cleanup); err != nil && log != nil {
					log.Warn("inventory_sync_consumer_slot_stop_failed", "worker", slot, "category", classifyInventoryError(err.Error()))
				}
			}()
			var wid string
			if reg != nil {
				inst := reg.Register(ctx, worker.TypeInventorySync, fmt.Sprintf("inventory-sync-%d", slot), map[string]any{"queue": queueName})
				if inst != nil {
					defer inst.Stop(context.Background())
					wid = inst.WorkerID()
				}
			}
			if wid == "" {
				wid = worker.GenerateWorkerID(worker.TypeInventorySync)
			}
			runInventorySyncWorker(ctx, log, svc, queueName, slot, wid, consumer.ID())
		}(i+1, consumer)
	}
	slots.Done()
}

func runInventorySyncWorker(ctx context.Context, log *slog.Logger, svc *Service, queueName string, slot int, workerLeaseID, consumerID string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		payload, err := taskqueue.Reserve(ctx, svc.Redis.Client, queueName, consumerID, 5*time.Second)
		if err != nil {
			if !waitInventoryQueue(ctx) {
				return
			}
			continue
		}
		var tid uuid.UUID
		var msg QueueMessage
		ack := func() {
			if err := taskqueue.Ack(ctx, svc.Redis.Client, queueName, consumerID, payload); err != nil && log != nil {
				log.Warn("inventory_sync_worker_ack_failed", "worker", slot, "taskId", tid, "version", msg.Version, "category", classifyInventoryError(err.Error()))
			}
		}
		requeue := func(cause error) {
			if !waitInventoryQueue(ctx) {
				return
			}
			if err := taskqueue.Requeue(ctx, svc.Redis.Client, queueName, consumerID, payload); err != nil && log != nil {
				log.Error("inventory_sync_worker_requeue_failed", "worker", slot, "category", classifyInventoryError(err.Error()), "cause", classifyInventoryError(cause.Error()))
			} else if log != nil {
				log.Warn("inventory_sync_worker_requeued", "worker", slot, "category", classifyInventoryError(cause.Error()))
			}
		}

		if err := json.Unmarshal([]byte(payload), &msg); err != nil {
			if log != nil {
				log.Warn("inventory_sync_worker_bad_message", "worker", slot, "category", classifyInventoryError(err.Error()))
			}
			ack()
			continue
		}
		tid, err = uuid.Parse(strings.TrimSpace(msg.TaskID))
		if err != nil {
			if log != nil {
				log.Warn("inventory_sync_worker_bad_task_id", "worker", slot, "category", classifyInventoryError(err.Error()))
			}
			ack()
			continue
		}

		jobCtx := ctx
		plat := ""
		var shopID uuid.UUID
		if svc.DB == nil {
			if log != nil {
				log.Warn("inventory_sync_worker_tenant_missing", "worker", slot, "taskId", tid.String(), "error", "database unavailable")
			}
			requeue(errors.New("database unavailable"))
			continue
		}
		var probe InventorySyncTask
		{
			if err := svc.DB.WithContext(jobCtx).Select("id, platform, shop_id, tenant_id, status, batch_id, lock_version, created_by, execution_id").First(&probe, "id = ?", tid).Error; err != nil {
				if log != nil {
					log.Warn("inventory_sync_worker_tenant_missing", "worker", slot, "taskId", tid.String(), "category", classifyInventoryError(err.Error()))
				}
				if errors.Is(err, gorm.ErrRecordNotFound) {
					ack()
				} else {
					requeue(err)
				}
				continue
			}
			// Older retry messages had no version and retained the preceding execution ID.
			if probe.Status != StatusPending || probe.LockVersion != msg.Version && !(msg.Version == 0 && probe.ExecutionID != nil) {
				ack()
				continue
			}
			plat = strings.TrimSpace(strings.ToLower(probe.Platform))
			shopID = probe.ShopID
			wctx, _, terr := tasktenant.BeginWorker(jobCtx, svc.DB, probe.TenantID, shopID, "inventory_sync")
			if terr != nil {
				if tasktenant.IsPermanentWorkerScopeError(terr) {
					if _, err := svc.failUnclaimed(jobCtx, probe, tasktenant.WrapError(terr), nil); err != nil {
						if log != nil {
							log.Error("inventory_sync_worker_rejection_failed", "taskId", tid.String(), "category", classifyInventoryError(err.Error()))
						}
						requeue(err)
					} else {
						ack()
					}
				} else {
					requeue(terr)
				}
				if log != nil {
					log.Warn("inventory_sync_worker_tenant_missing", "worker", slot, "taskId", tid.String(), "category", classifyInventoryError(tasktenant.WrapError(terr)))
				}
				continue
			}
			jobCtx = wctx
		}
		deferRate, rerr := svc.InventoryRateDefer(jobCtx, plat)
		if rerr != nil || deferRate {
			var deferCount int64
			if rerr == nil {
				deferCount, rerr = svc.inventoryRateDeferral(jobCtx, tid, probe.LockVersion)
			}
			if rerr != nil || deferCount > 5 {
				reason := "inventory sync deferred too many times due to rate limit"
				if rerr != nil {
					reason = "inventory sync rate limit check unavailable"
				}
				if log != nil {
					log.Warn("inventory_sync_rate_limit_give_up", "worker", slot, "taskId", tid.String(), "platform", plat)
				}
				if _, err := svc.failUnclaimed(jobCtx, probe, reason, nil); err != nil {
					requeue(err)
				} else {
					ack()
				}
				continue
			}
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			requeue(errors.New("inventory sync deferred by rate limit"))
			if log != nil {
				log.Warn("inventory_sync_rate_limit_deferred", "worker", slot, "taskId", tid.String(), "platform", plat)
			}
			continue
		}

		processErr := svc.processInventoryAttempt(jobCtx, tid, workerLeaseID, &probe.LockVersion)
		if processErr != nil {
			if log != nil {
				log.Warn("inventory_sync_worker_task_error", "worker", slot, "tenantId", probe.TenantID, "batchId", probe.BatchID, "taskId", tid, "version", probe.LockVersion, "needsReview", SyncNeedsReview(processErr.Error()), "category", classifyInventoryError(processErr.Error()))
			}
		}
		var state InventorySyncTask
		if qerr := svc.DB.WithContext(jobCtx).Select("status, lock_version").First(&state, "id = ?", tid).Error; qerr != nil {
			requeue(qerr)
			continue
		}
		if state.Status == StatusPending && state.LockVersion == probe.LockVersion {
			if processErr == nil {
				processErr = errors.New("inventory sync task claim is still active")
			}
			requeue(processErr)
			continue
		}
		ack()
	}
}

func normalizeConcurrency(n int) int {
	if n < 1 {
		return 1
	}
	if n > 32 {
		return 32
	}
	return n
}

// Back off on queue or pre-claim storage failures. Shutdown leaves reserved
// messages to the existing consumer recovery protocol.
func waitInventoryQueue(ctx context.Context) bool {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
