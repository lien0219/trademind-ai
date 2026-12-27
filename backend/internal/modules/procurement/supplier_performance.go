package procurement

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/supplier"
	"gorm.io/gorm"
)

const supplierSampleLimit = 100

var errSupplierAbsent = errors.New("supplier not found")

type SupplierPerformance struct {
	SupplierID   uuid.UUID               `json:"supplierId"`
	SampleSize   int                     `json:"sampleSize"`
	HasMore      bool                    `json:"hasMore"`
	Currencies   []SupplierCurrencyStats `json:"currencies"`
	PriceChanges []SupplierPriceChange   `json:"priceChanges"`
	Excluded     []ExcludedPurchase      `json:"excluded"`
}

type SupplierCurrencyStats struct {
	Currency   string `json:"currency"`
	OrderCount int    `json:"orderCount"`
	// A sum of several valid orders can exceed both int64 and JS safe integers.
	AmountMinor         string `json:"amountMinor"`
	Ordered             int64  `json:"ordered"`
	Received            int64  `json:"received"`
	Outstanding         int64  `json:"outstanding"`
	Returned            int64  `json:"returned"`
	ReturnRateBps       *int   `json:"returnRateBps,omitempty"`
	FullyReceived       int    `json:"fullyReceived"`
	AverageReceiptHours *int64 `json:"averageReceiptHours,omitempty"`
}

type ExcludedPurchase struct {
	Reason          string    `json:"reason"`
	ID              uuid.UUID `json:"id"`
	PurchaseOrderNo string    `json:"purchaseOrderNo"`
}

type SupplierPriceChange struct {
	ProductSKUID          uuid.UUID `json:"productSkuId"`
	SKUCode               string    `json:"skuCode,omitempty"`
	SKUName               string    `json:"skuName,omitempty"`
	Currency              string    `json:"currency"`
	OrderID               uuid.UUID `json:"orderId"`
	OrderNo               string    `json:"orderNo"`
	UnitCostMinor         int64     `json:"unitCostMinor"`
	PreviousOrderID       uuid.UUID `json:"previousOrderId"`
	PreviousOrderNo       string    `json:"previousOrderNo"`
	PreviousUnitCostMinor int64     `json:"previousUnitCostMinor"`
}

// SupplierPerformance reads a bounded, consistent sample. Current catalogue
// lead times and quotes are not historical promises or purchasing facts.
func (s *Service) SupplierPerformance(ctx context.Context, tenantID int64, supplierID uuid.UUID) (*SupplierPerformance, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if tenantID < 0 || supplierID == uuid.Nil {
		return nil, ErrInvalidInput
	}
	out := &SupplierPerformance{
		SupplierID: supplierID, Currencies: []SupplierCurrencyStats{},
		PriceChanges: []SupplierPriceChange{}, Excluded: []ExcludedPurchase{},
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&supplier.Supplier{}).Where("tenant_id = ? AND id = ?", tenantID, supplierID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return errSupplierAbsent
		}
		var orders []PurchaseOrder
		err := tx.Where("tenant_id = ? AND supplier_id = ? AND status IN ?", tenantID, supplierID, []string{StatusApproved, StatusPartiallyReceived, StatusReceived, StatusClosed}).
			Order("CASE WHEN approved_at IS NULL THEN 1 ELSE 0 END, approved_at DESC, id DESC").Limit(supplierSampleLimit+1).
			Preload("Items", "tenant_id = ?", tenantID).Find(&orders).Error
		if err != nil {
			return err
		}
		if len(orders) > supplierSampleLimit {
			out.HasMore = true
			orders = orders[:supplierSampleLimit]
		}
		out.SampleSize = len(orders)
		if len(orders) == 0 {
			return nil
		}
		now := time.Now().UTC()
		facts, err := purchaseFacts(tx, tenantID, orders, now)
		if err != nil {
			return err
		}
		out.summarize(orders, facts, now)
		return out.loadPriceLabels(ctx, tx, tenantID)
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type currencyTotals struct {
	SupplierCurrencyStats
	amount         big.Int
	receiptSeconds int64
}

func (out *SupplierPerformance) summarize(orders []PurchaseOrder, facts map[uuid.UUID]*orderFacts, now time.Time) {
	groups := make(map[string]*currencyTotals)
	type priceKey struct {
		currency string
		sku      uuid.UUID
	}
	type quote struct {
		order *PurchaseOrder
		price int64
	}
	prices := make(map[priceKey][]quote)
	for i := range orders {
		order := &orders[i]
		f := facts[order.ID]
		progress := receiptProgress(order, now)
		currency := strings.ToUpper(strings.TrimSpace(order.Currency))
		if reason := f.issue(order, currency, progress, now); reason != "" {
			out.Excluded = append(out.Excluded, ExcludedPurchase{ID: order.ID, PurchaseOrderNo: order.PurchaseOrderNo, Reason: reason})
			continue
		}
		totals := groups[currency]
		if totals == nil {
			totals = &currencyTotals{}
			totals.Currency = currency
			groups[currency] = totals
		}
		totals.OrderCount++
		totals.amount.Add(&totals.amount, big.NewInt(order.TotalAmountMinor))
		totals.Ordered += int64(progress.Ordered)
		totals.Received += int64(progress.Received)
		totals.Outstanding += int64(progress.Outstanding)
		totals.Returned += int64(f.returned)
		if order.Status == StatusReceived {
			totals.FullyReceived++
			totals.receiptSeconds += f.lastReceipt.Unix() - order.ApprovedAt.Unix()
		}
		for _, line := range order.Items {
			key := priceKey{currency, line.ProductSKUID}
			if len(prices[key]) < 3 {
				prices[key] = append(prices[key], quote{order, line.UnitCostMinor})
			}
		}
	}
	for _, t := range groups {
		t.AmountMinor = t.amount.String()
		if t.Received > 0 {
			rate := int((t.Returned*10000 + t.Received/2) / t.Received)
			t.ReturnRateBps = &rate
		}
		if t.FullyReceived > 0 {
			divisor := int64(t.FullyReceived) * 3600
			hours := (t.receiptSeconds + divisor/2) / divisor
			t.AverageReceiptHours = &hours
		}
		out.Currencies = append(out.Currencies, t.SupplierCurrencyStats)
	}
	sort.Slice(out.Currencies, func(i, j int) bool { return out.Currencies[i].Currency < out.Currencies[j].Currency })
	// A gap could hide the actual prior price. Do not silently compare across it.
	if len(out.Excluded) > 0 {
		return
	}
	for key, pair := range prices {
		if len(pair) < 2 || pair[0].price == pair[1].price ||
			pair[0].order.ApprovedAt.Equal(*pair[1].order.ApprovedAt) ||
			(len(pair) > 2 && pair[1].order.ApprovedAt.Equal(*pair[2].order.ApprovedAt)) {
			continue
		}
		current, previous := pair[0], pair[1]
		out.PriceChanges = append(out.PriceChanges, SupplierPriceChange{
			ProductSKUID: key.sku, Currency: key.currency,
			OrderID: current.order.ID, OrderNo: current.order.PurchaseOrderNo, UnitCostMinor: current.price,
			PreviousOrderID: previous.order.ID, PreviousOrderNo: previous.order.PurchaseOrderNo, PreviousUnitCostMinor: previous.price,
		})
	}
	sort.Slice(out.PriceChanges, func(i, j int) bool {
		a, b := out.PriceChanges[i], out.PriceChanges[j]
		if a.Currency != b.Currency {
			return a.Currency < b.Currency
		}
		return a.ProductSKUID.String() < b.ProductSKUID.String()
	})
}

func (out *SupplierPerformance) loadPriceLabels(ctx context.Context, tx *gorm.DB, tenantID int64) error {
	// Reuse the tenant-scoped SKU lookup in bounded groups, never per-row queries.
	for start := 0; start < len(out.PriceChanges); start += 500 {
		changes := out.PriceChanges[start:min(start+500, len(out.PriceChanges))]
		lines := make([]PurchaseOrderItem, len(changes))
		for i, c := range changes {
			lines[i].ProductSKUID = c.ProductSKUID
		}
		if err := enrichPurchaseOrderItems(ctx, tx, tenantID, lines); err != nil {
			return err
		}
		for i, row := range lines {
			changes[i].SKUCode = row.SKUCode
			changes[i].SKUName = row.SKUName
		}
	}
	return nil
}
