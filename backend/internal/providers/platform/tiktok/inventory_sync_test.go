package tiktok

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInventoryRejectsMismatchedWarehouseAndPartialResponse(t *testing.T) {
	stock := map[string]any{"quantity": 3, "warehouse_id": "west"}
	line := map[string]any{"id": "sku", "inventory": []any{stock}}
	root := map[string]any{"code": 0, "data": map[string]any{"skus": []any{line}}}
	check := func() bool { return confirmedInventory(root, 200, "product", "sku", "west", 3) }
	require.True(t, check())
	stock["warehouse_id"] = "east"
	require.False(t, check())
	stock["warehouse_id"] = "west"
	root["errors"] = []any{"failed"}
	require.False(t, check())
}
