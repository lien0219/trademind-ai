package cashflow

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

func (s *Service) read(ctx context.Context, tx *gorm.DB, a Scope, q Query, now time.Time) ([]cashplan.Document, error) {
	f := cashplan.Filter{Tenant: a.Tenant, AsOf: now, Stores: a.Stores, Platform: q.Platform, Currency: q.Currency, Shop: q.Shop, Supplier: q.Supplier, Warehouse: q.Warehouse, Suppliers: a.Suppliers, Warehouses: a.Warehouses}
	var docs []cashplan.Document
	events := 0
	for _, src := range []struct {
		side    string
		enabled bool
		load    Provider
	}{{"in", a.Incoming, s.Receipts}, {"out", a.Outgoing, s.Payments}} {
		if !src.enabled {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if src.load == nil {
			return nil, errConflict
		}
		batch, err := src.load(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		// IDs are unique within their source ledger, not across ledgers.
		seen := make(map[uuid.UUID]bool, len(batch))
		movements := make(map[uuid.UUID]bool)
		references := make(map[string]bool)
		for _, d := range batch {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			events += len(d.Movements)
			if events > cashplan.MaxMovements {
				return nil, cashplan.ErrLimit
			}
			if d.Direction != src.side || d.ID == uuid.Nil || seen[d.ID] || !currencyPattern.MatchString(d.Currency) || q.Currency != "" && d.Currency != q.Currency || !consistent(d) {
				return nil, errConflict
			}
			seen[d.ID] = true
			for _, m := range d.Movements {
				if m.ID == uuid.Nil || movements[m.ID] || m.Actor == uuid.Nil || strings.TrimSpace(m.Reference) == "" || m.CreatedAt.IsZero() || m.CreatedAt.After(now) || !cashplan.ValidOccurrence(m.OccurredOn, true, m.CreatedAt) {
					return nil, errConflict
				}
				// The original and its correction share the ledger's unique
				// reference namespace. A reversal can occur only once.
				for _, ref := range []string{m.Reference, m.Reversal} {
					if ref == "" {
						continue
					}
					if strings.TrimSpace(ref) == "" || references[ref] {
						return nil, errConflict
					}
					references[ref] = true
				}
				movements[m.ID] = true
			}
		}
		docs = append(docs, batch...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return docs, nil
}

// Acquire the PostgreSQL snapshot before fixing the common UTC cutoff.
const snapshotTimeout = 20 * time.Second

func (s *Service) transaction(ctx context.Context, write bool, fn func(context.Context, *gorm.DB, time.Time) error) error {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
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
	switch d.State {
	case "blocked", "review", "unconfirmed", "settled", "credit", "open", "overdue", "due_today", "pending", "partial", "excess":
	default:
		return false
	}
	excluded := d.State == "blocked" || d.State == "review" || d.State == "unconfirmed"
	if excluded != (d.Due == "") || d.Confirmed < 0 || d.Adjusted < 0 || d.Open < 0 || d.Excess < 0 || d.Paid < 0 {
		return false
	}
	if excluded {
		if d.Confirmed != 0 || d.Paid != 0 || d.Open != 0 || d.Excess != 0 || d.Adjusted != 0 {
			return false
		}
	} else if date, err := time.Parse(time.DateOnly, d.Due); err != nil || date.Year() < 1900 {
		return false
	}
	// Both operands are non-negative, so neither subtraction can overflow.
	if d.Open != max(d.Confirmed-d.Paid, 0) || d.Excess != max(d.Paid-d.Confirmed, 0) {
		return false
	}
	switch d.State {
	case "settled":
		if d.Open != 0 || d.Excess != 0 {
			return false
		}
	case "credit", "excess":
		if d.Excess == 0 {
			return false
		}
	case "open", "overdue", "due_today", "pending", "partial":
		if d.Open == 0 {
			return false
		}
	}
	if d.Paid < d.Opening || d.Opening < 0 {
		return false
	}
	remaining := d.Paid - d.Opening
	for _, m := range d.Movements {
		if m.Amount <= 0 {
			return false
		}
		if m.Reversal != "" {
			continue
		}
		if m.Amount > remaining {
			return false
		}
		remaining -= m.Amount
	}
	return remaining == 0
}
