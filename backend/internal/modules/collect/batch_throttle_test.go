package collect

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCollectSourceSlotExceedsBoundedCollectorRequest(t *testing.T) {
	svc := &Service{CollectorTimeoutSeconds: 5_000}
	for _, source := range []string{"1688", "taobao_tmall", "custom"} {
		timeout := svc.collectorHTTPTimeoutForTask(t.Context(), &CollectTask{Source: source}, map[string]any{"gotoTimeoutMs": 600_000})
		require.Equal(t, maxCollectorHTTPTimeout, timeout)
		require.GreaterOrEqual(t, collectSourceSlotTTL-timeout, time.Minute)
	}
}

func TestCollectSourceGateCanonicalizesAliasesAndPacesSingleOnlySources(t *testing.T) {
	require.Equal(t, sourceGateKeys("pdd"), sourceGateKeys("pinduoduo"))
	require.Equal(t, sourceGateKeys("taobao"), sourceGateKeys("taobao_tmall"))
	require.NotEqual(t, sourceGateKeys("1688"), sourceGateKeys("custom"))
	slots, spacing := collectSourceBudget(BatchSourcePolicy{})
	require.Equal(t, 1, slots)
	require.Equal(t, time.Second, spacing)
	slots, spacing = collectSourceBudget(BatchSourcePolicy{Concurrency: 2, DelayMinMs: 3500})
	require.Equal(t, 2, slots)
	require.Equal(t, 3500*time.Millisecond, spacing)
}

func TestCollectSourceSlotFailsClosedWithoutRedis(t *testing.T) {
	_, err := (&Service{}).acquireCollectSourceSlot(t.Context(), "1688", BatchSourcePolicy{})
	if !errors.Is(err, ErrRedisQueueUnavailable) {
		t.Fatalf("missing Redis error=%v, want ErrRedisQueueUnavailable", err)
	}
}
