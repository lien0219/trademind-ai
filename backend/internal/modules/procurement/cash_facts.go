package procurement

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

func PaymentFacts(ctx context.Context, tx *gorm.DB, f cashplan.Filter) ([]cashplan.Document, error) {
	if f.Tenant <= 0 || f.AsOf.IsZero() {
		return nil, ErrInvalidInput
	}
	q := PayableRegisterQuery{SupplierID: f.Supplier, WarehouseID: f.Warehouse, WarehouseNames: f.Warehouses}
	var docs []cashplan.Document
	events := 0
	err := walkRegister(tx.WithContext(ctx), f.Tenant, q, nil, f.AsOf, f.Currency, func(r Payable, po PurchaseOrder, vendor, warehouse string, _ map[uuid.UUID]registerProduct) error {
		d := paymentDocument(r)
		if f.Suppliers {
			d.PartyID, d.Party = r.SupplierID.String(), vendor
		}
		if f.Warehouses {
			d.WarehouseID, d.Warehouse = po.WarehouseID.String(), warehouse
		}
		events += len(d.Movements)
		if events > cashplan.MaxMovements {
			return cashplan.ErrLimit
		}
		docs = append(docs, d)
		return nil
	})
	if errors.Is(err, errRegisterLimit) {
		return nil, cashplan.ErrLimit
	}
	return docs, err
}

func paymentDocument(r Payable) cashplan.Document {
	d := cashplan.Document{ID: r.PurchaseOrderID, Number: r.PurchaseOrderNo, Direction: "out", Currency: r.Currency, State: r.Status, Version: r.Version}
	if r.Paid != nil {
		d.First = r.Receipts[0].At.UTC().Format(time.DateOnly)
		d.Last = r.Receipts[len(r.Receipts)-1].At.UTC().Format(time.DateOnly)
		d.Due = r.DueDate
		// Earliest defensible observation of the current residual credit. The
		// opening has no payment date; never backdate it before confirmation.
		if *r.Credit > 0 {
			observed := r.active[len(r.active)-1].CreatedAt.UTC()
			returns := append([]PayableSource(nil), r.Returns...)
			sort.Slice(returns, func(i, j int) bool { return returns[i].At.Before(returns[j].At) })
			principal := *r.Received
			for _, credit := range returns {
				principal -= credit.Amount
				if principal < *r.Paid {
					if credit.At.After(observed) {
						observed = credit.At
					}
					d.CreditSince = observed.Format(time.DateOnly)
					break
				}
			}
		}
		d.Confirmed, d.Paid, d.Open, d.Excess, d.Opening, d.Adjusted = *r.Received-*r.Returned, *r.Paid, *r.Outstanding, *r.Credit, r.active[0].AmountMinor, *r.Returned
	}
	reversed := map[uuid.UUID]string{}
	for _, e := range r.Entries {
		if e.Reverses != nil {
			reversed[*e.Reverses] = e.Reference
		}
	}
	for _, e := range r.Entries {
		if e.Kind == payablePayment {
			d.Movements = append(d.Movements, cashplan.Movement{ID: e.ID, Actor: e.ActorID, Reference: e.Reference, Amount: e.AmountMinor, CreatedAt: e.CreatedAt, OccurredOn: e.OccurredOn, Reversal: reversed[e.ID]})
		}
	}
	return d
}
