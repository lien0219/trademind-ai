package inventory

import (
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"gorm.io/gorm"
)

func TestWarehouseFlowMatchesGrossDeductionAndSeparatesReturns(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&product.Product{}, &product.ProductSKU{}, &WarehouseStockBalance{}, &InventoryMovement{}, &OrderInventoryEffect{}, &WarehouseTransfer{}))
	end := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	start := end.Add(-30 * 24 * time.Hour)
	wh, sku, prod, order, item := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, db.Create(&product.Product{Base: model.Base{ID: prod}, TenantID: 1, Status: product.StatusDraft}).Error)
	require.NoError(t, db.Create(&product.ProductSKU{HardDeleteBase: model.HardDeleteBase{ID: sku}, ProductID: prod}).Error)
	balance := WarehouseStockBalance{HardDeleteBase: model.HardDeleteBase{CreatedAt: start.Add(-time.Hour)}, TenantID: 1, WarehouseID: wh, ProductSKUID: sku, OnHand: 20, Version: 6}
	require.NoError(t, db.Create(&balance).Error)
	movement := func(at time.Time, kind string, before, after, qty int, source string, id uuid.UUID, key string) {
		m := InventoryMovement{HardDeleteBase: model.HardDeleteBase{CreatedAt: at}, TenantID: 1, WarehouseID: wh, ProductID: prod, ProductSKUID: sku, MovementType: kind, Quantity: qty, BeforeOnHand: before, AfterOnHand: after, SourceType: source, SourceID: id, BusinessEventKey: key}
		require.NoError(t, db.Create(&m).Error)
	}
	movement(start.Add(-time.Hour), MovementLegacyImport, 0, 20, 20, "legacy_stock", uuid.New(), legacyImportEventKey(1, sku))
	movement(start, MovementOrderReserve, 20, 20, 6, "order_item", item, "reserve")
	movement(start.Add(15*24*time.Hour), MovementOrderDeduct, 20, 14, -6, "order_item", item, orderInventoryEventKey(EffectTypeDeduct, order, item, sku))
	movement(start.Add(20*24*time.Hour), MovementSalesReturn, 14, 16, 2, "sales_return", uuid.New(), "sales-return")
	movement(start.Add(25*24*time.Hour), MovementPurchaseReturn, 16, 14, -2, "purchase_return", uuid.New(), "purchase-return")
	movement(start.Add(29*24*time.Hour), MovementOrderRestore, 14, 20, 6, "order_item", item, orderInventoryEventKey(EffectTypeRestore, order, item, sku))
	effect := func(typ string, qty int, at time.Time) OrderInventoryEffect {
		e := OrderInventoryEffect{HardDeleteBase: model.HardDeleteBase{CreatedAt: at}, TenantID: 1, WarehouseID: &wh, ProductID: &prod, ProductSKUID: sku, OrderID: order, OrderItemID: item, Status: InventoryEffectSuccess, EffectType: typ, Quantity: qty}
		require.NoError(t, db.Create(&e).Error)
		return e
	}
	deduct := effect(EffectTypeDeduct, 6, start.Add(15*24*time.Hour))
	effect(EffectTypeRestore, 6, start.Add(29*24*time.Hour))
	read := func(days int) WarehouseFlow {
		flows, err := ReadWarehouseFlows(t.Context(), db, 1, wh, []uuid.UUID{sku}, days, end)
		require.NoError(t, err)
		return flows[sku]
	}
	flow := read(30)
	require.Equal(t, FlowVerified, flow.State)
	require.Equal(t, int64(6), flow.Outbound)
	require.Equal(t, int64(2), flow.SalesReturns)
	require.Equal(t, int64(6), flow.RefundRestores)
	require.InDelta(t, 526.0/30, flow.AverageOnHand, 0.00001)
	require.Equal(t, FlowShort, read(90).State)
	week := read(7)
	require.Equal(t, FlowVerified, week.State)
	require.Zero(t, week.Outbound)
	other, err := ReadWarehouseFlows(t.Context(), db, 2, wh, []uuid.UUID{sku}, 30, end)
	require.NoError(t, err)
	require.NotEqual(t, FlowVerified, other[sku].State)
	// Compensating discontinuities before the selected week must not cancel out.
	changeOpening := func(before, after int) {
		require.NoError(t, db.Model(&InventoryMovement{}).Where("movement_type = ?", MovementSalesReturn).
			Updates(map[string]any{"before_on_hand": before, "after_on_hand": after}).Error)
	}
	changeOpening(10, 12)
	require.Equal(t, FlowMismatch, read(7).State)
	changeOpening(14, 16)
	require.Equal(t, FlowVerified, read(7).State)
	orphan := OrderInventoryEffect{HardDeleteBase: model.HardDeleteBase{CreatedAt: end.Add(-time.Hour)}, TenantID: 1, WarehouseID: &wh, ProductID: &prod, ProductSKUID: sku, OrderID: uuid.New(), OrderItemID: uuid.New(), Status: InventoryEffectSuccess, EffectType: EffectTypeDeduct, Quantity: 1}
	require.NoError(t, db.Create(&orphan).Error)
	require.Equal(t, FlowMismatch, read(7).State)
	require.NoError(t, db.Delete(&orphan).Error)
	require.NoError(t, db.Model(&deduct).Update("quantity", 7).Error)
	require.Equal(t, FlowMismatch, read(30).State)
	require.NoError(t, db.Model(&deduct).Update("quantity", 6).Error)
	require.NoError(t, db.Where("movement_type = ?", MovementOrderDeduct).Delete(&InventoryMovement{}).Error)
	require.Equal(t, FlowMismatch, read(30).State)
}

func TestWarehouseFlowTransferReceiptIsNotAnotherOutflow(t *testing.T) {
	svc, _, sku, source, target := newTransferFixture(t)
	db := svc.DB
	require.NoError(t, db.AutoMigrate(&OrderInventoryEffect{}))
	ctx := t.Context()
	transfer, err := svc.CreateWarehouseTransfer(ctx, 7, nil, CreateWarehouseTransferBody{
		IdempotencyKey: "flow-transfer-create", SourceWarehouseID: source.ID, TargetWarehouseID: target.ID,
		Items: []CreateWarehouseTransferItem{{ProductSKUID: sku.ID, Quantity: 4}},
	})
	require.NoError(t, err)
	_, err = svc.SubmitWarehouseTransfer(ctx, 7, transfer.ID, nil, WarehouseTransferActionBody{ExpectedRevision: 1, IdempotencyKey: transferActionKey("submit")})
	require.NoError(t, err)
	_, err = svc.ApproveWarehouseTransfer(ctx, 7, transfer.ID, nil, WarehouseTransferActionBody{ExpectedRevision: 2, IdempotencyKey: transferActionKey("approve")})
	require.NoError(t, err)
	_, err = svc.DispatchWarehouseTransfer(ctx, 7, transfer.ID, nil, WarehouseTransferActionBody{ExpectedRevision: 3, IdempotencyKey: transferActionKey("dispatch")})
	require.NoError(t, err)
	opened := time.Now().UTC().Add(-10 * 24 * time.Hour)
	require.NoError(t, db.Model(&WarehouseStockBalance{}).Where("warehouse_id = ? AND product_sku_id = ?", source.ID, sku.ID).UpdateColumn("created_at", opened).Error)
	require.NoError(t, db.Model(&InventoryMovement{}).Where("product_sku_id = ? AND movement_type = ?", sku.ID, MovementLegacyImport).UpdateColumn("created_at", opened).Error)
	check := func() {
		flows, err := ReadWarehouseFlows(ctx, db, 7, source.ID, []uuid.UUID{sku.ID}, 7, time.Now().UTC().Add(time.Minute))
		require.NoError(t, err)
		require.Equal(t, FlowVerified, flows[sku.ID].State)
		require.Zero(t, flows[sku.ID].Outbound)
	}
	check()
	_, err = svc.ReceiveWarehouseTransfer(ctx, 7, transfer.ID, nil, WarehouseTransferActionBody{ExpectedRevision: 4, IdempotencyKey: transferActionKey("receive")})
	require.NoError(t, err)
	check()
}
