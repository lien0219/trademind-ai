package procurement

import (
	"math"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type orderFacts struct {
	received                  map[uuid.UUID]int
	returned                  int
	firstReceipt, lastReceipt time.Time
	inconsistent              bool
	invalidReturn             bool
}

// Validate each receipt against the original warehouse, order line and SKU.
// Returns are grouped separately so a split return never multiplies receipts.
func purchaseFacts(tx *gorm.DB, tenantID int64, orders []PurchaseOrder, now time.Time) (map[uuid.UUID]*orderFacts, error) {
	ids := make([]uuid.UUID, 0, len(orders))
	facts := make(map[uuid.UUID]*orderFacts, len(orders))
	for i := range orders {
		id := orders[i].ID
		ids = append(ids, id)
		facts[id] = &orderFacts{received: make(map[uuid.UUID]int)}
	}
	receipts, err := tx.Table("goods_receipts AS g").
		Joins(`LEFT JOIN goods_receipt_items i ON i.goods_receipt_id=g.id AND i.tenant_id=g.tenant_id`).
		Joins(`LEFT JOIN purchase_order_items l ON l.id=i.purchase_order_item_id AND l.tenant_id=g.tenant_id AND l.purchase_order_id=g.purchase_order_id AND l.product_sku_id=i.product_sku_id`).
		Joins(`JOIN purchase_orders po ON po.id=g.purchase_order_id AND po.tenant_id=g.tenant_id`).
		Where("g.tenant_id=? AND g.purchase_order_id IN ?", tenantID, ids).
		Select(`g.purchase_order_id, g.received_at, l.id, COALESCE(i.quantity,0), g.warehouse_id=po.warehouse_id`).Rows()
	if err != nil {
		return nil, err
	}
	defer receipts.Close()
	for receipts.Next() {
		var id uuid.UUID
		var at time.Time
		var item uuid.NullUUID
		var qty int
		var warehouseMatches bool
		if err := receipts.Scan(&id, &at, &item, &qty, &warehouseMatches); err != nil {
			return nil, err
		}
		f := facts[id]
		if !warehouseMatches || !item.Valid || qty <= 0 || qty > maxQuantity || at.IsZero() || f.received[item.UUID] > maxQuantity-qty {
			f.inconsistent = true
			continue
		}
		f.received[item.UUID] += qty
		if f.firstReceipt.IsZero() || at.Before(f.firstReceipt) {
			f.firstReceipt = at
		}
		if at.After(f.lastReceipt) {
			f.lastReceipt = at
		}
	}
	if err := receipts.Err(); err != nil {
		return nil, err
	}
	if err := receipts.Close(); err != nil {
		return nil, err
	}
	type completedReturn struct {
		PurchaseOrderID  uuid.UUID
		Quantity         int
		OriginalQuantity int
		Invalid          int
	}
	var returns []completedReturn
	// Each return row must consume the exact original receipt. Do not count
	// reservations made by drafts or pending approvals as physical returns.
	err = tx.Table("purchase_returns AS r").
		Select(`r.purchase_order_id, COALESCE(SUM(i.quantity),0) AS quantity, COALESCE(gri.quantity,0) AS original_quantity,
            MAX(CASE WHEN i.quantity IS NULL OR i.quantity <= 0 OR r.completed_at IS NULL OR g.id IS NULL
              OR r.supplier_id<>po.supplier_id OR r.warehouse_id<>po.warehouse_id
              OR r.completed_at<g.received_at OR r.completed_at > ? THEN 1 ELSE 0 END) AS invalid`, now).
		Joins(`JOIN purchase_orders po ON po.id=r.purchase_order_id AND po.tenant_id=r.tenant_id`).
		Joins(`LEFT JOIN purchase_return_items i ON i.purchase_return_id=r.id AND i.tenant_id=r.tenant_id`).
		Joins(`LEFT JOIN goods_receipt_items gri ON gri.id=i.goods_receipt_item_id AND gri.tenant_id=r.tenant_id AND gri.purchase_order_item_id=i.purchase_order_item_id AND gri.product_sku_id=i.product_sku_id`).
		Joins(`LEFT JOIN goods_receipts g ON g.id=gri.goods_receipt_id AND g.tenant_id=r.tenant_id AND g.purchase_order_id=r.purchase_order_id AND g.warehouse_id=r.warehouse_id`).
		Where("r.tenant_id=? AND r.purchase_order_id IN ? AND r.status=? AND r.deleted_at IS NULL", tenantID, ids, ReturnStatusCompleted).
		Group("r.purchase_order_id, i.goods_receipt_item_id, gri.quantity").Scan(&returns).Error
	if err != nil {
		return nil, err
	}
	for _, row := range returns {
		f := facts[row.PurchaseOrderID]
		if row.Invalid != 0 || row.Quantity <= 0 || row.Quantity > row.OriginalQuantity || f.returned > maxOrderItems*maxQuantity-row.Quantity {
			f.invalidReturn = true
			continue
		}
		f.returned += row.Quantity
	}
	return facts, nil
}

func (f *orderFacts) issue(order *PurchaseOrder, currency string, progress *ReceiptProgress, now time.Time) string {
	if progress == nil || f == nil || f.inconsistent {
		return "receipt_mismatch"
	}
	if f.invalidReturn || f.returned > progress.Received {
		return "return_mismatch"
	}
	if order.ApprovedAt == nil || order.ApprovedAt.IsZero() || order.ApprovedAt.After(now) || order.ApprovedAt.Before(order.CreatedAt) {
		return "invalid_approval_time"
	}
	if !f.firstReceipt.IsZero() && (f.firstReceipt.Before(*order.ApprovedAt) || f.lastReceipt.After(now)) {
		return "invalid_receipt_time"
	}
	if len(currency) != 3 {
		return "invalid_currency"
	}
	for _, ch := range currency {
		if ch < 'A' || ch > 'Z' {
			return "invalid_currency"
		}
	}
	var total int64
	for _, line := range order.Items {
		if line.UnitCostMinor < 0 || line.UnitCostMinor > maxUnitCost || line.LineAmountMinor != int64(line.Quantity)*line.UnitCostMinor || line.LineAmountMinor > math.MaxInt64-total {
			return "amount_mismatch"
		}
		if line.ReceivedQuantity != f.received[line.ID] {
			return "receipt_mismatch"
		}
		total += line.LineAmountMinor
	}
	if total != order.TotalAmountMinor {
		return "amount_mismatch"
	}
	return ""
}
