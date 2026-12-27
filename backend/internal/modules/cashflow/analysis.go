package cashflow

import (
	"math/big"
	"sort"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
)

func scale(currency string) int { return max(2, cashplan.CurrencyExponent(currency)) }
func units(d cashplan.Document, n int64) string {
	digits := 2
	if d.Direction == "in" {
		digits = cashplan.CurrencyExponent(d.Currency)
	}
	factor := int64(1)
	for i := digits; i < scale(d.Currency); i++ {
		factor *= 10
	}
	return new(big.Int).Mul(big.NewInt(n), big.NewInt(factor)).String()
}

// Only internally generated integer strings reach these helpers.
func integer(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("invalid internal cash amount")
	}
	return n
}
func add(dst *string, v string) { *dst = new(big.Int).Add(integer(*dst), integer(v)).String() }
func sub(a, b string) string    { return new(big.Int).Sub(integer(a), integer(b)).String() }
func initStats() Stats {
	return Stats{Confirmed: "0", Paid: "0", Open: "0", Excess: "0", DueAmount: "0", Overdue: "0", Today: "0", Seven: "0", Thirty: "0", Period: "0", Prior: "0", Weight: "0", WeightedDays: "0", Aging: [7]string{"0", "0", "0", "0", "0", "0", "0"}}
}
func (s *Stats) incomplete() bool { return s == nil || s.Unconfirmed+s.Blocked+s.Review > 0 }
func days(end, start string) int {
	a, _ := time.Parse(time.DateOnly, end)
	b, _ := time.Parse(time.DateOnly, start)
	return int((a.Unix() - b.Unix()) / 86400)
}
func plus(day string, n int) string {
	t, _ := time.Parse(time.DateOnly, day)
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}
func bucket(day, interval string) string {
	switch interval {
	case "month":
		return day[:7] + "-01"
	case "week":
		t, _ := time.Parse(time.DateOnly, day)
		return plus(day, -(int(t.Weekday())+6)%7)
	}
	return day
}

func (s *Stats) balance(d cashplan.Document, today string) {
	switch d.State {
	case "blocked":
		s.Blocked++
		return
	case "review":
		s.Review++
		return
	case "unconfirmed":
		s.Unconfirmed++
		return
	}
	s.Count++
	open := units(d, d.Open)
	add(&s.Open, open)
	add(&s.Confirmed, units(d, d.Confirmed))
	add(&s.Paid, units(d, d.Paid))
	add(&s.Excess, units(d, d.Excess))
	switch {
	case d.Open == 0:
		s.Settled++
	case d.Paid == 0:
		s.Unpaid++
	default:
		s.Partial++
	}
	late := days(today, d.Due)
	if late >= 0 {
		s.DueCount++
		add(&s.DueAmount, units(d, d.Confirmed))
	}
	if d.Open == 0 {
		return
	}
	if late > 0 {
		s.LateCount++
		s.LateDays += late
		add(&s.Overdue, open)
	}
	add(&s.Aging[sort.SearchInts([]int{0, 7, 15, 30, 60, 90}, late)], open)
	// Reuse the ledger forecast's UTC boundaries. Its windows start tomorrow.
	p := cashplan.Plan{}
	p.Add(mustDate(today), d.Currency, d.Due, d.Open)
	w := p[d.Currency]
	if w.Today != "0" {
		add(&s.Today, open)
	}
	if w.Today != "0" || w.NextSeven != "0" {
		add(&s.Seven, open)
	}
	if w.Today != "0" || w.NextThirty != "0" {
		add(&s.Thirty, open)
	}
}
func mustDate(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }

func cycle(d cashplan.Document, m cashplan.Movement) *int {
	start := d.First
	if d.Direction == "out" {
		start = d.Last
	}
	if m.OccurredOn == "" || start == "" || m.Reversal != "" {
		return nil
	}
	n := days(m.OccurredOn, start)
	return &n
}

func (s *Stats) movement(row Detail, q Query, previous string) {
	if row.OccurredOn == "" {
		s.Missing++
	}
	if row.date >= q.Start && row.date <= q.End {
		add(&s.Period, row.Amount)
	} else if row.date >= previous && row.date < q.Start {
		add(&s.Prior, row.Amount)
	}
	if row.Cycle == nil {
		return
	}
	s.Samples++
	s.Days += *row.Cycle
	if s.MaxDays == nil || *row.Cycle > *s.MaxDays {
		s.MaxDays = row.Cycle
	}
	add(&s.Weight, row.Amount)
	add(&s.WeightedDays, new(big.Int).Mul(integer(row.Amount), big.NewInt(int64(*row.Cycle))).String())
	switch {
	case row.OccurredOn < row.Due:
		s.Early++
	case row.OccurredOn > row.Due:
		s.Late++
	default:
		s.OnTime++
	}
}

// A last installment is a reliable closing date only if the current principal
// was met exactly, without a carried opening, returns or unknown dates.
func (s *Stats) close(d cashplan.Document, last string, unknown bool) {
	if d.Open > 0 {
		return
	}
	if unknown || last == "" || d.Excess != 0 || d.Opening != 0 || d.Adjusted != 0 {
		s.Excluded++
		return
	}
	n := cycle(d, cashplan.Movement{OccurredOn: last})
	if n == nil {
		s.Excluded++
		return
	}
	s.ClosedSamples++
	s.ClosedDays += *n
}

func (s *Summary) point(day string) *Point {
	if point := s.points[day]; point != nil {
		return point
	}
	point := &Point{Date: day}
	if s.Incoming != nil {
		point.In = "0"
	}
	if s.Outgoing != nil {
		point.Out = "0"
	}
	s.Trend = append(s.Trend, point)
	s.points[day] = point
	return point
}
func (s *Summary) finish(q Query) {
	for _, side := range []string{"in", "out"} {
		stats := s.Incoming
		if side == "out" {
			stats = s.Outgoing
		}
		if stats == nil {
			continue
		}
		for pair, v := range map[*Amounts]string{&s.Current: stats.Period, &s.Previous: stats.Prior, &s.Today: stats.Today, &s.Seven: stats.Seven, &s.Thirty: stats.Thirty} {
			if stats.incomplete() && (stats.Count == 0 || v == "0") {
				continue
			}
			if (pair == &s.Current || pair == &s.Previous) && q.Basis == "actual" && stats.Missing > 0 && v == "0" {
				continue
			}
			if side == "in" {
				pair.In = v
			} else {
				pair.Out = v
			}
		}
	}
	complete := !s.Incoming.incomplete() && !s.Outgoing.incomplete()
	actual := q.Basis == "registered" || ((s.Incoming == nil || s.Incoming.Missing == 0) && (s.Outgoing == nil || s.Outgoing.Missing == 0))
	if complete {
		for _, a := range []*Amounts{&s.Today, &s.Seven, &s.Thirty} {
			a.Net = sub(a.In, a.Out)
		}
	}
	if complete && actual {
		s.Current.Net = sub(s.Current.In, s.Current.Out)
		s.Previous.Net = sub(s.Previous.In, s.Previous.Out)
	}
	for _, point := range s.Trend {
		if complete && actual {
			point.Net = sub(point.In, point.Out)
		}
		if point.In == "0" && (s.Incoming.incomplete() || !actual) {
			point.In = ""
		}
		if point.Out == "0" && (s.Outgoing.incomplete() || !actual) {
			point.Out = ""
		}
	}
	sort.Slice(s.Trend, func(i, j int) bool { return s.Trend[i].Date < s.Trend[j].Date })
}
