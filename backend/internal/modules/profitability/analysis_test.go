package profitability

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func verifiedExample(currency string, shopID uuid.UUID) OrderProfit {
	amount := func(value int64) MoneyComponent {
		return MoneyComponent{AmountMinor: int64Pointer(value), KnownAmountMinor: value, Status: ComponentAvailable, Currency: currency}
	}
	c := ProfitComponents{Revenue: amount(10000), ProductCost: amount(8700), Refund: amount(500), Freight: amount(900), PlatformFee: amount(100), Advertising: amount(0), WarehouseFee: amount(0)}
	c.ProductCost.Source = "fulfillment_cost_snapshot"
	c.Freight.Source = "carrier_freight_ledger"
	return OrderProfit{OrderID: uuid.New(), ShopID: &shopID, Platform: "manual", Status: StatusComplete, PaymentStatus: "paid", FulfillmentStatus: "fulfilled", Currency: currency, Components: c, EstimatedProfitMinor: int64Pointer(-200), EstimatedMarginBps: int64Pointer(-200)}
}

func TestAnalysisSeparatesCurrenciesAndCountsEachOrderOnce(t *testing.T) {
	shopID, product, sku, otherSKU := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	a, b, c, d := verifiedExample("CNY", shopID), verifiedExample("CNY", shopID), verifiedExample("JPY", shopID), verifiedExample("CNY", shopID)
	b.EstimatedProfitMinor = nil
	b.Status = StatusPending
	d.EstimatedProfitMinor = int64Pointer(0)
	d.Components.Freight.AmountMinor = int64Pointer(700)
	d.EstimatedMarginBps = int64Pointer(0)
	line := ProductCostLine{ProductID: &product, ProductSKUID: &sku}
	lines := map[uuid.UUID][]ProductCostLine{a.OrderID: {line, line}, b.OrderID: {line}, c.OrderID: {line, {ProductID: &product, ProductSKUID: &otherSKU}}, d.OrderID: {line}}
	got, err := aggregateAnalysis([]OrderProfit{a, b, c, d}, lines, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, dimension := range []string{"shop", "platform", "product", "sku"} {
		rows := got.Groups[dimension]
		if len(rows) < 2 {
			t.Fatalf("%s missing currency split: %+v", dimension, rows)
		}
		first := rows[0]
		if first.Currency != "CNY" || first.VerifiedCount != 2 || first.PendingCount != 1 || *first.Profit != -200 || *first.Revenue != 20000 || *first.Margin != -100 || len(first.OrderIDs) != 3 {
			t.Fatalf("%s: %+v", dimension, first)
		}
	}
	if *got.Orders[0].GrossMargin != 842 || got.Orders[1].Profit != nil || got.Orders[1].GrossMargin != nil || *got.Orders[3].Profit != 0 {
		t.Fatalf("order amounts: %+v", got.Orders)
	}
	if *got.Groups["product"][1].Profit != -200 || len(got.Groups["sku"]) != 3 {
		t.Fatal("single product, multiple SKUs must stay distinct")
	}
	for _, g := range got.Groups["sku"][1:] {
		if g.Profit != nil || g.Revenue != nil || g.PendingCount != 1 || len(g.Unattributed) != 1 {
			t.Fatalf("shared fees duplicated: %+v", g)
		}
	}
}

func TestAnalysisMixedProductsAndUnknownIDsRemainUnattributed(t *testing.T) {
	row := verifiedExample("JPY", uuid.New())
	a, b := uuid.New(), uuid.New()
	lines := map[uuid.UUID][]ProductCostLine{row.OrderID: {{ProductID: &a, ProductTitle: "same"}, {ProductID: &b, ProductTitle: "same"}, {ProductTitle: "same"}}}
	got, err := aggregateAnalysis([]OrderProfit{row}, lines, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups["product"]) != 3 || *got.Groups["shop"][0].Profit != -200 {
		t.Fatalf("wrong identities: %+v", got)
	}
	for _, g := range got.Groups["product"] {
		if g.Profit != nil || len(g.Unattributed) != 1 {
			t.Fatalf("mixed profit: %+v", g)
		}
	}
}

func TestAnalysisRequiresVerifiedEvidenceEvenWhenEstimateIsComplete(t *testing.T) {
	for name, change := range map[string]func(*OrderProfit){
		"quote":       func(o *OrderProfit) { o.Components.Freight.Source = "confirmed_local_freight_quote" },
		"catalog":     func(o *OrderProfit) { o.Components.ProductCost.Source = "current_supplier_catalog_estimate" },
		"unpaid":      func(o *OrderProfit) { o.PaymentStatus = "unpaid" },
		"cancelled":   func(o *OrderProfit) { o.OrderStatus = "cancelled" },
		"refund gap":  func(o *OrderProfit) { o.PaymentStatus = "refunded" },
		"missing fee": func(o *OrderProfit) { o.Components.Advertising.AmountMinor = nil },
		"currency":    func(o *OrderProfit) { o.Components.WarehouseFee.Currency = "USD" },
		"blocked":     func(o *OrderProfit) { o.Status = StatusBlocked },
	} {
		row := verifiedExample("CNY", uuid.New())
		change(&row)
		if got := analyzeOrder(row); got.PendingReason == "" || got.Profit != nil || got.GrossMargin != nil || got.Revenue != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if analysisRatio(-500, 0) != nil || *analysisRatio(maxJSONSafeInteger, maxJSONSafeInteger) != 10000 {
		t.Fatal("unsafe ratio")
	}
	g := AnalysisGroup{}
	order := analyzeOrder(verifiedExample("CNY", uuid.New()))
	order.Revenue = int64Pointer(maxJSONSafeInteger)
	if g.add(order, true) != nil || !errors.Is(g.add(order, true), errAnalysisLimit) {
		t.Fatal("unsafe aggregate must be rejected")
	}
}

func TestAnalysisIsBoundedBeforeFilteringAndNeverUsesListPagination(t *testing.T) {
	repo := &fakeRepository{orders: []OrderFact{{ID: uuid.New(), Currency: "CNY", TotalAmountText: "10"}, {ID: uuid.New(), Currency: "CNY", TotalAmountText: "10"}}}
	svc := Service{Repo: repo}
	result, err := svc.Analysis(context.Background(), 41, Scope{}, ListQuery{Page: 2, PageSize: 1})
	if err != nil || len(result.Orders) != 2 || result.Orders[0].Profit != nil {
		t.Fatalf("analysis: %+v %v", result, err)
	}
	result, err = svc.Analysis(context.Background(), 41, Scope{}, ListQuery{Status: StatusComplete})
	if err != nil || len(result.Orders) != 0 {
		t.Fatalf("status: %+v %v", result, err)
	}
	repo.orders = make([]OrderFact, maxExportRows+1)
	if _, err = svc.Analysis(context.Background(), 41, Scope{}, ListQuery{Status: StatusComplete}); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("cap: %v", err)
	}
}

// Exercise the evidence path from repository facts through the V6 calculation.
type analysisFreightReader map[uuid.UUID]FreightFeeFact

func (r analysisFreightReader) ListFreightFees(context.Context, int64, []uuid.UUID) (map[uuid.UUID]FreightFeeFact, error) {
	return r, nil
}

func TestAnalysisReconcilesOrderFactsBeforeClassifying(t *testing.T) {
	orderID, itemID, productID, skuID, shopID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	repo := &fakeRepository{
		orders:    []OrderFact{{ID: orderID, ShopID: &shopID, Platform: "manual", Currency: "CNY", TotalAmountText: "100.00", PaymentStatus: "paid", FulfillmentStatus: "fulfilled", Status: "shipped"}},
		items:     []OrderItemFact{{ID: itemID, OrderID: orderID, ProductID: &productID, ProductSKUID: &skuID, Quantity: 1}},
		snapshots: []OrderItemCostSnapshotFact{{ID: uuid.New(), OrderID: orderID, OrderItemID: itemID, ProductSKUID: skuID, Quantity: 1, OrderCurrency: "CNY", CostCurrency: "CNY", ResolutionStatus: "resolved", UnitCostMinor: int64Pointer(9000), LineCostMinor: int64Pointer(9000)}},
		freight:   []FreightFact{{OrderID: orderID, WaveID: uuid.New(), Currency: "CNY", AmountMinor: 200}},
	}
	svc := Service{Repo: repo,
		PlatformFees:    fakePlatformFeeReader{facts: map[uuid.UUID]PlatformFeeFact{orderID: {OrderID: orderID, ReconciliationID: uuid.New(), Status: "matched", Currency: "CNY", AmountMinor: 500}}},
		AdvertisingFees: fakeAdvertisingFeeReader{facts: map[uuid.UUID]AdvertisingFeeFact{orderID: {OrderID: orderID, AllocationID: uuid.New(), Status: "confirmed", Currency: "CNY", AmountMinor: 100}}},
		WarehouseFees:   fakeWarehouseFeeReader{facts: map[uuid.UUID]WarehouseFeeFact{orderID: {OrderID: orderID, SnapshotID: uuid.New(), Status: "confirmed", Currency: "CNY", AmountMinor: 100}}},
	}
	read := func() *AnalysisResult {
		t.Helper()
		got, err := svc.Analysis(context.Background(), 41, Scope{}, ListQuery{})
		if err != nil || len(got.Orders) != 1 {
			t.Fatalf("analysis: %+v %v", got, err)
		}
		return got
	}
	if row := read().Orders[0]; row.Profit != nil || row.PendingReason != "freight_bill" {
		t.Fatalf("local quote: %+v", row)
	}
	svc.FreightFees = analysisFreightReader{orderID: {OrderID: orderID, ChargeIDs: []uuid.UUID{uuid.New()}, AmountMinor: 400, Currency: "CNY", Status: "confirmed", ShipmentCount: 1, BilledShipmentCount: 1}}
	got := read()
	if group := got.Groups["product"][0]; group.Key != productID.String() || group.Profit == nil || *group.Profit != -100 || *got.Orders[0].GrossMargin != 1000 {
		t.Fatalf("carrier bill: %+v", group)
	}
	repo.snapshots = nil
	if row := read().Orders[0]; row.Profit != nil || row.PendingReason != "historical_cost_snapshot_missing" {
		t.Fatalf("missing snapshot: %+v", row)
	}
}

func aggregateAnalysis(rows []OrderProfit, lines map[uuid.UUID][]ProductCostLine, status string, at time.Time) (*AnalysisResult, error) {
	a := newAnalysis(at, ListQuery{})
	for _, row := range rows {
		if status == "" || row.Status == status {
			if err := a.add(row, lines[row.OrderID], nil, at); err != nil {
				return nil, err
			}
		}
	}
	return a.finish(), nil
}

func TestAllocationConservesFeesAndRejectsGaps(t *testing.T) {
	order := verifiedExample("CNY", uuid.New())
	skuA, skuB, itemA, itemB, product := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	a := ProductCostLine{OrderItemID: itemA, ProductID: &product, ProductSKUID: &skuA, Quantity: 1, LineCostMinor: int64Pointer(4000), Status: ComponentAvailable, CostBasis: "snapshot", Currency: "CNY", totalPriceText: "40.0000"}
	b := ProductCostLine{OrderItemID: itemB, ProductID: &product, ProductSKUID: &skuB, Quantity: 3, LineCostMinor: int64Pointer(4700), Status: ComponentAvailable, CostBasis: "snapshot", Currency: "CNY", totalPriceText: "60"}
	facts := []itemRefund{{OrderID: order.OrderID, ReturnID: uuid.New(), ItemID: itemB, SKUID: skuB, Amount: 500, Total: 500}}
	lines := []ProductCostLine{a, b}
	got, reason := allocateOrder(analyzeOrder(order), lines, facts)
	if len(got) != 2 || reason != "" || got[0].Fees.Freight != 225 || got[0].Fees.Refund != 0 || got[1].Fees.Refund != 500 || got[1].Fees.Platform != 60 || got[0].Profit+got[1].Profit != -200 {
		t.Fatalf("invalid split: %+v %s", got, reason)
	}
	for _, v := range []int64{0, 1, -1, 101, -101, maxJSONSafeInteger} {
		parts := apportion(v, got, false)
		if parts[0]+parts[1] != v {
			t.Fatalf("amount %d did not reconcile: %v", v, parts)
		}
	}
	for _, rule := range []string{"", allocationVersion} {
		summary := newAnalysis(time.Now(), ListQuery{Allocation: rule})
		if err := summary.add(order, lines, facts, time.Now()); err != nil {
			t.Fatal(err)
		}
		report := summary.finish()
		productGroup := report.Groups["product"][0]
		if productGroup.VerifiedUnits != 4 || *productGroup.Profit != -200 || productGroup.AllocatedProfit != nil {
			t.Fatalf("mixed SKUs must not inflate a single product: %+v", productGroup)
		}
		for _, group := range report.Groups["sku"] {
			if group.Profit != nil || group.PendingCount != 1 || (rule == "") != (group.AllocatedProfit == nil) {
				t.Fatalf("estimate included in verified amounts: %+v", group)
			}
		}
	}
	missing, reason := allocateOrder(analyzeOrder(order), lines, nil)
	if missing != nil || reason != "refund" {
		t.Fatal("refund attribution was fabricated")
	}
	facts[0].Total = 490
	if _, why := allocateOrder(analyzeOrder(order), lines, facts); why != "refund" {
		t.Fatal("inconsistent refund total")
	}
	lines[0].totalPriceText = "39.999"
	if _, why := allocateOrder(analyzeOrder(order), lines, facts); why != "revenue" {
		t.Fatal("rounded line amounts")
	}
}

func TestAllocationTieBreakAndMissingIDs(t *testing.T) {
	a, b := LineAllocation{ItemID: uuid.UUID{1}, Quantity: 1}, LineAllocation{ItemID: uuid.UUID{2}, Quantity: 1}
	if apportion(1, []LineAllocation{b, a}, true)[1] != 1 || apportion(-1, []LineAllocation{a, b}, true)[0] != -1 {
		t.Fatal("unstable odd-cent split")
	}
	if _, why := allocateOrder(analyzeOrder(verifiedExample("CNY", uuid.New())), make([]ProductCostLine, 2), nil); why != "attribution" {
		t.Fatal("missing item ids")
	}
}

func TestSummaryBatchesWithoutExposingOrdersAndRejectsOversize(t *testing.T) {
	repo := &fakeRepository{orders: make([]OrderFact, maxExportRows+1)}
	day := time.Date(2026, 12, 23, 23, 0, 0, 0, time.UTC)
	for i := range repo.orders {
		repo.orders[i] = OrderFact{ID: uuid.New(), Currency: "CNY", TotalAmountText: "1.11", CreatedAt: day}
	}
	next := day.Add(time.Hour)
	repo.orders[0].OrderedAt = &next
	repo.orders[1].TotalAmountText = "invalid"
	svc := Service{Repo: repo}
	report, err := svc.Analysis(context.Background(), 41, Scope{}, ListQuery{AnalysisMode: "overview"})
	if err != nil || len(report.Orders) != 0 || len(report.Groups["platform"]) != 0 || len(report.Overview) != 1 {
		t.Fatalf("summary: %v", err)
	}
	s := report.Overview[0]
	if s.Profit != nil || s.PendingCount != 5001 || s.UnknownRevenueCount != 1 || *s.PendingRevenue != 555000 || *s.CompleteBps != 0 || s.GapCounts["productCost"] != 5001 || s.GapCounts["freight"] != 5001 || len(s.Days) != 2 || s.Days[1].PendingCount != 1 {
		t.Fatalf("invalid totals: %+v", s)
	}
	repo.orders = make([]OrderFact, maxOverviewRows+1)
	if _, err = svc.Analysis(context.Background(), 41, Scope{}, ListQuery{AnalysisMode: "overview"}); !errors.Is(err, errAnalysisLimit) {
		t.Fatal("summary was truncated")
	}
}

func TestOverviewNeverCountsSimulatedOrMismatchedAmounts(t *testing.T) {
	row := verifiedExample("USD", uuid.New())
	other := verifiedExample("JPY", uuid.New())
	bad := verifiedExample("USD", uuid.New())
	bad.Status = StatusMismatch
	bad.Components.PlatformFee.Status = ComponentMismatch
	bad.Issues = []Issue{{Code: "platform_fee_currency_mismatch"}}
	result, err := aggregateAnalysis([]OrderProfit{row, other, bad}, nil, "", time.Now())
	if err != nil || len(result.Overview) != 2 {
		t.Fatalf("overview: %+v %v", result, err)
	}
	usd := result.Overview[1]
	if usd.Currency != "USD" || *usd.Profit != -200 || usd.Fees.Platform != 100 || *usd.CompleteBps != 5000 || *usd.PendingRevenue != 10000 || usd.GapCounts["currency"] != 1 || usd.GapCounts["platformFee"] != 1 {
		t.Fatalf("unexpected summary: %+v", usd)
	}
}
