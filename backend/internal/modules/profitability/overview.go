package profitability

import (
	"strings"
	"time"
)

// Only a fully verified order has a breakdown. Absence never means free.
type ExpenseBreakdown struct {
	ProductCost int64 `json:"productCost"`
	Freight     int64 `json:"freight"`
	Refund      int64 `json:"refund"`
	Platform    int64 `json:"platformFee"`
	Advertising int64 `json:"advertisingFee"`
	Warehouse   int64 `json:"warehouseFee"`
}

func expenses(c ProfitComponents) *ExpenseBreakdown {
	return &ExpenseBreakdown{ProductCost: *c.ProductCost.AmountMinor, Freight: *c.Freight.AmountMinor, Refund: *c.Refund.AmountMinor, Platform: *c.PlatformFee.AmountMinor, Advertising: *c.Advertising.AmountMinor, Warehouse: *c.WarehouseFee.AmountMinor}
}

func addAmount(sum **int64, v int64) bool {
	if *sum == nil {
		*sum = new(int64)
	}
	next, ok := safeAdd(**sum, v)
	if !ok || !jsonSafeInteger(next) {
		return false
	}
	**sum = next
	return true
}

func (f *ExpenseBreakdown) accumulate(v ExpenseBreakdown) bool {
	f.ProductCost += v.ProductCost
	f.Freight += v.Freight
	f.Refund += v.Refund
	f.Platform += v.Platform
	f.Advertising += v.Advertising
	f.Warehouse += v.Warehouse
	return jsonSafeInteger(f.ProductCost) && jsonSafeInteger(f.Freight) && jsonSafeInteger(f.Refund) && jsonSafeInteger(f.Platform) && jsonSafeInteger(f.Advertising) && jsonSafeInteger(f.Warehouse)
}

type Period struct {
	Date string `json:"date,omitempty"`
	VerifiedAmounts
	VerifiedCount int               `json:"verifiedCount"`
	PendingCount  int               `json:"pendingCount"`
	GrossMargin   *int64            `json:"grossMarginBps"`
	Fees          *ExpenseBreakdown `json:"fees,omitempty"`
}

type CurrencyOverview struct {
	Currency string `json:"currency"`
	Period
	Days                []*Period `json:"days"`
	byDate              map[string]*Period
	PendingRevenue      *int64         `json:"knownPendingRevenueMinor"`
	UnknownRevenueCount int            `json:"unknownRevenueCount"`
	GapCounts           map[string]int `json:"gapCounts"`
	CompleteBps         *int64         `json:"completeBps"`
}

func (p *Period) add(o AnalysisOrder) error {
	if o.Profit == nil {
		p.PendingCount++
		return nil
	}
	if p.Fees == nil {
		p.Fees = &ExpenseBreakdown{}
	}
	if !addAmount(&p.Profit, *o.Profit) || !addAmount(&p.Revenue, *o.Revenue) || !p.Fees.accumulate(*o.Fees) {
		return errAnalysisLimit
	}
	p.VerifiedCount++
	p.Margin = analysisRatio(*p.Profit, *p.Revenue)
	net := *p.Revenue - p.Fees.Refund
	p.GrossMargin = analysisRatio(net-p.Fees.ProductCost, net)
	return nil
}

func (a *analysisBuilder) recordOverview(row OrderProfit, o AnalysisOrder, day time.Time) error {
	summary := a.currencies[o.Currency]
	if summary == nil {
		summary = &CurrencyOverview{Currency: o.Currency, byDate: make(map[string]*Period), GapCounts: make(map[string]int)}
		a.currencies[o.Currency] = summary
	}
	for _, gap := range o.Gaps {
		summary.GapCounts[gap]++
	}
	if o.Profit == nil {
		if v := row.Components.Revenue.AmountMinor; v == nil {
			summary.UnknownRevenueCount++
		} else if !addAmount(&summary.PendingRevenue, *v) {
			return errAnalysisLimit
		}
	}
	date := day.UTC().Format("2006-01-02")
	if day.IsZero() {
		date = ""
	}
	if summary.byDate[date] == nil {
		p := &Period{Date: date}
		summary.Days = append(summary.Days, p)
		summary.byDate[date] = p
	}
	if err := summary.Period.add(o); err != nil {
		return err
	}
	summary.CompleteBps = analysisRatio(int64(summary.VerifiedCount), int64(summary.VerifiedCount+summary.PendingCount))
	return summary.byDate[date].add(o)
}

// One order can have several independent gaps. Keep all component categories
// (including estimates) instead of masking later failures behind the first one.
func analysisGaps(row OrderProfit) []string {
	c := row.Components
	gaps := []string{}
	for _, pair := range []struct {
		name      string
		value     MoneyComponent
		estimated bool
	}{
		{"revenue", c.Revenue, false},
		{"productCost", c.ProductCost, c.ProductCost.Source != "fulfillment_cost_snapshot" || (row.FulfillmentStatus != "fulfilled" && row.FulfillmentStatus != "returned")},
		{"freight", c.Freight, c.Freight.Source != "carrier_freight_ledger"},
		{"refund", c.Refund, refundConflict(row)},
		{"platformFee", c.PlatformFee, false}, {"advertisingFee", c.Advertising, false}, {"warehouseFee", c.WarehouseFee, false},
	} {
		v := pair.value
		if v.Status != ComponentAvailable || v.AmountMinor == nil || v.Currency != row.Currency || pair.estimated {
			gaps = append(gaps, pair.name)
		}
	}
	for _, issue := range row.Issues {
		if strings.Contains(issue.Code, "currency") {
			gaps = append(gaps, "currency")
			break
		}
	}
	if invalidPayment(row) {
		gaps = append(gaps, "payment")
	}
	if row.Status == StatusMismatch {
		gaps = append(gaps, "mismatch")
	}
	if row.Status == StatusBlocked {
		gaps = append(gaps, "blocked")
	}
	if len(gaps) == 0 && (row.Status != StatusComplete || row.EstimatedProfitMinor == nil) {
		gaps = append(gaps, "incomplete")
	}
	return gaps
}

func invalidPayment(row OrderProfit) bool {
	return row.OrderStatus == "cancelled" || (row.PaymentStatus != "paid" && row.PaymentStatus != "refunded" && row.PaymentStatus != "partially_refunded")
}

func refundConflict(row OrderProfit) bool {
	c := row.Components
	if c.Revenue.AmountMinor == nil || c.Refund.AmountMinor == nil {
		return false
	}
	revenue, refund := *c.Revenue.AmountMinor, *c.Refund.AmountMinor
	return refund > revenue || ((row.PaymentStatus == "refunded" || row.OrderStatus == "refunded") && refund != revenue) || (row.PaymentStatus == "partially_refunded" && (refund <= 0 || refund >= revenue))
}
