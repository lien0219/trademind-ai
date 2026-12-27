package profitability

import (
	"context"
	"math/big"
	"sort"

	"github.com/google/uuid"
)

const allocationVersion = "sales_units_v1"

// Always a simulation, not an accounting entry or a source of verified profit.
type LineAllocation struct {
	ItemID    uuid.UUID        `json:"orderItemId"`
	ProductID uuid.UUID        `json:"productId"`
	SKUID     uuid.UUID        `json:"productSkuId"`
	SKUCode   string           `json:"skuCode"`
	Quantity  int              `json:"quantity"`
	Revenue   int64            `json:"revenueMinor"`
	Fees      ExpenseBreakdown `json:"fees"`
	Profit    int64            `json:"profitMinor"`
}

func readItemRefunds(ctx context.Context, repo Repository, tenantID int64, rows []OrderProfit) (map[uuid.UUID][]itemRefund, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.Status == StatusComplete && r.Components.Refund.AmountMinor != nil && *r.Components.Refund.AmountMinor > 0 {
			ids = append(ids, r.OrderID)
		}
	}
	reader, ok := repo.(itemRefundReader)
	if !ok || len(ids) == 0 {
		return nil, nil
	}
	facts, err := reader.listItemRefunds(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[uuid.UUID][]itemRefund)
	for _, f := range facts {
		result[f.OrderID] = append(result[f.OrderID], f)
	}
	return result, nil
}

// Largest remainder, with immutable item ID as a deterministic tie breaker.
// Multiplication is wider than int64 for otherwise valid minor-unit amounts.
func apportion(amount int64, lines []LineAllocation, byUnits bool) []int64 {
	type leftover struct {
		index     int
		remainder int64
	}
	sign := int64(1)
	if amount < 0 {
		sign = -1
		amount = -amount
	}
	weights := make([]int64, len(lines))
	var total int64
	for i, l := range lines {
		weights[i] = l.Revenue
		if byUnits {
			weights[i] = int64(l.Quantity)
		}
		total += weights[i]
	}
	result := make([]int64, len(lines))
	rest := make([]leftover, len(lines))
	due := amount
	for i, w := range weights {
		n := new(big.Int).Mul(big.NewInt(amount), big.NewInt(w))
		q, r := new(big.Int).QuoRem(n, big.NewInt(total), new(big.Int))
		result[i] = sign * q.Int64()
		due -= q.Int64()
		rest[i] = leftover{i, r.Int64()}
	}
	sort.Slice(rest, func(i, j int) bool {
		if rest[i].remainder != rest[j].remainder {
			return rest[i].remainder > rest[j].remainder
		}
		return lines[rest[i].index].ItemID.String() < lines[rest[j].index].ItemID.String()
	})
	for i := int64(0); i < due; i++ {
		result[rest[i].index] += sign
	}
	return result
}

func allocateOrder(order AnalysisOrder, costs []ProductCostLine, refunds []itemRefund) ([]LineAllocation, string) {
	if order.Profit == nil || order.Revenue == nil || *order.Revenue <= 0 || order.Fees == nil || len(costs) < 2 {
		return nil, "revenue"
	}
	lines := make([]LineAllocation, 0, len(costs))
	index := map[uuid.UUID]int{}
	products := map[uuid.UUID]uuid.UUID{}
	var sales, cost, units int64
	for _, c := range costs {
		if analysisID(c.ProductID) == "" || analysisID(c.ProductSKUID) == "" || c.OrderItemID == uuid.Nil || c.Quantity < 1 || int64(c.Quantity) > maxJSONSafeInteger-units {
			return nil, "attribution"
		}
		if _, duplicate := index[c.OrderItemID]; duplicate {
			return nil, "attribution"
		}
		if p, found := products[*c.ProductSKUID]; found && p != *c.ProductID {
			return nil, "attribution"
		}
		products[*c.ProductSKUID] = *c.ProductID
		if c.LineCostMinor == nil || *c.LineCostMinor < 0 || *c.LineCostMinor > maxJSONSafeInteger-cost || c.Status != ComponentAvailable || c.CostBasis != "snapshot" || c.Currency != order.Currency {
			return nil, "productCost"
		}
		value, err := parseMajorToMinor(c.totalPriceText, order.Currency)
		if err != nil || value <= 0 || value > *order.Revenue-sales {
			return nil, "revenue"
		}
		sales += value
		cost += *c.LineCostMinor
		units += int64(c.Quantity)
		index[c.OrderItemID] = len(lines)
		lines = append(lines, LineAllocation{ItemID: c.OrderItemID, SKUID: *c.ProductSKUID, ProductID: *c.ProductID, SKUCode: c.SKUCode, Quantity: c.Quantity, Revenue: value, Fees: ExpenseBreakdown{ProductCost: *c.LineCostMinor}})
	}
	if sales != *order.Revenue {
		return nil, "revenue"
	}
	if cost != order.Fees.ProductCost {
		return nil, "productCost"
	}
	if !applyRefunds(order, lines, index, refunds) {
		return nil, "refund"
	}
	platform := apportion(order.Fees.Platform, lines, false)
	ads := apportion(order.Fees.Advertising, lines, false)
	freight := apportion(order.Fees.Freight, lines, true)
	warehouse := apportion(order.Fees.Warehouse, lines, true)
	var sum int64
	for i := range lines {
		f := &lines[i].Fees
		f.Freight, f.Warehouse, f.Platform, f.Advertising = freight[i], warehouse[i], platform[i], ads[i]
		profit, ok := subtractKnown(lines[i].Revenue, f.ProductCost, f.Freight, f.Refund, f.Platform, f.Advertising, f.Warehouse)
		if !ok || !jsonSafeInteger(sum+profit) {
			return nil, "blocked"
		}
		lines[i].Profit = profit
		sum += profit
	}
	if sum != *order.Profit {
		return nil, "blocked"
	}
	return lines, ""
}

func applyRefunds(o AnalysisOrder, lines []LineAllocation, index map[uuid.UUID]int, facts []itemRefund) bool {
	var refunded int64
	sums, expected := map[uuid.UUID]int64{}, map[uuid.UUID]int64{}
	seen := map[[2]uuid.UUID]bool{}
	for _, f := range facts {
		i, ok := index[f.ItemID]
		key := [2]uuid.UUID{f.ReturnID, f.ItemID}
		if !ok || f.OrderID != o.OrderID || f.SKUID != lines[i].SKUID || f.ReturnID == uuid.Nil || seen[key] || f.Amount < 0 || f.Total <= 0 || f.Amount > o.Fees.Refund-refunded {
			return false
		}
		if expected[f.ReturnID] != 0 && expected[f.ReturnID] != f.Total {
			return false
		}
		seen[key] = true
		expected[f.ReturnID] = f.Total
		sums[f.ReturnID] += f.Amount
		refunded += f.Amount
		lines[i].Fees.Refund += f.Amount
		if lines[i].Fees.Refund > lines[i].Revenue {
			return false
		}
	}
	for id, v := range sums {
		if v != expected[id] {
			return false
		}
	}
	return refunded == o.Fees.Refund
}

func groupAllocations(lines []LineAllocation) map[string]map[string]int64 {
	if len(lines) == 0 {
		return nil
	}
	out := map[string]map[string]int64{"product": {}, "sku": {}}
	for _, line := range lines {
		out["product"][line.ProductID.String()] += line.Profit
		out["sku"][line.SKUID.String()] += line.Profit
	}
	return out
}
