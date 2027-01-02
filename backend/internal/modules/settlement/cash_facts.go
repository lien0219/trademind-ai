package settlement

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

// ReceiptFacts runs inside the caller's transaction. Never filter settlement
// dates or individual entries before verifying the complete group.
func ReceiptFacts(ctx context.Context, tx *gorm.DB, f cashplan.Filter) ([]cashplan.Document, error) {
	if f.Tenant <= 0 || f.AsOf.IsZero() {
		return nil, ErrInvalidInput
	}
	scope := Scope{RestrictStoreScope: f.Stores != nil, AllowedShopIDs: f.Stores}
	query := ListQuery{Currency: f.Currency, Platform: f.Platform}
	if f.Shop != uuid.Nil {
		query.ShopID = &f.Shop
	}
	groups, n, err := (repository{db: tx}).listGroups(ctx, f.Tenant, scope, query, 0, MaxExportRows+1)
	if err != nil {
		return nil, err
	}
	if n > MaxExportRows {
		return nil, cashplan.ErrLimit
	}
	if int64(len(groups)) != n {
		return nil, ErrConflict
	}
	docs := make([]cashplan.Document, 0, n)
	events := 0
	for i := 0; i < len(groups); i += 200 {
		rows, err := readReceivables(ctx, tx, f.Tenant, groups[i:min(i+200, len(groups))], f.AsOf, false)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			doc := receiptDocument(r)
			events += len(doc.Movements)
			if events > cashplan.MaxMovements {
				return nil, cashplan.ErrLimit
			}
			docs = append(docs, doc)
		}
	}
	return docs, nil
}

func receiptDocument(r Receivable) cashplan.Document {
	d := cashplan.Document{ID: r.ID, Number: r.OrderNo, Direction: "in", Currency: r.Currency, State: r.State, Version: r.Version, Platform: r.Platform, PartyID: r.ShopID.String(), Party: r.ShopName}
	if r.Net == nil {
		return d
	}
	d.First = r.FirstSettledAt.UTC().Format(time.DateOnly)
	d.Last = r.LastSettledAt.UTC().Format(time.DateOnly)
	d.Due = r.DueDate
	d.Confirmed, d.Paid, d.Open, d.Excess, d.Opening, d.Adjusted = *r.Net, *r.Received, *r.Outstanding, *r.Excess, *r.Opening, *r.Refund
	reversed := map[uuid.UUID]string{}
	for _, e := range r.Entries {
		if e.Reverses != nil {
			reversed[*e.Reverses] = e.Reference
		}
	}
	for _, e := range r.Entries {
		if e.Kind == "receipt" {
			d.Movements = append(d.Movements, cashplan.Movement{ID: e.ID, Actor: e.ActorID, Reference: e.Reference, Amount: e.AmountMinor, CreatedAt: e.CreatedAt, OccurredOn: e.OccurredOn, Reversal: reversed[e.ID]})
		}
	}
	return d
}
