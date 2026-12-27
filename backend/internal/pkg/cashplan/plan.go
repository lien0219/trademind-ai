// Package cashplan totals confirmed local obligations in their native units.
package cashplan

import (
	"math/big"
	"time"
)

type Window struct {
	Overdue    string `json:"overdue"`
	Today      string `json:"today"`
	NextSeven  string `json:"nextSeven"`
	NextThirty string `json:"nextThirty"`
}

type Plan map[string]Window

func plus(raw string, value int64) string {
	n, _ := new(big.Int).SetString(raw, 10)
	return n.Add(n, big.NewInt(value)).String()
}

// NextSeven and NextThirty start tomorrow and overlap. Dates are validated
// by the originating ledger. Never mix currencies or count excess payments.
func (p Plan) Add(asOf time.Time, currency, due string, amount int64) {
	if amount <= 0 {
		return
	}
	w, exists := p[currency]
	if !exists {
		w = Window{"0", "0", "0", "0"}
	}
	now := asOf.UTC()
	today := now.Format(time.DateOnly)
	switch {
	case due < today:
		w.Overdue = plus(w.Overdue, amount)
	case due == today:
		w.Today = plus(w.Today, amount)
	case due <= now.AddDate(0, 0, 30).Format(time.DateOnly):
		w.NextThirty = plus(w.NextThirty, amount)
		if due <= now.AddDate(0, 0, 7).Format(time.DateOnly) {
			w.NextSeven = plus(w.NextSeven, amount)
		}
	}
	p[currency] = w
}
