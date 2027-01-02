package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// SyncInventoryRequest is passed to adapters (never log Auth secrets).
type SyncInventoryRequest struct {
	ShopID            uuid.UUID
	Platform          string
	Auth              TestConnectionRequest
	PublicationID     uuid.UUID
	PublicationSKUID  uuid.UUID
	ExternalProductID string
	ExternalSKUID     string
	SKUCode           string
	Stock             int
	Options           map[string]any
}

// SyncInventoryResult is persisted as trimmed output (no tokens).
type SyncInventoryResult struct {
	ExternalProductID string
	ExternalSKUID     string
	Stock             int
	Status            string
	RawSummary        map[string]any
}

// InventorySyncProvider applies one stock snapshot to one platform listing SKU.
type InventorySyncProvider interface {
	SyncInventory(ctx context.Context, req SyncInventoryRequest) (*SyncInventoryResult, error)
}

// AsInventorySync performs a narrowed type assertion without requiring Provider embedding.
func AsInventorySync(p Provider) (InventorySyncProvider, bool) {
	if p == nil {
		return nil, false
	}
	ip, ok := p.(InventorySyncProvider)
	return ip, ok
}

// InventorySyncImplementationStatus is rollout granularity for capability inventory_sync on /platform/providers.
func InventorySyncImplementationStatus(p Provider) string {
	if p == nil {
		return StatusDisabled
	}
	switch strings.TrimSpace(strings.ToLower(p.Platform())) {
	case "mock":
		return StatusAvailable
	case "manual":
		return StatusDisabled
	case "tiktok", "shopee", "lazada", "amazon", "douyin_shop":
		return StatusBeta
	default:
		st := p.Status()
		if st == StatusPlanned || st == StatusDisabled {
			return st
		}
		if !HasCapability(p, CapInventorySync) {
			return StatusDisabled
		}
		return StatusPlanned
	}
}

// IsInventorySyncRunnable is true only when enqueue / worker path may call the provider safely (not planned-only placeholders).
func IsInventorySyncRunnable(p Provider) bool {
	switch InventorySyncImplementationStatus(p) {
	case StatusAvailable, StatusBeta:
		return true
	default:
		return false
	}
}

// Only adapters know whether a stock write reached the transport. Preserve the
// original cause for errors.Is/As, without forwarding signed URLs or bodies.
type inventoryFailure struct {
	cause   error
	sent    bool
	unknown bool
}

func (e *inventoryFailure) Error() string {
	if e.unknown {
		return ErrInventoryUnconfirmed.Error()
	}
	if e.sent {
		return "inventory write rejected"
	}
	return "inventory write not sent"
}
func (e *inventoryFailure) Is(target error) bool {
	return e.unknown && target == ErrInventoryUnconfirmed
}

func (e *inventoryFailure) Unwrap() error { return e.cause }

func InventoryNotSent(err error) error {
	return &inventoryFailure{cause: err}
}

func InventoryRejected(err error) error {
	return &inventoryFailure{cause: err, sent: true}
}

func InventoryFailureKnown(err error) (notSent, known bool) {
	if errors.Is(err, ErrInventoryUnconfirmed) {
		return false, false
	}
	var failure *inventoryFailure
	if errors.As(err, &failure) {
		return !failure.sent, true
	}
	return false, errors.Is(err, ErrPlatformInventorySyncPermissionDenied) ||
		errors.Is(err, ErrManualInventorySyncUnsupported) || errors.Is(err, ErrInventorySyncNotImplemented)
}

var ErrInventoryUnconfirmed = errors.New("platform inventory response unconfirmed")

// Once the write has been attempted, only definitive refusals and proven
// pre-connect errors can be safely treated as ordinary failures.
func InventoryHTTPFailure(status int, err error) error {
	if errors.Is(err, ErrInventoryUnconfirmed) {
		return err
	}
	if _, known := InventoryFailureKnown(err); known && status == 0 {
		return err
	}
	switch status {
	case 401, 403:
		return InventoryRejected(errors.Join(ErrPlatformInventorySyncPermissionDenied, err))
	case 400, 404, 405, 422, 429:
		return InventoryRejected(err)
	case 0:
		var op *net.OpError
		var u *url.Error
		if errors.As(err, &op) && op.Op == "dial" || errors.As(err, &u) && u.Op == "parse" {
			return InventoryNotSent(err)
		}
	}
	return &inventoryFailure{cause: err, unknown: true}
}

// A successful envelope cannot override contradictory item-level evidence.
func InventoryEchoMatches(data map[string]any, expected map[string]string) bool {
	if data == nil {
		return false
	}
	if v, exists := data["success"]; exists && v != true {
		return false
	}
	if v, exists := data["status"]; exists && !strings.EqualFold(fmt.Sprint(v), "success") {
		return false
	}
	for _, key := range []string{"errors", "failed_items", "failure_list", "partial_errors"} {
		if v := data[key]; v != nil {
			if list, ok := v.([]any); !ok || len(list) != 0 {
				return false
			}
		}
	}
	for key, want := range expected {
		value, ok := data[key]
		if !ok {
			continue
		}
		// encoding/json decodes numeric IDs as float64. Format only safe
		// integers as decimal and never confirm a rounded identifier.
		if number, numeric := value.(float64); numeric {
			if number < 0 || number >= 1<<53 || strconv.FormatFloat(number, 'f', -1, 64) != want {
				return false
			}
		} else if value == nil || strings.TrimSpace(fmt.Sprint(value)) != want {
			return false
		}
	}
	return true
}
