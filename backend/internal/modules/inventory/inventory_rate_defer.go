package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// A later manual retry must not inherit the previous attempt's throttle count.
func (s *Service) inventoryRateDeferral(ctx context.Context, taskID uuid.UUID, version int) (int64, error) {
	key := fmt.Sprintf("inv:sync:defer:%s:%d", taskID, version)
	pipe := s.Redis.TxPipeline()
	n := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, 30*time.Minute)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return n.Result()
}
