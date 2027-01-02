package inventory

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	douyinmetrics "github.com/trademind-ai/trademind/backend/internal/metrics/douyin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
	platformdouyin "github.com/trademind-ai/trademind/backend/internal/providers/platform/douyinshop"
	"gorm.io/datatypes"
)

func (s *Service) guardDouyinInventoryWorker(ctx context.Context, taskID uuid.UUID, task *InventorySyncTask, workerID string, claim *tasklease.ClaimResult) error {
	if task == nil || strings.TrimSpace(strings.ToLower(task.Platform)) != "douyin_shop" {
		return nil
	}
	isScheduled := strings.TrimSpace(task.Mode) != ModeManual
	if ge := platformdouyin.GuardWorkerWithShop(ctx, task.ShopID.String(), platformdouyin.FeatureInventorySync, true, isScheduled); ge != nil {
		douyinmetrics.RecordRuntimeBlockedTask()
		return s.blockDouyinInventoryTask(ctx, taskID, ge, task, workerID, claim)
	}
	return nil
}

func (s *Service) blockDouyinInventoryTask(ctx context.Context, taskID uuid.UUID, ge *platformdouyin.Error, task *InventorySyncTask, workerID string, claim *tasklease.ClaimResult) error {
	if s == nil || s.DB == nil || ge == nil {
		return ge
	}
	fin := time.Now().UTC()
	out := platformdouyin.MarshalRecoveryOutput(nil, platformdouyin.TaskRecoveryMeta{
		RecoveryStatus: platformdouyin.RecoverySkipped,
		LastErrorCode:  ge.Code,
		UserMessage:    ge.Message,
		TechnicalCode:  ge.Code,
	})
	if err := s.finishInventorySyncTask(ctx, task, workerID, claim, map[string]any{
		"status": StatusCancelled, "error_message": ge.Message, "finished_at": fin, "output": datatypes.JSON(out),
	}, nil); err != nil {
		return err
	}
	return ge
}
