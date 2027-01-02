package amazon

import (
	"testing"

	"github.com/stretchr/testify/require"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
)

func TestInventorySubmissionDoesNotConfirmStock(t *testing.T) {
	row := &amazonListingPutResponse{SKU: "sku", ASIN: "product", Status: "ACCEPTED", SubmissionID: "receipt", Raw: map[string]any{}}
	for _, status := range []int{200, 202} {
		require.ErrorIs(t, confirmInventoryPatch(status, row, "sku", "product", 4), platformp.ErrInventoryUnconfirmed)
	}
	row.Status = "success"
	require.ErrorIs(t, confirmInventoryPatch(200, row, "other", "product", 4), platformp.ErrInventoryUnconfirmed)
	row.Raw["quantity"] = 3
	require.ErrorIs(t, confirmInventoryPatch(200, row, "sku", "product", 4), platformp.ErrInventoryUnconfirmed)
}
