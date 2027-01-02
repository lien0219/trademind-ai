package shopee

import (
	"testing"

	"github.com/stretchr/testify/require"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
)

func TestInventoryRequiresSingleMatchingModel(t *testing.T) {
	ok := []any{map[string]any{"model_id": 2, "stock": 4}}
	require.NoError(t, confirmStockUpdate(map[string]any{"success_list": ok}, 200, 1, 2, 4))
	numeric := map[string]any{"success_list": []any{map[string]any{"model_id": float64(9876543210)}}}
	require.NoError(t, confirmStockUpdate(numeric, 200, 1, 9876543210, 4))
	rounded := map[string]any{"success_list": []any{map[string]any{"model_id": float64(1 << 53)}}}
	require.ErrorIs(t, confirmStockUpdate(rounded, 200, 1, 1<<53, 4), platformp.ErrInventoryUnconfirmed)
	for _, response := range []map[string]any{
		nil, {}, {"success_list": ok, "failure_list": ok}, {"failure_list": []any{map[string]any{}}},
		{"success_list": []any{map[string]any{"model_id": 1}}}, {"success_list": ok, "item_id": 3},
	} {
		require.ErrorIs(t, confirmStockUpdate(response, 200, 1, 2, 4), platformp.ErrInventoryUnconfirmed)
	}
}
