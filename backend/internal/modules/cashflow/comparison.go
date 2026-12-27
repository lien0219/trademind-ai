package cashflow

import (
	"sort"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
)

// Use the original calendar window, never today's balances as a past forecast.
func compare(s Snapshot, f frozen, docs []cashplan.Document, now time.Time, page int) *Comparison {
	out := &Comparison{Snapshot: s, Expected: f.Expected, Gap: f.Gap, Blocked: f.Blocked, Review: f.Review, Unconfirmed: f.Unconfirmed, Status: "incomplete", Sources: append([]Source{}, f.Sources...)}
	index := map[string]int{}
	for i, src := range f.Sources {
		index[src.Direction+src.ID.String()] = i
	}
	actual := Amounts{In: "0", Out: "0"}
	valid := f.Blocked+f.Review+f.Unconfirmed == 0
	for _, d := range docs {
		key := d.Direction + d.ID.String()
		i, exists := index[key]
		if !exists {
			i = len(out.Sources)
			out.Sources = append(out.Sources, Source{Detail: describe(d), Added: true, Expected: "0"})
		} else {
			delete(index, key)
		}
		src := &out.Sources[i]
		if exists {
			src.Changed = d.Version != f.Versions[i]
			src.Reversed = reverseCount(d) > f.Reversals[i]
			src.Adjustment = d.Due != "" && (src.Adjusted != units(d, d.Adjusted) || src.Confirmed != units(d, d.Confirmed) || src.Due != d.Due)
		}
		if d.Due == "" {
			valid = false
			continue
		}
		if src.Expected != "" && src.Expected != "0" && d.Open > 0 && src.Due < now.Format(time.DateOnly) {
			src.StillOpen = units(d, d.Open)
		}
		src.Actual = "0"
		for _, e := range d.Movements {
			if e.Reversal != "" {
				continue
			}
			if e.OccurredOn == "" {
				valid = false
				src.Actual = ""
				break
			}
			if e.OccurredOn < s.Start || e.OccurredOn > s.End {
				continue
			}
			if src.Due != "" && e.OccurredOn < src.Due {
				src.Early++
			} else if src.Due != "" && e.OccurredOn > src.Due {
				src.Delayed++
			}
			add(&src.Actual, units(d, e.Amount))
		}
		if src.Actual == "" {
			continue
		}
		if d.Direction == "in" {
			add(&actual.In, src.Actual)
		} else {
			add(&actual.Out, src.Actual)
		}
	}
	if now.UTC().Format(time.DateOnly) <= s.End {
		out.Status = "ongoing"
	} else if valid && len(index) == 0 {
		out.Status = "complete"
		actual.Net = sub(actual.In, actual.Out)
		out.Actual = &actual
		out.ActualGap = gap(actual.Net)
		out.Delta = &Amounts{In: sub(actual.In, f.Expected.In), Out: sub(actual.Out, f.Expected.Out), Net: sub(actual.Net, f.Expected.Net)}
	}
	// Keep actionable discrepancies ahead of unchanged out-of-window documents.
	sort.SliceStable(out.Sources, func(i, j int) bool {
		priority := func(v Source) int {
			switch {
			case v.Added || v.Reversed || v.Adjustment || v.StillOpen != "":
				return 0
			case v.Changed || v.Expected != "0" || v.Actual != "0":
				return 1
			default:
				return 2
			}
		}
		return priority(out.Sources[i]) < priority(out.Sources[j])
	})
	out.Total = len(out.Sources)
	start := min(out.Total, (page-1)*20)
	out.Sources = out.Sources[start:min(start+20, out.Total)]
	return out
}
