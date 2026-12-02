package collect

import (
	"context"
	"math/rand/v2"
	"strings"
	"time"
)

func randomDelayMs(minMs, maxMs int) int {
	if minMs < 0 {
		minMs = 0
	}
	if maxMs < minMs {
		maxMs = minMs
	}
	if maxMs == minMs {
		return minMs
	}
	return minMs + rand.IntN(maxMs-minMs+1)
}

// runBatchCollectPreflight retains the existing batch jitter before the shared source gate.
func (s *Service) runBatchCollectPreflight(ctx context.Context, task *CollectTask, policy BatchSourcePolicy) error {
	if task.BatchID == nil || policy.DelayMaxMs <= 0 {
		return nil
	}
	delayMs := randomDelayMs(min(collectDelayMaxMs, policy.DelayMinMs), min(collectDelayMaxMs, policy.DelayMaxMs))
	s.RecordTaskEvent(ctx, task, TaskEventInput{
		EventType:  EventBatchDelayApplied,
		FromStatus: StatusRunning,
		ToStatus:   StatusRunning,
		Message:    "batch random delay before collect",
		PayloadMap: map[string]any{"delayMs": delayMs, "source": strings.TrimSpace(task.Source)},
	})
	timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
