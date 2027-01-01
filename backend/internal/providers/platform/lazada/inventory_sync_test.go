package lazada

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInventoryQuantityCannotConfirmPartialOrContradictoryResults(t *testing.T) {
	line := map[string]any{"seller_sku": "sku", "quantity": 0, "warehouse_id": "east"}
	data := map[string]any{"skus": []any{line}}
	root := map[string]any{"code": "0", "data": data}
	check := func(status int) bool { return confirmedQuantity(root, status, "p", "sku", "east", 0) }
	require.True(t, check(200))
	require.False(t, check(202))
	for key, value := range map[string]any{"quantity": 1, "warehouse_id": "west", "item_id": "other", "seller_sku": nil, "status": "accepted"} {
		original, existed := line[key]
		line[key] = value
		require.False(t, check(200), key)
		if existed {
			line[key] = original
		} else {
			delete(line, key)
		}
	}
	data["skus"] = []any{line, line}
	require.False(t, check(200))
}
