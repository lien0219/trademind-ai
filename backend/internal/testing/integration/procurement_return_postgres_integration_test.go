//go:build inventorypostgres

package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/database"
	"github.com/trademind-ai/trademind/backend/internal/modules/cashflow"
	"github.com/trademind-ai/trademind/backend/internal/modules/idempotency"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/supplier"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
	"gorm.io/gorm"
)

func TestPurchaseReturnPostgresSerializesReturnAllocation(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))
	ctx := context.Background()
	tenantID := int64(910303)

	warehouseService := &warehouse.Service{DB: db}
	supplierService := &supplier.Service{DB: db}
	warehouseRow, err := warehouseService.Create(ctx, tenantID, nil, warehouse.CreateInput{Code: "RETURN-PG", Name: "Return PostgreSQL warehouse", IsDefault: true})
	require.NoError(t, err)
	supplierRow, err := supplierService.Create(ctx, tenantID, nil, supplier.CreateInput{Code: "RETURN-PG-SUP", Name: "Return PostgreSQL supplier"})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "test", Status: product.StatusDraft, Title: "Return PostgreSQL product"}
	require.NoError(t, db.Create(&productRow).Error)
	stock := 0
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "RETURN-PG-SKU", SKUName: "Return PostgreSQL SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)

	service := &procurement.Service{DB: db, Warehouses: warehouseService, Suppliers: supplierService, Stock: inventory.WarehouseStockService{}}
	orderRow, err := service.Create(ctx, tenantID, nil, procurement.CreatePurchaseOrderInput{
		IdempotencyKey: "return-pg-order-create", SupplierID: supplierRow.ID, WarehouseID: warehouseRow.ID, Currency: "CNY",
		Items: []procurement.CreatePurchaseOrderItemInput{{ProductSKUID: sku.ID, Quantity: 5, UnitCostMinor: 100}},
	})
	require.NoError(t, err)
	orderRow, err = service.Submit(ctx, tenantID, orderRow.ID, orderRow.Revision)
	require.NoError(t, err)
	approver := uuid.New()
	orderRow, err = service.Approve(ctx, tenantID, orderRow.ID, orderRow.Revision, &approver)
	require.NoError(t, err)
	receipt, err := service.Receive(ctx, tenantID, orderRow.ID, nil, procurement.ReceivePurchaseOrderInput{
		ExpectedRevision: orderRow.Revision, IdempotencyKey: "return-pg-receipt-create",
		Items: []procurement.ReceivePurchaseOrderItemInput{{PurchaseOrderItemID: orderRow.Items[0].ID, Quantity: 5}},
	})
	require.NoError(t, err)
	require.Len(t, receipt.Receipt.Items, 1)

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, errs[index] = service.CreatePurchaseReturn(ctx, tenantID, nil, procurement.CreatePurchaseReturnInput{
				IdempotencyKey:  []string{"return-pg-allocation-one", "return-pg-allocation-two"}[index],
				PurchaseOrderID: orderRow.ID, Reason: "concurrent quality return",
				Items: []procurement.CreatePurchaseReturnItemInput{{GoodsReceiptItemID: receipt.Receipt.Items[0].ID, Quantity: 3}},
			})
		}(i)
	}
	close(start)
	wg.Wait()

	successes, overReturns := 0, 0
	for _, createErr := range errs {
		switch {
		case createErr == nil:
			successes++
		case errors.Is(createErr, procurement.ErrOverReturn):
			overReturns++
		default:
			t.Fatalf("unexpected concurrent return error: %v", createErr)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, overReturns)
	var count int64
	var allocated int
	require.NoError(t, db.Model(&procurement.PurchaseReturn{}).Where("tenant_id = ? AND status <> ?", tenantID, procurement.ReturnStatusCancelled).Count(&count).Error)
	require.NoError(t, db.Model(&procurement.PurchaseReturnItem{}).Where("tenant_id = ? AND goods_receipt_item_id = ?", tenantID, receipt.Receipt.Items[0].ID).Select("COALESCE(SUM(quantity), 0)").Scan(&allocated).Error)
	require.Equal(t, int64(1), count)
	require.Equal(t, 3, allocated)
	// A reserved return is not yet a physical return. Check PostgreSQL
	// aggregation before and after completion against the same receipt.
	stats, err := service.SupplierPerformance(ctx, tenantID, supplierRow.ID)
	require.NoError(t, err)
	require.Len(t, stats.Currencies, 1)
	require.Equal(t, "500", stats.Currencies[0].AmountMinor)
	require.Equal(t, int64(0), stats.Currencies[0].Returned)
	var ret procurement.PurchaseReturn
	require.NoError(t, db.Where("tenant_id = ? AND purchase_order_id = ?", tenantID, orderRow.ID).First(&ret).Error)
	creator, reviewer, executor := uuid.New(), uuid.New(), uuid.New()
	_, err = service.SubmitPurchaseReturn(ctx, tenantID, ret.ID, &creator, procurement.PurchaseReturnActionInput{ExpectedRevision: 1, IdempotencyKey: "performance-submit"})
	require.NoError(t, err)
	_, err = service.ApprovePurchaseReturn(ctx, tenantID, ret.ID, &reviewer, procurement.PurchaseReturnActionInput{ExpectedRevision: 2, IdempotencyKey: "performance-approve"})
	require.NoError(t, err)
	_, err = service.CompletePurchaseReturn(ctx, tenantID, ret.ID, &executor, procurement.PurchaseReturnActionInput{ExpectedRevision: 3, IdempotencyKey: "performance-complete"})
	require.NoError(t, err)
	stats, err = service.SupplierPerformance(ctx, tenantID, supplierRow.ID)
	require.NoError(t, err)
	require.Len(t, stats.Currencies, 1)
	require.Equal(t, int64(3), stats.Currencies[0].Returned)
	require.Equal(t, 6000, *stats.Currencies[0].ReturnRateBps)
	list, err := service.ListPurchaseOrders(ctx, tenantID, procurement.PurchaseOrderQuery{SupplierID: supplierRow.ID, Status: procurement.StatusReceived})
	require.NoError(t, err)
	require.Len(t, list.List, 1)
	require.Equal(t, 5, list.List[0].Progress.Received)
	require.Zero(t, list.List[0].Progress.Outstanding)

	t.Run("payable version serializes competing payment records", func(t *testing.T) {
		account, err := service.Payable(ctx, tenantID, orderRow.ID)
		require.NoError(t, err)
		require.Equal(t, "unconfirmed", account.Status)
		require.Equal(t, int64(300), *account.Returned)
		actor := uuid.New()
		audit := func(tx *gorm.DB, entry *procurement.PayableEntry) error {
			return (&operationlog.Service{DB: db}).WriteTxContext(ctx, tx, operationlog.WriteOpts{
				TenantID: tenantID, AdminUserID: &actor, AdminRole: "admin", Action: "procurement.payable." + entry.Kind,
				Resource: "purchase_order", ResourceID: orderRow.ID.String(), Status: "success",
			})
		}
		_, err = service.RecordPayable(ctx, tenantID, orderRow.ID, actor, procurement.PayableCommand{
			Kind: "confirm", Currency: "CNY", AmountMinor: "0", DueDate: "2030-01-01", Reference: "OPENING", IdempotencyKey: "open-book-pg", ExpectedVersion: account.Version,
		}, audit)
		require.NoError(t, err)
		account, err = service.Payable(ctx, tenantID, orderRow.ID)
		require.NoError(t, err)
		require.Equal(t, int64(200), *account.Outstanding)
		version := account.Version
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, key := range []string{"payable-pg-A", "payable-pg-B"} {
			go func(key string) {
				<-start
				_, err := service.RecordPayable(ctx, tenantID, orderRow.ID, actor, procurement.PayableCommand{
					Kind: "payment", Currency: "CNY", AmountMinor: "150", Reference: key, IdempotencyKey: key, ExpectedVersion: version,
				}, audit)
				results <- err
			}(key)
		}
		close(start)
		successes := 0
		for i := 0; i < 2; i++ {
			if err := <-results; err == nil {
				successes++
			} else {
				require.ErrorIs(t, err, procurement.ErrPayableConflict)
			}
		}
		require.Equal(t, 1, successes)
		account, err = service.Payable(ctx, tenantID, orderRow.ID)
		require.NoError(t, err)
		require.Equal(t, int64(50), *account.Outstanding)
		require.Len(t, account.Entries, 2)
		checkLedgerRead(t, db, procurement.PayableEntry{}.TableName(), 2, func() {
			day := account.Entries[1].CreatedAt.UTC().Format(time.DateOnly)
			flow := cashflow.Service{DB: db, Payments: procurement.PaymentFacts}
			report, err := flow.Overview(ctx, cashflow.Scope{Tenant: tenantID, Actor: actor, Outgoing: true, Suppliers: true, Warehouses: true},
				cashflow.Query{Start: day, End: day, Supplier: supplierRow.ID, Currency: "CNY", View: "entries", Basis: "registered", Interval: "day", Page: 1, Size: 20})
			require.NoError(t, err)
			require.Len(t, report.Rows, 1)
			require.Len(t, report.Currencies, 1)
			require.Equal(t, "150", report.Currencies[0].Current.Out)
			require.Len(t, report.Currencies[0].Trend, 1)
			require.Equal(t, report.Currencies[0].Current.Out, report.Currencies[0].Trend[0].Out)
		})
		register, err := service.PayableRegister(ctx, tenantID, procurement.PayableRegisterQuery{Products: true, SupplierID: supplierRow.ID})
		require.NoError(t, err)
		require.Len(t, register.Orders, 1)
		require.Equal(t, account.Outstanding, register.Orders[0].Outstanding)
		require.Equal(t, productRow.ID, *register.Orders[0].ProductID)
		require.Equal(t, "150", register.Orders[0].Payments[account.Entries[1].CreatedAt.UTC().Format("2006-01")])
		reversal := procurement.PayableCommand{Kind: "reverse", Currency: "CNY", Reference: "REVERSE-PG", AmountMinor: "150", ExpectedVersion: account.Version, Reverses: &account.Entries[1].ID, IdempotencyKey: "payable-reverse-pg"}
		gate := make(chan struct{})
		for range 2 {
			go func() {
				<-gate
				_, err := service.RecordPayable(ctx, tenantID, orderRow.ID, actor, reversal, audit)
				results <- err
			}()
		}
		close(gate)
		first, second := <-results, <-results
		require.NoError(t, first)
		require.NoError(t, second)
		corrected, err := service.Payable(ctx, tenantID, orderRow.ID)
		require.NoError(t, err)
		require.Len(t, corrected.Entries, 3)
		require.EqualValues(t, 200, *corrected.Outstanding)
		reversal.AmountMinor = "149"
		_, err = service.RecordPayable(ctx, tenantID, orderRow.ID, actor, reversal, audit)
		require.ErrorIs(t, err, procurement.ErrIdempotencyConflict)
		const installments = 32
		day := corrected.Entries[1].CreatedAt.UTC().Format(time.DateOnly)
		for i := range installments {
			key := fmt.Sprintf("TAIL-OUT-%03d", i)
			_, err = service.RecordPayable(ctx, tenantID, orderRow.ID, actor, procurement.PayableCommand{Kind: "payment", Currency: "CNY", AmountMinor: "1",
				OccurredOn: day, Reference: key, IdempotencyKey: key, ExpectedVersion: corrected.Version}, audit)
			require.NoError(t, err)
			corrected, err = service.Payable(ctx, tenantID, orderRow.ID)
			require.NoError(t, err)
		}
		require.EqualValues(t, 200-installments, *corrected.Outstanding)
		checkLedgerRead(t, db, procurement.PayableEntry{}.TableName(), 3+installments, func() {
			flow := cashflow.Service{DB: db, Payments: procurement.PaymentFacts}
			report, err := flow.Overview(ctx, cashflow.Scope{Tenant: tenantID, Actor: actor, Outgoing: true, Suppliers: true, Warehouses: true},
				cashflow.Query{Start: day, End: day, Supplier: supplierRow.ID, Currency: "CNY", View: "entries", Basis: "actual", Interval: "day", Page: 2, Size: 20})
			require.NoError(t, err)
			require.Len(t, report.Rows, installments-20)
			require.Len(t, report.Currencies, 1)
			require.Equal(t, "32", report.Currencies[0].Current.Out)
			require.Len(t, report.Currencies[0].Trend, 1)
			require.Equal(t, report.Currencies[0].Current.Out, report.Currencies[0].Trend[0].Out)
		})
	})

}

func TestReplenishmentWarehouseFlowPostgres(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	const tenantID int64 = 910304
	ctx := t.Context()
	wh, err := (&warehouse.Service{DB: db}).Create(ctx, tenantID, nil, warehouse.CreateInput{Code: "FLOW-PG", Name: "Flow warehouse", IsDefault: true})
	require.NoError(t, err)
	p := product.Product{TenantID: tenantID, Source: "test", Status: product.StatusDraft, Title: "Warehouse flow"}
	require.NoError(t, db.Create(&p).Error)
	stock := 8
	sku := product.ProductSKU{ProductID: p.ID, SKUCode: "FLOW-PG-SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)
	opened := time.Now().UTC().Add(-35 * 24 * time.Hour)
	deducted := opened.Add(20 * 24 * time.Hour)
	order, item := uuid.New(), uuid.New()
	balance := inventory.WarehouseStockBalance{HardDeleteBase: model.HardDeleteBase{CreatedAt: opened}, TenantID: tenantID, WarehouseID: wh.ID, ProductSKUID: sku.ID, OnHand: stock, Version: 3}
	require.NoError(t, db.Create(&balance).Error)
	movements := []inventory.InventoryMovement{
		{HardDeleteBase: model.HardDeleteBase{CreatedAt: opened}, TenantID: tenantID, WarehouseID: wh.ID, ProductID: p.ID, ProductSKUID: sku.ID,
			MovementType: inventory.MovementPurchaseReceipt, SourceType: "purchase_receipt", SourceID: uuid.New(), BusinessEventKey: "flow-pg-receipt", AfterOnHand: 12, Quantity: 12},
		{HardDeleteBase: model.HardDeleteBase{CreatedAt: deducted}, TenantID: tenantID, WarehouseID: wh.ID, ProductID: p.ID, ProductSKUID: sku.ID,
			MovementType: inventory.MovementOrderDeduct, SourceType: "order_item", SourceID: item, BusinessEventKey: idempotency.InventoryDeduct(order.String(), item.String(), sku.ID.String()), BeforeOnHand: 12, AfterOnHand: stock, Quantity: -4},
	}
	require.NoError(t, db.Create(&movements).Error)
	effect := inventory.OrderInventoryEffect{HardDeleteBase: model.HardDeleteBase{CreatedAt: deducted}, TenantID: tenantID, WarehouseID: &wh.ID, ProductID: &p.ID, ProductSKUID: sku.ID,
		OrderID: order, OrderItemID: item, Status: inventory.InventoryEffectSuccess, EffectType: inventory.EffectTypeDeduct, Quantity: 4}
	require.NoError(t, db.Create(&effect).Error)
	svc := procurement.Service{DB: db}
	q := procurement.ReplenishmentQuery{WarehouseID: wh.ID, AnalysisDays: 30, Risk: "lead_unknown"}
	result, err := svc.ListReplenishmentSuggestions(ctx, tenantID, q)
	require.NoError(t, err)
	require.Len(t, result.List, 1)
	a := result.List[0].Analysis
	require.NotNil(t, a)
	require.Equal(t, int64(4), *a.Outbound)
	require.Equal(t, 10.0, *a.AverageOnHand)
	require.Equal(t, 60.0, *a.CoverageDays)
	require.NoError(t, db.Model(&effect).Update("quantity", 5).Error)
	q.Risk = inventory.FlowMismatch
	result, err = svc.ListReplenishmentSuggestions(ctx, tenantID, q)
	require.NoError(t, err)
	require.Len(t, result.List, 1)
	require.Nil(t, result.List[0].Analysis.Outbound)
}
