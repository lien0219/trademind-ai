package cashflow

import (
	"context"
	"database/sql"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

func (s *Service) read(ctx context.Context, tx *gorm.DB, a Scope, q Query, now time.Time) ([]cashplan.Document, error) {
	f := cashplan.Filter{Tenant: a.Tenant, AsOf: now, Stores: a.Stores, Platform: q.Platform, Currency: q.Currency, Shop: q.Shop, Supplier: q.Supplier, Warehouse: q.Warehouse, Suppliers: a.Suppliers, Warehouses: a.Warehouses}
	var docs []cashplan.Document
	for _, src := range []struct {
		enabled bool
		load    Provider
	}{{a.Incoming, s.Receipts}, {a.Outgoing, s.Payments}} {
		if !src.enabled {
			continue
		}
		if src.load == nil {
			return nil, errConflict
		}
		batch, err := src.load(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		for _, d := range batch {
			if !consistent(d) {
				return nil, errConflict
			}
		}
		docs = append(docs, batch...)
	}
	events := 0
	for _, d := range docs {
		events += len(d.Movements)
		if events > 100000 {
			return nil, cashplan.ErrLimit
		}
		if !currencyPattern.MatchString(d.Currency) || q.Currency != "" && d.Currency != q.Currency {
			return nil, errConflict
		}
	}
	return docs, nil
}

// Acquire the PostgreSQL snapshot before fixing the common UTC cutoff.
func (s *Service) transaction(ctx context.Context, write bool, fn func(context.Context, *gorm.DB, time.Time) error) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var now time.Time
		if err := tx.Raw("SELECT statement_timestamp()").Scan(&now).Error; err != nil {
			return err
		}
		return fn(ctx, tx, now.UTC())
	}, &sql.TxOptions{ReadOnly: !write, Isolation: sql.LevelRepeatableRead})
}

// Check the projection against the ledger's replay result before publishing
// either side. This does not recompute principal, refunds or reversal rules.
func consistent(d cashplan.Document) bool {
	if d.Direction != "in" && d.Direction != "out" {
		return false
	}
	if d.Due == "" && d.State != "blocked" && d.State != "review" && d.State != "unconfirmed" {
		return false
	}
	if d.Paid < d.Opening || d.Opening < 0 {
		return false
	}
	remaining := d.Paid - d.Opening
	for _, m := range d.Movements {
		if m.Reversal != "" {
			continue
		}
		if m.Amount <= 0 || m.Amount > remaining {
			return false
		}
		remaining -= m.Amount
	}
	return remaining == 0
}
