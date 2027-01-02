package inventory

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/idempotency"
)

const errInventoryDeductInProgress = "INVENTORY_DEDUCT_IN_PROGRESS"

type deductAcquire struct {
	RecordID uuid.UUID
	Owner    string
	Key      string
}

// deductCompletion records the immutable change to commit with the order line.
type deductCompletion struct {
	Job   *deductAcquire
	LogID uuid.UUID
}

func deductRequestHash(orderID, orderItemID, skuID uuid.UUID, qty int, reason string) string {
	payload, _ := json.Marshal(map[string]any{
		"orderId":     orderID.String(),
		"orderItemId": orderItemID.String(),
		"skuId":       skuID.String(),
		"qty":         qty,
		"reason":      reason,
	})
	return idempotency.HashRequest(payload)
}

func deductOwner(opts OrderInventoryOptions) string {
	if opts.CreatedBy != nil && *opts.CreatedBy != uuid.Nil {
		return opts.CreatedBy.String()
	}
	return "inventory-deduct"
}

func (s *Service) acquireDeductLine(ctx context.Context, orderID uuid.UUID, orderItemID, skuID uuid.UUID, qty int, reason string, opts OrderInventoryOptions) (*deductAcquire, *idempotency.AcquireResult, error) {
	if s == nil || s.Idempotency == nil {
		return nil, nil, nil
	}
	key := idempotency.InventoryDeduct(orderID.String(), orderItemID.String(), skuID.String())
	owner := deductOwner(opts)
	hash := deductRequestHash(orderID, orderItemID, skuID, qty, reason)
	res, err := s.Idempotency.Acquire(ctx, idempotency.ScopeInventory, key, hash, owner, idempotency.DefaultLease)
	decision, rec, _ := idempotency.Classify(res, err)
	switch decision {
	case idempotency.DecisionAlreadySucceeded, idempotency.DecisionRetryAllowed:
		// Acquire reports an existing success via OpError, so res can be nil.
		// Expiry alone does not grant a lease or invalidate a committed deduction.
		if rec == nil || rec.Status != idempotency.StatusSucceeded {
			return nil, nil, fmt.Errorf("%w: deduction claim unavailable", ErrOrderInventoryState)
		}
		return nil, &idempotency.AcquireResult{Replay: true, Record: rec, ResourceID: rec.ResourceID}, nil
	case idempotency.DecisionInProgress:
		return nil, res, fmt.Errorf("%s", errInventoryDeductInProgress)
	case idempotency.DecisionKeyConflict, idempotency.DecisionPermanentFailure:
		if rec == nil && err != nil {
			return nil, nil, err
		}
		return nil, res, fmt.Errorf("INVENTORY_DEDUCT_KEY_CONFLICT")
	case idempotency.DecisionAcquired:
		if rec == nil && res != nil {
			rec = res.Record
		}
		if rec == nil {
			return nil, res, fmt.Errorf("idempotency: missing record")
		}
		return &deductAcquire{RecordID: rec.ID, Owner: owner, Key: key}, res, nil
	default:
		return nil, res, err
	}
}

func (s *Service) completeDeductLine(ctx context.Context, job *deductAcquire, chgID uuid.UUID) error {
	if s == nil || s.Idempotency == nil || job == nil {
		return nil
	}
	summary, _ := json.Marshal(map[string]string{"changeLogId": chgID.String()})
	return s.Idempotency.Complete(ctx, job.RecordID, job.Owner, idempotency.CompleteResult{
		ResponseCode:    "INVENTORY_DEDUCT_SUCCESS",
		ResponseSummary: string(summary),
		ResourceType:    "inventory_change_log",
		ResourceID:      chgID.String(),
	})
}
