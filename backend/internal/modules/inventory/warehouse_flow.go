package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	FlowVerified       = "verified"
	FlowShort          = "short_history"
	FlowMismatch       = "ledger_gap"
	flowChunk          = 400
	maxFlowUnits int64 = 10_000_000_000
)

// WarehouseFlow describes gross physical activity, not revenue or net sales.
// Quantities are usable only for verified windows. AverageOnHand is time-weighted.
type WarehouseFlow struct {
	State                                  string
	Outbound, SalesReturns, RefundRestores int64
	AverageOnHand                          float64
	ContinuouslyStocked                    bool
}

type flowOpening struct {
	ProductSKUID                       uuid.UUID `gorm:"column:product_sku_id"`
	Opening, Anchors, Changes, Invalid int64
}

type flowState struct {
	WarehouseFlow
	cursor      time.Time
	onHand      int64
	unitSeconds float64
	balance     WarehouseStockBalance
}

// ReadWarehouseFlows uses the caller's consistent read transaction. Never creates
// balances or backfills effects. Historical movements are reduced in SQL and only
// the selected window is streamed. No per-SKU queries or order data in the result.
func ReadWarehouseFlows(ctx context.Context, db *gorm.DB, tenantID int64, wh uuid.UUID, ids []uuid.UUID, days int, end time.Time) (map[uuid.UUID]WarehouseFlow, error) {
	if db == nil || tenantID < 0 || wh == uuid.Nil || (days != 7 && days != 30 && days != 90) || end.IsZero() {
		return nil, fmt.Errorf("invalid warehouse flow scope")
	}
	result := make(map[uuid.UUID]WarehouseFlow, len(ids))
	end = end.UTC()
	start := end.Add(-time.Duration(days) * 24 * time.Hour)
	for first := 0; first < len(ids); first += flowChunk {
		batch := ids[first:min(first+flowChunk, len(ids))]
		if err := readFlowChunk(db.WithContext(ctx), tenantID, wh, batch, start, end, result); err != nil {
			return nil, fmt.Errorf("read warehouse flows: %w", err)
		}
	}
	return result, nil
}

func readFlowChunk(db *gorm.DB, tenantID int64, wh uuid.UUID, ids []uuid.UUID, start, end time.Time, result map[uuid.UUID]WarehouseFlow) error {
	var balances []WarehouseStockBalance
	if err := db.Where("tenant_id = ? AND warehouse_id = ? AND product_sku_id IN ?", tenantID, wh, ids).Find(&balances).Error; err != nil {
		return err
	}
	eligible := make([]uuid.UUID, 0, len(ids))
	states := make(map[uuid.UUID]*flowState, len(ids))
	for _, id := range ids {
		result[id] = WarehouseFlow{State: FlowShort}
	}
	for _, b := range balances {
		if b.InTransit < 0 || b.Version < 1 || b.OnHand < 0 || int64(b.OnHand) > maxFlowUnits || b.Reserved < 0 || b.Damaged < 0 || b.Reserved > b.OnHand-b.Damaged {
			result[b.ProductSKUID] = WarehouseFlow{State: FlowMismatch}
			continue
		}
		if b.CreatedAt.IsZero() || b.CreatedAt.After(start) {
			continue
		}
		initial := FlowShort
		if b.Version > 1 || b.OnHand != 0 {
			initial = FlowMismatch // No corresponding movement at all would contradict this balance.
		}
		states[b.ProductSKUID] = &flowState{balance: b, cursor: start, WarehouseFlow: WarehouseFlow{State: initial, ContinuouslyStocked: true}}
		eligible = append(eligible, b.ProductSKUID)
	}
	if len(eligible) == 0 {
		return nil
	}
	openings, err := flowOpenings(db, tenantID, wh, eligible, start, end)
	if err != nil {
		return err
	}
	for _, o := range openings {
		state := states[o.ProductSKUID]
		switch {
		case o.Invalid != 0 || o.Changes != int64(state.balance.Version)-1 || o.Opening < 0 || o.Opening > maxFlowUnits:
			state.State = FlowMismatch
		case o.Anchors > 0:
			state.State = FlowVerified
			state.onHand = o.Opening
		default:
			state.State = FlowShort
		}
	}
	if err := readFlowMovements(db, tenantID, wh, eligible, start, end, states); err != nil {
		return err
	}
	// Check the reverse link too. A success without a movement (including
	// legacy successes of unknown warehouse) is missing evidence, not zero demand.
	var missing []struct {
		ProductSKUID uuid.UUID `gorm:"column:product_sku_id"`
	}
	err = db.Table("order_inventory_effects AS e").Select("DISTINCT e.product_sku_id").
		Where("e.tenant_id = ? AND e.product_sku_id IN ? AND (e.warehouse_id IN ? OR e.warehouse_id IS NULL)", tenantID, eligible, []uuid.UUID{wh, uuid.Nil}).
		Where("e.created_at >= ? AND e.created_at < ? AND e.status = ? AND e.effect_type IN ?", start, end, InventoryEffectSuccess, []string{EffectTypeDeduct, EffectTypeRestore}).
		Where(`NOT EXISTS (SELECT 1 FROM inventory_movements m WHERE m.tenant_id=e.tenant_id AND m.warehouse_id=e.warehouse_id
            AND m.product_sku_id=e.product_sku_id AND m.product_id=e.product_id AND m.source_type='order_item' AND m.source_id=e.order_item_id
            AND m.movement_type = CASE WHEN e.effect_type=? THEN ? ELSE ? END)`, EffectTypeDeduct, MovementOrderDeduct, MovementOrderRestore).
		Scan(&missing).Error
	if err != nil {
		return err
	}
	for _, row := range missing {
		states[row.ProductSKUID].State = FlowMismatch
	}
	for id, state := range states {
		if state.State == FlowVerified && state.onHand != int64(state.balance.OnHand) {
			state.State = FlowMismatch
		}
		if state.State != FlowVerified {
			result[id] = WarehouseFlow{State: state.State}
			continue
		}
		state.advance(end)
		state.AverageOnHand = state.unitSeconds / end.Sub(start).Seconds()
		result[id] = state.WarehouseFlow
	}
	return nil
}

// A net sum alone can hide compensating gaps before the window. Validate
// the on-hand chain, including its zero origin, before using the opening.
// Legacy import creates version 1. Receiving a transfer also increments the
// source version when clearing in-transit, without another physical outflow.
func flowOpenings(db *gorm.DB, tenantID int64, wh uuid.UUID, ids []uuid.UUID, start, end time.Time) ([]flowOpening, error) {
	var openings []flowOpening
	err := db.Raw(`WITH history AS (
        SELECT tenant_id, warehouse_id, product_id, product_sku_id, movement_type,
            quantity, before_on_hand, after_on_hand, created_at, source_type, source_id,
            LAG(after_on_hand) OVER (PARTITION BY product_sku_id ORDER BY created_at, id) AS previous_on_hand
        FROM inventory_movements
        WHERE tenant_id = ? AND warehouse_id = ? AND product_sku_id IN ?
    )
    SELECT m.product_sku_id,
        SUM(CASE WHEN m.created_at < ? THEN m.after_on_hand - m.before_on_hand ELSE 0 END) AS opening,
        COUNT(CASE WHEN m.created_at < ? THEN 1 END) AS anchors,
        COUNT(*) - COUNT(CASE WHEN m.movement_type = ? THEN 1 END) + COUNT(t.id) AS changes,
        COUNT(CASE WHEN m.product_id <> sk.product_id OR m.created_at IS NULL OR m.created_at >= ?
            OR m.before_on_hand <> COALESCE(m.previous_on_hand, 0) OR m.after_on_hand NOT BETWEEN 0 AND ?
            OR (m.movement_type = ? AND (m.previous_on_hand IS NOT NULL OR m.source_type <> 'legacy_stock'))
            OR m.after_on_hand - m.before_on_hand <> CASE WHEN m.movement_type IN (?, ?) THEN 0 ELSE m.quantity END
            THEN 1 END) AS invalid
    FROM history m
    JOIN product_skus sk ON sk.id = m.product_sku_id
    JOIN products p ON p.id = sk.product_id AND p.tenant_id = m.tenant_id AND p.deleted_at IS NULL
    LEFT JOIN warehouse_transfers t ON m.movement_type = ? AND t.id = m.source_id
        AND t.source_warehouse_id = m.warehouse_id AND t.tenant_id = m.tenant_id AND t.status = ? AND t.deleted_at IS NULL
    GROUP BY m.product_sku_id`, tenantID, wh, ids, start, start, MovementLegacyImport, end, maxFlowUnits,
		MovementLegacyImport, MovementOrderReserve, MovementOrderRelease, MovementTransferDispatch, TransferReceived).Scan(&openings).Error
	return openings, err
}

func (s *flowState) advance(to time.Time) {
	seconds := to.Sub(s.cursor).Seconds()
	if seconds > 0 && s.onHand == 0 {
		s.ContinuouslyStocked = false
	}
	s.unitSeconds += float64(s.onHand) * seconds
	s.cursor = to
}

func readFlowMovements(db *gorm.DB, tenantID int64, wh uuid.UUID, ids []uuid.UUID, start, end time.Time, states map[uuid.UUID]*flowState) error {
	rows, err := db.Table("inventory_movements AS m").
		Select(`m.product_sku_id, m.movement_type, m.quantity, m.before_on_hand, m.after_on_hand, m.created_at,
            m.source_type, m.source_id, m.business_event_key, e.order_id, COALESCE(e.quantity,0)`).
		Joins(`LEFT JOIN order_inventory_effects e ON e.tenant_id=m.tenant_id AND e.warehouse_id=m.warehouse_id
            AND e.product_sku_id=m.product_sku_id AND e.product_id=m.product_id AND e.order_item_id=m.source_id AND e.status=?
            AND ((m.movement_type=? AND e.effect_type=?) OR (m.movement_type=? AND e.effect_type=?))`,
			InventoryEffectSuccess, MovementOrderDeduct, EffectTypeDeduct, MovementOrderRestore, EffectTypeRestore).
		Where("m.tenant_id = ? AND m.warehouse_id = ? AND m.product_sku_id IN ? AND m.created_at >= ? AND m.created_at < ?", tenantID, wh, ids, start, end).
		Order("m.product_sku_id, m.created_at, m.id").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sku, source uuid.UUID
		var order uuid.NullUUID
		var qty, before, after, effectQty int64
		var at time.Time
		var kind, sourceType, event string
		if err := rows.Scan(&sku, &kind, &qty, &before, &after, &at, &sourceType, &source, &event, &order, &effectQty); err != nil {
			return err
		}
		state := states[sku]
		if state.State != FlowVerified {
			continue
		}
		if at.Before(state.cursor) || before != state.onHand || after < 0 || after > maxFlowUnits || !state.record(kind, qty, after-before, sourceType, order, source, sku, effectQty, event) {
			state.State = FlowMismatch
			continue
		}
		state.advance(at)
		state.onHand = after
	}
	return rows.Err()
}

func (s *flowState) record(kind string, qty, delta int64, sourceType string, order uuid.NullUUID, source, sku uuid.UUID, effectQty int64, event string) bool {
	if kind == MovementOrderReserve || kind == MovementOrderRelease {
		return delta == 0
	}
	if qty != delta {
		return false
	}
	switch kind {
	case MovementOrderDeduct, MovementOrderRestore:
		if !order.Valid || order.UUID == uuid.Nil || source == uuid.Nil || sourceType != "order_item" || effectQty <= 0 {
			return false
		}
		if kind == MovementOrderDeduct {
			if qty != -effectQty || event != orderInventoryEventKey(EffectTypeDeduct, order.UUID, source, sku) {
				return false
			}
			s.Outbound += effectQty
		} else {
			if qty != effectQty || event != orderInventoryEventKey(EffectTypeRestore, order.UUID, source, sku) {
				return false
			}
			s.RefundRestores += effectQty
		}
	case MovementSalesReturn:
		if qty <= 0 || source == uuid.Nil || sourceType != "sales_return" {
			return false
		}
		s.SalesReturns += qty
	case MovementPurchaseReceipt, MovementTransferReceive:
		return qty > 0
	case MovementPurchaseReturn, MovementTransferDispatch:
		return qty < 0
	case MovementManualAdjust, MovementStocktakeAdjust:
		return true
	default:
		return false
	}
	return s.Outbound <= maxFlowUnits && s.RefundRestores <= maxFlowUnits && s.SalesReturns <= maxFlowUnits
}
