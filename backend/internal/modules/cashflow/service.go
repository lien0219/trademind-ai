package cashflow

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

type Provider func(context.Context, *gorm.DB, cashplan.Filter) ([]cashplan.Document, error)
type Service struct {
	DB                 *gorm.DB
	Receipts, Payments Provider
}
type Scope struct {
	Tenant                                          int64
	Actor                                           uuid.UUID
	Stores                                          []uuid.UUID
	Incoming, Outgoing, Suppliers, Warehouses, Save bool
}

var (
	errInvalid      = errors.New("invalid cash flow query")
	errForbidden    = errors.New("cash flow scope denied")
	errConflict     = errors.New("cash flow evidence changed")
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	platformPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

func (a Scope) selectSources(q Query) (Scope, error) {
	ar := q.Shop != uuid.Nil || q.Platform != "" || q.Direction == "in"
	ap := q.Supplier != uuid.Nil || q.Warehouse != uuid.Nil || q.Direction == "out"
	if ar && ap {
		return Scope{}, errInvalid
	}
	if a.Tenant <= 0 || (q.Supplier != uuid.Nil && !a.Suppliers) || (q.Warehouse != uuid.Nil && !a.Warehouses) {
		return Scope{}, errForbidden
	}
	if ar {
		a.Outgoing = false
	}
	if ap {
		a.Incoming = false
	}
	if a.Stores != nil {
		if len(a.Stores) == 0 {
			return Scope{}, errForbidden
		}
		if q.Shop != uuid.Nil && !slices.Contains(a.Stores, q.Shop) {
			return Scope{}, errForbidden
		}
		a.Outgoing = false
	}
	if !a.Incoming && !a.Outgoing {
		return Scope{}, errForbidden
	}
	return a, nil
}
func (q Query) valid(now time.Time) bool {
	start, e1 := time.Parse(time.DateOnly, q.Start)
	end, e2 := time.Parse(time.DateOnly, q.End)
	if e1 != nil || e2 != nil || start.Year() < 1900 || end.After(now) || start.After(end) || days(q.End, q.Start) > 365 || q.Page < 1 || q.Page > 1000000 || q.Size < 1 || q.Size > 100 {
		return false
	}
	if q.Platform != "" && !platformPattern.MatchString(q.Platform) || q.Currency != "" && !currencyPattern.MatchString(q.Currency) {
		return false
	}
	if q.Group != "" && q.Group != "party" {
		return false
	}
	switch q.View {
	case "summary", "overview", "entries", "missing", "reversed", "documents", "overdue", "long", "dueToday", "due7", "due30", "excess", "open", "largest", "excluded":
	default:
		return false
	}
	return (q.Basis == "actual" || q.Basis == "registered") && (q.Interval == "day" || q.Interval == "week" || q.Interval == "month") && (q.Direction == "" || q.Direction == "in" || q.Direction == "out")
}
func (s *Service) Overview(ctx context.Context, a Scope, q Query) (*Report, error) {
	a, err := a.selectSources(q)
	if err != nil {
		return nil, err
	}
	// Release the repeatable-read connection before CPU-only analysis.
	// Keep the same database clock and total deadline for both phases.
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	var docs []cashplan.Document
	var asOf time.Time
	err = s.transaction(ctx, false, func(ctx context.Context, tx *gorm.DB, now time.Time) error {
		if !q.valid(now) {
			return errInvalid
		}
		asOf = now
		var readErr error
		docs, readErr = s.read(ctx, tx, a, q, now)
		return readErr
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return analyze(ctx, a, q, asOf, docs)
}

func describe(d cashplan.Document) Detail {
	r := Detail{Dimension: Dimension{Direction: d.Direction, Currency: d.Currency, Platform: d.Platform, Party: d.Party, PartyID: d.PartyID, Warehouse: d.Warehouse, WarehouseID: d.WarehouseID}, ID: d.ID, Number: d.Number, State: d.State, First: d.First, Last: d.Last, Due: d.Due}
	if d.Due != "" {
		r.CreditSince = d.CreditSince
		r.Open = units(d, d.Open)
		r.Excess = units(d, d.Excess)
		r.Confirmed = units(d, d.Confirmed)
		r.Adjusted = units(d, d.Adjusted)
	}
	return r
}
func documentMatch(d cashplan.Document, view, today string) bool {
	switch view {
	case "documents":
		return true
	case "excluded":
		return d.Due == ""
	case "open", "largest":
		return d.Open > 0
	case "excess":
		return d.Excess > 0
	case "overdue":
		return d.Open > 0 && d.Due < today
	case "long":
		return d.Open > 0 && days(today, d.Due) > 90
	case "dueToday":
		return d.Open > 0 && d.Due == today
	case "due7":
		return d.Open > 0 && d.Due >= today && d.Due <= plus(today, 7)
	case "due30":
		return d.Open > 0 && d.Due >= today && d.Due <= plus(today, 30)
	}
	return false
}
func analyze(ctx context.Context, a Scope, q Query, now time.Time, docs []cashplan.Document) (*Report, error) {
	out := &Report{AsOf: now, Start: q.Start, End: q.End, Basis: q.Basis, Enterprise: a.Incoming && a.Outgoing && a.Stores == nil, Currencies: []*Summary{}, Groups: []*Group{}, Rows: []Detail{}}
	currencies := map[string]*Summary{}
	groups := map[Dimension]*Group{}
	today := now.Format(time.DateOnly)
	previous := plus(q.Start, -days(q.End, q.Start)-1)
	for _, d := range docs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s := currencies[d.Currency]
		if s == nil {
			s = &Summary{Currency: d.Currency, Scale: scale(d.Currency), Trend: []*Point{}, points: map[string]*Point{}}
			if a.Incoming {
				st := initStats()
				s.Incoming = &st
			}
			if a.Outgoing {
				st := initStats()
				s.Outgoing = &st
			}
			currencies[d.Currency] = s
			out.Currencies = append(out.Currencies, s)
		}
		st := s.Incoming
		if d.Direction == "out" {
			st = s.Outgoing
		}
		if st == nil {
			return nil, errConflict
		}
		// The summary still verifies every movement, but never emits rows,
		// groups or a trend. Only the due date is needed for cycle stats.
		base := Detail{Due: d.Due}
		var g *Group
		if q.View != "summary" {
			base = describe(d)
			key := base.Dimension
			if q.Group == "party" {
				if d.Direction == "in" {
					key.Party = ""
					key.PartyID = ""
				} else {
					key.Warehouse = ""
					key.WarehouseID = ""
				}
			}
			g = groups[key]
			if g == nil {
				g = &Group{Dimension: key, Stats: initStats()}
				groups[key] = g
				out.Groups = append(out.Groups, g)
			}
			g.balance(d, today)
		}
		st.balance(d, today)
		if documentMatch(d, q.View, today) {
			base.date = base.Due
			out.Rows = append(out.Rows, base)
		}
		last := ""
		unknown := false
		for _, m := range d.Movements {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if m.Reversal != "" && q.View != "reversed" {
				continue
			}
			r := base
			r.Amount = units(d, m.Amount)
			r.OccurredOn = m.OccurredOn
			r.Cycle = cycle(d, m)
			r.date = m.OccurredOn
			if q.Basis == "registered" {
				r.date = m.CreatedAt.UTC().Format(time.DateOnly)
			}
			inRange := r.date >= q.Start && r.date <= q.End
			if q.View == "missing" && m.OccurredOn == "" || inRange && (q.View == "entries" || q.View == "reversed") {
				r.EntryID = m.ID.String()
				r.Reference = m.Reference
				r.Actor = m.Actor.String()
				r.Reversal = m.Reversal
				r.CreatedAt = m.CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
			}
			if m.Reversal != "" {
				if q.View == "reversed" && inRange {
					out.Rows = append(out.Rows, r)
				}
				continue
			}
			if d.Due == "" {
				return nil, errConflict
			}
			if m.OccurredOn == "" {
				unknown = true
				if q.View == "missing" {
					out.Rows = append(out.Rows, r)
				}
			}
			last = max(last, m.OccurredOn)
			st.movement(r, q, previous)
			if g != nil {
				g.movement(r, q, previous)
			}
			if !inRange {
				continue
			}
			if q.View == "entries" {
				out.Rows = append(out.Rows, r)
			}
			if q.View != "summary" {
				p := s.point(bucket(r.date, q.Interval))
				if d.Direction == "in" {
					add(&p.In, r.Amount)
				} else {
					add(&p.Out, r.Amount)
				}
			}
		}
		if d.Due != "" {
			st.close(d, last, unknown)
			if g != nil {
				g.close(d, last, unknown)
			}
		}
	}
	for _, s := range out.Currencies {
		s.finish(q)
	}
	sort.Slice(out.Currencies, func(i, j int) bool { return out.Currencies[i].Currency < out.Currencies[j].Currency })
	sort.Slice(out.Rows, func(i, j int) bool {
		x, y := out.Rows[i], out.Rows[j]
		if q.View == "largest" {
			if x.Currency != y.Currency {
				return x.Currency < y.Currency
			}
			if x.Open != y.Open {
				return integer(x.Open).Cmp(integer(y.Open)) > 0
			}
		}
		if x.date != y.date {
			if q.View == "due7" || q.View == "due30" || q.View == "overdue" || q.View == "long" {
				return x.date < y.date
			}
			return x.date > y.date
		}
		if x.CreatedAt != y.CreatedAt {
			return x.CreatedAt > y.CreatedAt
		}
		if x.Direction != y.Direction {
			return x.Direction < y.Direction
		}
		if x.ID != y.ID {
			return x.ID.String() < y.ID.String()
		}
		return x.EntryID < y.EntryID
	})
	out.Total = len(out.Rows)
	start := min(out.Total, (q.Page-1)*q.Size)
	out.Rows = out.Rows[start:min(start+q.Size, out.Total)]
	return out, nil
}
