package profitability

import (
	"context"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errAnalysisLimit = errors.New("经营利润分析超出安全范围，请缩小筛选范围")

// A verified subtotal never includes a pending order. Nil is distinct from a
// verified zero, including when every order in a group is pending.
type VerifiedAmounts struct {
	Revenue *int64 `json:"verifiedRevenueMinor"`
	Profit  *int64 `json:"verifiedProfitMinor"`
	Margin  *int64 `json:"marginBps"`
}

type AnalysisOrder struct {
	OrderID  uuid.UUID `json:"orderId"`
	OrderNo  string    `json:"orderNo"`
	Currency string    `json:"currency"`
	VerifiedAmounts
	GrossMargin   *int64 `json:"grossMarginBps"`
	PendingReason string `json:"pendingReason,omitempty"`
}

type AnalysisGroup struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Currency string `json:"currency"`
	VerifiedAmounts
	VerifiedCount int         `json:"verifiedCount"`
	PendingCount  int         `json:"pendingCount"`
	OrderIDs      []uuid.UUID `json:"orderIds"`
	Unattributed  []uuid.UUID `json:"unattributedOrderIds"`
}

type AnalysisResult struct {
	Orders         []AnalysisOrder             `json:"orders"`
	Groups         map[string][]*AnalysisGroup `json:"groups"`
	CalculatedAt   time.Time                   `json:"calculatedAt"`
	FormulaVersion string                      `json:"formulaVersion"`
}

func (s *Service) Analysis(ctx context.Context, tenantID int64, scope Scope, q ListQuery) (*AnalysisResult, error) {
	if tenantID < 0 || (s.DB == nil && s.Repo == nil) {
		return nil, ErrInvalidQuery
	}
	q, err := normalizeQuery(q)
	if err != nil {
		return nil, err
	}
	at := s.now()
	orders, total, err := s.repository().ListOrders(ctx, tenantID, scope, q, 0, maxExportRows+1)
	if err != nil {
		return nil, err
	}
	if total > maxExportRows || len(orders) > maxExportRows {
		return nil, ErrTooManyRows
	}
	profits, lines, err := s.calculate(ctx, tenantID, orders, at)
	if err != nil {
		return nil, err
	}
	return aggregateAnalysis(profits, lines, q.Status, at)
}

// Keep the full V6 evidence gate, then exclude any usable but provisional
// estimates. Only the order-level ledger can verify refunds and common costs.
func analysisPendingReason(row OrderProfit) string {
	c := row.Components
	if row.Status != StatusComplete || row.EstimatedProfitMinor == nil {
		if len(row.Issues) > 0 && row.Issues[0].Code != "" {
			return row.Issues[0].Code
		}
		return "incomplete"
	}
	if row.OrderStatus == "cancelled" || (row.PaymentStatus != "paid" && row.PaymentStatus != "refunded" && row.PaymentStatus != "partially_refunded") {
		return "payment"
	}
	if c.ProductCost.Source != "fulfillment_cost_snapshot" || (row.FulfillmentStatus != "fulfilled" && row.FulfillmentStatus != "returned") {
		return "cost_snapshot"
	}
	if c.Freight.Source != "carrier_freight_ledger" {
		return "freight_bill"
	}
	for _, amount := range []MoneyComponent{c.Revenue, c.ProductCost, c.Freight, c.Refund, c.PlatformFee, c.Advertising, c.WarehouseFee} {
		if amount.Status != ComponentAvailable || amount.AmountMinor == nil || amount.Currency != row.Currency {
			return "incomplete"
		}
	}
	revenue, refund := *c.Revenue.AmountMinor, *c.Refund.AmountMinor
	if refund > revenue || ((row.PaymentStatus == "refunded" || row.OrderStatus == "refunded") && refund != revenue) || (row.PaymentStatus == "partially_refunded" && (refund <= 0 || refund >= revenue)) {
		return "refund_ledger"
	}
	return ""
}

// Basis points, truncated toward zero as in V6. Use a wide intermediate for
// multi-order totals and leave the ratio undefined for zero denominators.
func analysisRatio(numerator, denominator int64) *int64 {
	if denominator <= 0 {
		return nil
	}
	n := new(big.Int).Mul(big.NewInt(numerator), big.NewInt(10000))
	n.Quo(n, big.NewInt(denominator))
	if !n.IsInt64() || !jsonSafeInteger(n.Int64()) {
		return nil
	}
	return int64Pointer(n.Int64())
}

func analyzeOrder(row OrderProfit) AnalysisOrder {
	order := AnalysisOrder{OrderID: row.OrderID, OrderNo: row.OrderNo, Currency: row.Currency, PendingReason: analysisPendingReason(row)}
	if order.PendingReason != "" {
		return order
	}
	c := row.Components
	order.VerifiedAmounts = VerifiedAmounts{Revenue: c.Revenue.AmountMinor, Profit: row.EstimatedProfitMinor, Margin: row.EstimatedMarginBps}
	net := *c.Revenue.AmountMinor - *c.Refund.AmountMinor
	order.GrossMargin = analysisRatio(net-*c.ProductCost.AmountMinor, net)
	return order
}

func analysisID(id *uuid.UUID) string {
	if id == nil || *id == uuid.Nil {
		return ""
	}
	return id.String()
}

// A repeated SKU or multiple SKUs of one product must not multiply the order.
// With more than one distinct key there is no evidence for splitting shared
// fees. Retain membership for drill-down, without attributing any money.
func orderDimensions(row OrderProfit, lines []ProductCostLine) map[string]map[string]string {
	platform := strings.ToLower(strings.TrimSpace(row.Platform))
	dims := map[string]map[string]string{
		"shop": {analysisID(row.ShopID): row.ShopName}, "platform": {platform: platform}, "product": {}, "sku": {},
	}
	if len(lines) == 0 {
		dims["product"][""] = ""
		dims["sku"][""] = ""
	}
	for _, line := range lines {
		dims["product"][analysisID(line.ProductID)] = line.ProductTitle
		dims["sku"][analysisID(line.ProductSKUID)] = nonEmpty(line.SKUCode, line.ProductTitle)
	}
	return dims
}

func (g *AnalysisGroup) add(order AnalysisOrder, attributable bool) error {
	g.OrderIDs = append(g.OrderIDs, order.OrderID)
	if !attributable {
		g.Unattributed = append(g.Unattributed, order.OrderID)
	}
	if !attributable || order.Profit == nil {
		g.PendingCount++
		return nil
	}
	// Each operand is already a JSON-safe integer, so their pairwise sum fits int64.
	var revenue, profit int64
	if g.VerifiedCount > 0 {
		revenue, profit = *g.Revenue, *g.Profit
	}
	revenue += *order.Revenue
	profit += *order.Profit
	if !jsonSafeInteger(revenue) || !jsonSafeInteger(profit) {
		return errAnalysisLimit
	}
	g.VerifiedCount++
	g.VerifiedAmounts = VerifiedAmounts{Revenue: &revenue, Profit: &profit, Margin: analysisRatio(profit, revenue)}
	return nil
}

func aggregateAnalysis(rows []OrderProfit, lines map[uuid.UUID][]ProductCostLine, status string, at time.Time) (*AnalysisResult, error) {
	result := &AnalysisResult{Orders: []AnalysisOrder{}, Groups: map[string][]*AnalysisGroup{"shop": {}, "platform": {}, "product": {}, "sku": {}}, CalculatedAt: at, FormulaVersion: FormulaVersion}
	type bucket struct{ dimension, currency, key string }
	groups := make(map[bucket]*AnalysisGroup)
	for _, row := range rows {
		if status != "" && row.Status != status {
			continue
		}
		order := analyzeOrder(row)
		result.Orders = append(result.Orders, order)
		for dim, members := range orderDimensions(row, lines[row.OrderID]) {
			for key, label := range members {
				id := bucket{dim, row.Currency, key}
				group := groups[id]
				if group == nil {
					if key == "" {
						label = ""
					}
					group = &AnalysisGroup{Key: key, Label: label, Currency: row.Currency, Unattributed: []uuid.UUID{}}
					groups[id] = group
					result.Groups[dim] = append(result.Groups[dim], group)
				}
				if err := group.add(order, key != "" && len(members) == 1); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, list := range result.Groups {
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.Currency != b.Currency {
				return a.Currency < b.Currency
			}
			if a.Profit == nil && b.Profit != nil {
				return false
			}
			if a.Profit != nil && b.Profit == nil {
				return true
			}
			if a.Profit != nil && *a.Profit != *b.Profit {
				return *a.Profit < *b.Profit
			}
			return a.Key < b.Key
		})
	}
	return result, nil
}
