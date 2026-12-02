package collect

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

const (
	collectSourceSlotTTL  = 15 * time.Minute
	collectSourceGateWait = 6 * time.Minute
	collectSourceGatePoll = 500 * time.Millisecond
	collectSourceMinGapMs = 1000
	collectDelayMaxMs     = 300_000
)

// Reserve capacity and dispatch spacing in one Redis operation. The server clock
// makes active expiry independent of clock skew across workers. An execution
// token can be removed only by its owner, including after a worker restart.
var collectSourceAcquire = goredis.NewScript(`
local clock = redis.call('TIME')
local now = clock[1] * 1000 + math.floor(clock[2] / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
if redis.call('ZSCORE', KEYS[1], ARGV[1]) then return 1 end
if redis.call('EXISTS', KEYS[2]) == 1 or redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[2]) then return 0 end
redis.call('ZADD', KEYS[1], now + tonumber(ARGV[3]), ARGV[1])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
redis.call('PSETEX', KEYS[2], ARGV[4], '1')
return 1
`)

func sourceGateKeys(source string) []string {
	prefix := "collect:source:{" + canonicalCollectProviderSource(source) + "}:"
	return []string{prefix + "active", prefix + "pace"}
}

func tryCollectSourceSlot(ctx context.Context, client *goredis.Client, keys []string, token string, limit int, ttl, spacing time.Duration) (bool, error) {
	n, err := collectSourceAcquire.Run(ctx, client, keys, token, limit, ttl.Milliseconds(), spacing.Milliseconds()).Int()
	return n == 1, err
}

// collectSourceBudget is shared by single and batch jobs. Keep the existing
// source concurrency limits and batch jitter; the floor also covers single-only sources.
func collectSourceBudget(policy BatchSourcePolicy) (int, time.Duration) {
	gapMs := max(collectSourceMinGapMs, min(collectDelayMaxMs, policy.DelayMinMs))
	return max(1, policy.Concurrency), time.Duration(gapMs) * time.Millisecond
}

func (s *Service) acquireCollectSourceSlot(ctx context.Context, source string, policy BatchSourcePolicy) (func(), error) {
	if s == nil || s.Redis == nil || s.Redis.Client == nil {
		return nil, ErrRedisQueueUnavailable
	}
	limit, spacing := collectSourceBudget(policy)
	client := s.Redis.Client
	keys := sourceGateKeys(source)
	token := uuid.NewString()
	wait, cancel := context.WithTimeout(ctx, collectSourceGateWait)
	defer cancel()
	ticker := time.NewTicker(collectSourceGatePoll)
	defer ticker.Stop()
	for wait.Err() == nil {
		acquired, err := tryCollectSourceSlot(wait, client, keys, token, limit, collectSourceSlotTTL, spacing)
		if err != nil && wait.Err() == nil {
			return nil, fmt.Errorf("collect source gate: %w", ErrRedisQueueUnavailable)
		}
		if acquired {
			return func() {
				// Do not leave an active slot just because the worker context ended.
				// A failed release leaves the remaining TTL as the safe fallback.
				release, stop := context.WithTimeout(context.Background(), time.Second)
				defer stop()
				_ = client.ZRem(release, keys[0], token).Err()
			}, nil
		}
		select {
		case <-wait.Done():
		case <-ticker.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errCollectSourceBusy
}
