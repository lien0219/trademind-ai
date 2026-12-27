package collect

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/testing/safeenv"
)

func TestCollectSourceBudgetAcrossRedisClients(t *testing.T) {
	cfg, ok, err := safeenv.TestRedisURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_REDIS_URL required for isolated collect source gate integration")
	}
	opts, err := goredis.ParseURL(cfg.URL)
	require.NoError(t, err)
	a, b := goredis.NewClient(opts), goredis.NewClient(opts)
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	keys := sourceGateKeys("test:" + uuid.NewString())
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		require.NoError(t, a.Del(cleanup, keys...).Err())
	})

	try := func(client *goredis.Client, execution string, ttl, spacing time.Duration) bool {
		t.Helper()
		ok, err := tryCollectSourceSlot(ctx, client, keys, execution, 1, ttl, spacing)
		require.NoError(t, err)
		return ok
	}
	require.True(t, try(a, "first", time.Minute, time.Minute))
	require.NoError(t, a.Del(ctx, keys[1]).Err())
	require.False(t, try(b, "second", time.Minute, time.Millisecond), "both clients see the in-flight limit")
	require.NoError(t, a.ZRem(ctx, keys[0], "first").Err())
	require.True(t, try(a, "paced", time.Minute, time.Minute))
	require.NoError(t, a.ZRem(ctx, keys[0], "paced").Err())
	require.False(t, try(b, "second", time.Minute, time.Millisecond), "the spacing survives a completed request")

	require.NoError(t, a.Del(ctx, keys[1]).Err())
	require.True(t, try(b, "second", time.Minute, time.Millisecond))
	require.NoError(t, a.ZRem(ctx, keys[0], "first").Err())
	require.Equal(t, int64(1), a.ZCard(ctx, keys[0]).Val(), "a stale release must not free a different execution")
	require.NoError(t, b.ZAdd(ctx, keys[0], goredis.Z{Member: "second", Score: 1}).Err())
	require.NoError(t, a.Del(ctx, keys[1]).Err())
	require.True(t, try(a, "third", time.Minute, time.Millisecond), "a dead worker's expired slot is reclaimed")
	require.Equal(t, []string{"third"}, b.ZRange(ctx, keys[0], 0, -1).Val())

	// Simultaneous contenders must share the same pacing window even when
	// spare in-flight slots exist. Use only this test's unique Redis keys.
	require.NoError(t, a.Del(ctx, keys...).Err())
	type admission struct {
		accepted bool
		err      error
	}
	results := make(chan admission, 2)
	start := make(chan struct{})
	for _, client := range []*goredis.Client{a, b} {
		go func(c *goredis.Client) {
			<-start
			ok, err := tryCollectSourceSlot(ctx, c, keys, uuid.NewString(), 2, time.Minute, time.Minute)
			results <- admission{ok, err}
		}(client)
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.accepted, second.accepted)
	require.Equal(t, int64(1), a.ZCard(ctx, keys[0]).Val())

}
