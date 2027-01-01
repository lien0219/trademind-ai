package cashflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

func sample(side string, opening int64, amounts ...int64) cashplan.Document {
	d := cashplan.Document{ID: uuid.New(), Direction: side, State: "settled", Currency: "CNY", First: "2025-12-29", Last: "2025-12-31", Due: "2026-01-03", Opening: opening, Paid: opening}
	for i, v := range amounts {
		d.Paid += v
		d.Movements = append(d.Movements, cashplan.Movement{ID: uuid.New(), Actor: uuid.New(), Reference: uuid.NewString(), Amount: v, OccurredOn: plus("2026-01-01", i), CreatedAt: mustDate("2026-02-01")})
	}
	d.Confirmed = d.Paid
	return d
}
func TestVerifiedMovementsAndOriginalPeriod(t *testing.T) {
	a := Scope{Tenant: 1, Incoming: true, Outgoing: true}
	q := Query{Start: "2026-01-01", End: "2026-01-31", Interval: "week", Basis: "actual", View: "entries", Size: 2, Page: 1}
	docs := []cashplan.Document{sample("in", 3000, 1000, 500), sample("out", 2000, 600, 200)}
	read := func() *Report {
		r, err := analyze(t.Context(), a, q, mustDate("2026-03-01"), docs)
		require.NoError(t, err)
		return r
	}
	r := read()
	require.Equal(t, 4, r.Total)
	require.Len(t, r.Rows, 2)
	s := r.Currencies[0]
	require.Equal(t, Amounts{"1500", "800", "700"}, s.Current)
	require.Equal(t, "2025-12-29", s.Trend[0].Date)
	require.Equal(t, s.Current, s.Trend[0].Amounts)
	require.Equal(t, "4500", s.Incoming.Paid)
	require.Equal(t, 0, s.Incoming.ClosedSamples)
	require.Equal(t, "5000", s.Incoming.WeightedDays)
	require.Equal(t, "1000", s.Outgoing.WeightedDays)
	q.Page = 2
	next := read()
	require.Equal(t, s.Current, next.Currencies[0].Current)
	require.NotEqual(t, r.Rows[0].EntryID, next.Rows[0].EntryID)
	q.Page = 1
	docs[0].Movements[1].Reversal = "REV-MARCH"
	docs[0].Paid -= 500
	docs[0].Open = 500
	r = read()
	require.Equal(t, 3, r.Total)
	require.Equal(t, Amounts{"1000", "800", "200"}, r.Currencies[0].Current)
	q.View = "reversed"
	r = read()
	require.Equal(t, 1, r.Total)
	require.Equal(t, "REV-MARCH", r.Rows[0].Reversal)
	q.View = "entries"
	docs[0].Movements[0].OccurredOn = ""
	s = read().Currencies[0]
	require.Empty(t, s.Current.In)
	require.Empty(t, s.Current.Net)
	require.Equal(t, 1, s.Incoming.Missing)
	q.View = "missing"
	require.Equal(t, 1, read().Total)
	q.Start, q.End, q.Basis, q.View = "2026-02-01", "2026-02-01", "registered", "entries"
	require.Equal(t, Amounts{"1000", "800", "200"}, read().Currencies[0].Current)
	for _, basis := range []string{"registered", "actual"} {
		q.Basis, q.View = basis, "entries"
		full := read().Currencies[0]
		q.View = "summary"
		summary := read()
		require.Empty(t, summary.Rows)
		require.Empty(t, summary.Groups)
		require.Equal(t, full.Current, summary.Currencies[0].Current)
		require.Equal(t, full.Incoming, summary.Currencies[0].Incoming)
		require.Equal(t, full.Outgoing, summary.Currencies[0].Outgoing)
	}
	q.Basis, q.View = "registered", "entries"
	docs = append(docs, cashplan.Document{Currency: "CNY", Direction: "in", State: "review"}, cashplan.Document{Currency: "CNY", Direction: "out", State: "blocked"})
	require.Empty(t, read().Currencies[0].Current.Net)
}
func TestNativeScalesAndScope(t *testing.T) {
	for code, want := range map[string]string{"JPY": "99", "KRW": "99", "BHD": "-9", "KWD": "-9", "CLF": "-99", "CNY": "0", "USD": "0"} {
		ar, ap := sample("in", 0, 1), sample("out", 0, 1)
		ar.Currency = code
		ap.Currency = code
		require.Equal(t, want, sub(units(ar, 1), units(ap, 1)))
	}
	require.Equal(t, "922337203685477580700", units(cashplan.Document{Direction: "out", Currency: "CLF"}, 9223372036854775807))
	a := Scope{Tenant: 4, Incoming: true, Outgoing: true}
	ar, err := a.selectSources(Query{Platform: "manual"})
	require.NoError(t, err)
	require.False(t, ar.Outgoing)
	_, err = a.selectSources(Query{Shop: uuid.New(), Warehouse: uuid.New()})
	require.ErrorIs(t, err, errInvalid)
	_, err = a.selectSources(Query{Supplier: uuid.New()})
	require.ErrorIs(t, err, errForbidden)
	_, err = scope(0, &adminperm.Principal{Role: adminperm.RoleAdmin})
	require.ErrorIs(t, err, errForbidden)
	_, err = scope(1, &adminperm.Principal{Role: adminperm.RoleAdmin, TenantID: 2})
	require.ErrorIs(t, err, errForbidden)
	restricted, err := scope(1, &adminperm.Principal{TenantID: 1, Role: "r_0123456789abcdef01234567", Permissions: []string{adminperm.PermSettlementView, adminperm.PermReceivableView, adminperm.PermProcurementView, adminperm.PermPayableView}})
	require.NoError(t, err)
	require.NotNil(t, restricted.Stores)
	require.False(t, restricted.Outgoing)
	require.False(t, restricted.Save)
	for _, raw := range []string{"tenantId=2", "shopId=bad", "page=-1", "basis=actual&basis=registered"} {
		_, err = parse(raw, false)
		require.ErrorIs(t, err, errInvalid)
	}
	q, err := parse("start=2025-12-31&end=2026-01-01", false)
	require.NoError(t, err)
	require.True(t, q.valid(mustDate("2026-01-01")))
	require.False(t, q.valid(mustDate("2025-12-31")))
	for _, day := range []string{"2026-02-30", "2026-02-01", "2026-01-01T00:00:00Z"} {
		require.False(t, cashplan.ValidOccurrence(day, true, mustDate("2026-01-01")))
	}
	require.False(t, cashplan.ValidOccurrence("2026-01-01", false, mustDate("2026-01-01")))
	require.True(t, cashplan.ValidOccurrence("", true, time.Time{}))
	_, err = (&Service{}).read(t.Context(), nil, a, Query{}, time.Now())
	require.True(t, errors.Is(err, errConflict))
}
func TestSnapshotCannotDriftOrCompareUnfinishedWindows(t *testing.T) {
	s := Snapshot{TenantID: 1, Rule: rule, Currency: "CNY", Start: "2026-01-01", End: "2026-01-07", ID: uuid.New()}
	ar, ap := sample("in", 0, 1000, 500), sample("out", 0, 600, 200)
	planned := []cashplan.Document{ar, ap}
	planned[0].Open = 1800
	planned[1].Open = 900
	require.NoError(t, freeze(&s, planned))
	ar.Movements[1].Reversal = "REV"
	now := mustDate("2026-01-07")
	read := func() *Comparison {
		f, err := s.decode()
		require.NoError(t, err)
		return compare(s, f, []cashplan.Document{ar, ap}, now, 1)
	}
	require.Equal(t, "ongoing", read().Status)
	require.Nil(t, read().Delta)
	now = mustDate("2026-02-02")
	out := read()
	require.Equal(t, Amounts{"1800", "900", "900"}, out.Expected)
	require.Equal(t, &Amounts{"-800", "-100", "-700"}, out.Delta)
	require.True(t, out.Sources[0].Reversed)
	ap.Movements[0].OccurredOn = ""
	require.Equal(t, "incomplete", read().Status)
	require.Nil(t, read().Delta)
	s.Content[0] ^= 1
	_, err := s.decode()
	require.ErrorIs(t, err, errConflict)
}

func TestFailClosedAndScopedProviders(t *testing.T) {
	tenant := Scope{Tenant: 1, Incoming: true, Outgoing: true, Stores: []uuid.UUID{}}
	_, err := tenant.selectSources(Query{Shop: uuid.New()})
	require.ErrorIs(t, err, errForbidden)
	_, err = tenant.selectSources(Query{Direction: "out"})
	require.ErrorIs(t, err, errForbidden)
	d := sample("in", 25, 15)
	require.True(t, consistent(d))
	d.Movements = append(d.Movements, d.Movements[0])
	require.False(t, consistent(d))
	tenant.Stores = nil
	svc := Service{Receipts: func(context.Context, *gorm.DB, cashplan.Filter) ([]cashplan.Document, error) {
		return []cashplan.Document{sample("in", 0, 50)}, nil
	}, Payments: func(context.Context, *gorm.DB, cashplan.Filter) ([]cashplan.Document, error) {
		return nil, cashplan.ErrLimit
	}}
	docs, err := svc.read(t.Context(), nil, tenant, Query{}, mustDate("2026-03-01"))
	require.ErrorIs(t, err, cashplan.ErrLimit)
	require.Nil(t, docs)
}

func TestCurrentAgingAndUpcomingWindows(t *testing.T) {
	s := initStats()
	today := "2026-01-01"
	for _, offset := range []int{-91, -90, -60, -30, -15, -7, 0, 7, 30, 31} {
		d := sample("out", 0)
		d.Confirmed = 1
		d.Open = 1
		d.Due = plus(today, offset)
		s.balance(d, today)
	}
	require.Equal(t, [7]string{"4", "1", "1", "1", "1", "1", "1"}, s.Aging)
	require.Equal(t, "6", s.Overdue)
	require.Equal(t, 7, s.DueCount)
	require.Equal(t, "1", s.Today)
	require.Equal(t, "2", s.Seven)
	require.Equal(t, "3", s.Thirty)
}

func TestReadCashEvidenceRejectsDuplicatesAndCrossDayDrift(t *testing.T) {
	now := mustDate("2026-02-01")
	a := Scope{Tenant: 1, Incoming: true}
	var rows []cashplan.Document
	svc := Service{Receipts: func(ctx context.Context, tx *gorm.DB, f cashplan.Filter) ([]cashplan.Document, error) {
		require.Equal(t, now, f.AsOf)
		return rows, nil
	}}
	doc := sample("in", 100, 50, 25)
	rows = []cashplan.Document{doc, doc}
	_, err := svc.read(t.Context(), nil, a, Query{}, now)
	require.ErrorIs(t, err, errConflict)
	for _, change := range []func(*cashplan.Document){
		func(d *cashplan.Document) { d.Direction = "out" },
		func(d *cashplan.Document) { d.Movements[1].Reference = d.Movements[0].Reference },
		func(d *cashplan.Document) { d.Movements[1].Reference = "" },
		func(d *cashplan.Document) { d.Movements[1].Actor = uuid.Nil },
		func(d *cashplan.Document) { d.State = "partial" },
		func(d *cashplan.Document) { d.Movements[1].ID = d.Movements[0].ID },
		func(d *cashplan.Document) { d.Movements[1].OccurredOn = "2026-02-02" },
		func(d *cashplan.Document) { d.Movements[0].CreatedAt = now.Add(time.Nanosecond) },
		func(d *cashplan.Document) { d.Open++ },
		func(d *cashplan.Document) { d.Due = "" },
		func(d *cashplan.Document) { d.State = "review" },
	} {
		d := sample("in", 100, 50, 25)
		change(&d)
		rows = []cashplan.Document{d}
		_, err := svc.read(t.Context(), nil, a, Query{}, now)
		require.ErrorIs(t, err, errConflict)
	}
	doc.Movements[0].OccurredOn = ""
	rows = []cashplan.Document{doc}
	got, err := svc.read(t.Context(), nil, a, Query{}, now)
	require.NoError(t, err)
	require.Empty(t, got[0].Movements[0].OccurredOn)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = svc.read(ctx, nil, a, Query{}, now)
	require.ErrorIs(t, err, context.Canceled)
}

func TestCashReversalReferencesAreLedgerScoped(t *testing.T) {
	d := sample("out", 20, 50, 30, 5)
	d.Movements[1].Reversal = "rev1"
	d.Movements[2].Reversal = "rev2"
	d.Paid = 70
	d.Confirmed = 40
	d.Excess = 30
	d.State = "credit"
	svc := Service{Payments: func(context.Context, *gorm.DB, cashplan.Filter) ([]cashplan.Document, error) {
		return []cashplan.Document{d}, nil
	}}
	read := func() error {
		_, err := svc.read(t.Context(), nil, Scope{Tenant: 1, Outgoing: true}, Query{}, mustDate("2026-02-02"))
		return err
	}
	require.NoError(t, read())
	d.Movements[2].Reversal = "rev1"
	require.ErrorIs(t, read(), errConflict)
	d.Movements[2].Reversal = d.Movements[0].Reference
	require.ErrorIs(t, read(), errConflict)
	// Reject an oversized response before constructing the reference maps.
	d.Movements = make([]cashplan.Movement, cashplan.MaxMovements+1)
	require.ErrorIs(t, read(), cashplan.ErrLimit)
}
