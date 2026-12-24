package profitability

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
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
	Gaps            []string          `json:"gaps"`
	Fees            *ExpenseBreakdown `json:"fees,omitempty"`
	Allocation      []LineAllocation  `json:"allocation,omitempty"`
	AllocationIssue string            `json:"allocationIssue,omitempty"`
	OrderID         uuid.UUID         `json:"orderId"`
	OrderNo         string            `json:"orderNo"`
	Currency        string            `json:"currency"`
	VerifiedAmounts
	GrossMargin   *int64 `json:"grossMarginBps"`
	PendingReason string `json:"pendingReason,omitempty"`
}

type AnalysisGroup struct {
	VerifiedUnits   int64  `json:"verifiedUnits"`
	AllocatedCount  int    `json:"allocatedCount"`
	AllocatedProfit *int64 `json:"allocatedProfitMinor"`
	Key             string `json:"key"`
	Label           string `json:"label"`
	Currency        string `json:"currency"`
	VerifiedAmounts
	VerifiedCount int         `json:"verifiedCount"`
	PendingCount  int         `json:"pendingCount"`
	OrderIDs      []uuid.UUID `json:"orderIds"`
	Unattributed  []uuid.UUID `json:"unattributedOrderIds"`
}

type AnalysisResult struct {
	Overview          []*CurrencyOverview         `json:"overview"`
	Mode              string                      `json:"mode,omitempty"`
	AllocationVersion string                      `json:"allocationVersion,omitempty"`
	Orders            []AnalysisOrder             `json:"orders"`
	Groups            map[string][]*AnalysisGroup `json:"groups"`
	CalculatedAt      time.Time                   `json:"calculatedAt"`
	FormulaVersion    string                      `json:"formulaVersion"`
}

func (s *Service) Analysis(ctx context.Context, tenantID int64, scope Scope, q ListQuery) (*AnalysisResult, error) {
	if tenantID < 0 || (s.DB == nil && s.Repo == nil) {
		return nil, ErrInvalidQuery
	}
	q, err := normalizeQuery(q)
	if err != nil {
		return nil, err
	}
	if (q.AnalysisMode != "" && q.AnalysisMode != "overview") || (q.Allocation != "" && (q.Allocation != allocationVersion || q.AnalysisMode != "")) {
		return nil, ErrInvalidQuery
	}
	at := s.now()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if s.AnalysisReader == nil || s.Repo != nil {
		return s.readAnalysis(ctx, tenantID, scope, q, at)
	}
	var report *AnalysisResult
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var loadErr error
		report, loadErr = s.AnalysisReader(tx).readAnalysis(ctx, tenantID, scope, q, at)
		return loadErr
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return report, nil
}

const (
	analysisBatch          = 500
	maxOverviewRows        = 30000
	maxAllocationLines     = 25000
	maxAnalysisMemberships = 100000
)

func (s *Service) readAnalysis(ctx context.Context, tenantID int64, scope Scope, q ListQuery, at time.Time) (*AnalysisResult, error) {
	a := newAnalysis(at, q)
	repo := s.repository()
	total := 0
	for offset := 0; ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		orders, count, err := repo.ListOrders(ctx, tenantID, scope, q, offset, analysisBatch)
		if err != nil {
			return nil, err
		}
		if offset == 0 {
			if q.AnalysisMode == "" && count > maxExportRows {
				return nil, ErrTooManyRows
			}
			if count > maxOverviewRows {
				return nil, errAnalysisLimit
			}
			total = int(count)
		}
		if offset+len(orders) > total || (len(orders) == 0 && offset < total) {
			return nil, errAnalysisLimit
		}
		profits, lines, err := s.calculate(ctx, tenantID, orders, at)
		if err != nil {
			return nil, err
		}
		var refunds map[uuid.UUID][]itemRefund
		if q.Allocation != "" {
			refunds, err = readItemRefunds(ctx, repo, tenantID, profits)
			if err != nil {
				return nil, err
			}
		}
		for i, row := range profits {
			if q.Status != "" && row.Status != q.Status {
				continue
			}
			day := orders[i].CreatedAt
			if row.OrderedAt != nil {
				day = *row.OrderedAt
			}
			if err := a.add(row, lines[row.OrderID], refunds[row.OrderID], day); err != nil {
				return nil, err
			}
		}
		offset += len(orders)
		if offset == total {
			break
		}
		q.after = &orders[len(orders)-1]
	}
	return a.finish(), nil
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
	if invalidPayment(row) {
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
	if refundConflict(row) {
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
	order := AnalysisOrder{Gaps: analysisGaps(row), OrderID: row.OrderID, OrderNo: row.OrderNo, Currency: row.Currency, PendingReason: analysisPendingReason(row)}
	if order.PendingReason != "" {
		return order
	}
	c := row.Components
	order.Fees = expenses(c)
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

type bucket struct{ dimension, currency, key string }
type analysisBuilder struct {
	result          *AnalysisResult
	groups          map[bucket]*AnalysisGroup
	currencies      map[string]*CurrencyOverview
	memberships     int
	allocationLines int
}

func newAnalysis(at time.Time, q ListQuery) *analysisBuilder {
	result := &AnalysisResult{
		Orders: []AnalysisOrder{}, Groups: map[string][]*AnalysisGroup{"shop": {}, "platform": {}, "product": {}, "sku": {}},
		CalculatedAt: at, FormulaVersion: FormulaVersion, Overview: []*CurrencyOverview{},
		Mode: q.AnalysisMode, AllocationVersion: q.Allocation,
	}
	return &analysisBuilder{result: result, groups: make(map[bucket]*AnalysisGroup), currencies: make(map[string]*CurrencyOverview)}
}

func (a *analysisBuilder) add(row OrderProfit, lines []ProductCostLine, refunds []itemRefund, day time.Time) error {
	order := analyzeOrder(row)
	members := orderDimensions(row, lines)
	mixed := len(members["product"]) > 1 || len(members["sku"]) > 1
	for _, dim := range []string{"product", "sku"} {
		_, missing := members[dim][""]
		if missing || len(members[dim]) > 1 {
			order.Gaps = append(order.Gaps, "attribution")
			break
		}
	}
	if err := a.recordOverview(row, order, day); err != nil {
		return err
	}
	if a.result.Mode == "overview" {
		return nil
	}
	if a.result.AllocationVersion != "" && mixed && order.Profit != nil {
		a.allocationLines += len(lines)
		if a.allocationLines > maxAllocationLines {
			return errAnalysisLimit
		}
		order.Allocation, order.AllocationIssue = allocateOrder(order, lines, refunds)
	}
	a.result.Orders = append(a.result.Orders, order)
	var units int64
	if order.Profit != nil {
		for _, line := range lines {
			if line.Quantity < 0 || int64(line.Quantity) > maxJSONSafeInteger-units {
				return errAnalysisLimit
			}
			units += int64(line.Quantity)
		}
	}
	allocated := groupAllocations(order.Allocation)
	for dim, keys := range members {
		for key, label := range keys {
			a.memberships++
			if a.memberships > maxAnalysisMemberships {
				return errAnalysisLimit
			}
			id := bucket{dim, row.Currency, key}
			group := a.groups[id]
			if group == nil {
				if key == "" {
					label = ""
				}
				group = &AnalysisGroup{Key: key, Label: label, Currency: row.Currency, Unattributed: []uuid.UUID{}}
				a.groups[id] = group
				a.result.Groups[dim] = append(a.result.Groups[dim], group)
			}
			direct := key != "" && len(keys) == 1
			if err := group.add(order, direct); err != nil {
				return err
			}
			if direct && order.Profit != nil {
				if units > maxJSONSafeInteger-group.VerifiedUnits {
					return errAnalysisLimit
				}
				group.VerifiedUnits += units
			} else if value, ok := allocated[dim][key]; ok {
				if !addAmount(&group.AllocatedProfit, value) {
					return errAnalysisLimit
				}
				group.AllocatedCount++
			}
		}
	}
	return nil
}

func (a *analysisBuilder) finish() *AnalysisResult {
	result := a.result
	for _, summary := range a.currencies {
		sort.Slice(summary.Days, func(i, j int) bool { return summary.Days[i].Date < summary.Days[j].Date })
		result.Overview = append(result.Overview, summary)
	}
	sort.Slice(result.Overview, func(i, j int) bool { return result.Overview[i].Currency < result.Overview[j].Currency })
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
	return result
}
