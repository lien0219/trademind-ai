package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInventoryWriteOutcomePreservesCauseWithoutSignedURL(t *testing.T) {
	for _, status := range []int{0, 200, 202, 408, 500, 503} {
		cause := &url.Error{Op: "Post", URL: "https://example.invalid/?sign=private", Err: context.DeadlineExceeded}
		err := fmt.Errorf("adapter: %w", InventoryHTTPFailure(status, cause))
		require.ErrorIs(t, err, ErrInventoryUnconfirmed)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.NotContains(t, err.Error(), "private")
		_, known := InventoryFailureKnown(err)
		require.False(t, known)
	}
	for _, status := range []int{400, 401, 403, 422, 429} {
		before, known := InventoryFailureKnown(InventoryHTTPFailure(status, errors.New("rejected")))
		require.True(t, known)
		require.False(t, before)
	}
	before, known := InventoryFailureKnown(InventoryHTTPFailure(0, &net.OpError{Op: "dial", Err: errors.New("closed")}))
	require.True(t, before && known)
}
