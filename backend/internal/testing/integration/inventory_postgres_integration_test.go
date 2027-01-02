//go:build inventorypostgres

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/database"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/auth"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationdashboard"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/orderexception"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/taskcenter"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type inventorySKUSearchFixture struct {
	productA product.Product
	productB product.Product
}

func seedInventoryTenantSKUs(t *testing.T, db interface {
	Create(value any) *gorm.DB
	Model(value any) *gorm.DB
}, tenantID int64, suffix string) (product.Product, []product.ProductSKU) {
	t.Helper()
	item := product.Product{TenantID: tenantID, Source: "manual", Title: "Shared PostgreSQL Product " + suffix, Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)
	stock := 5
	skus := []product.ProductSKU{
		{ProductID: item.ID, SKUCode: "INVPG-SHARED-CODE", SKUName: "INVPG Shared Blue " + suffix, Stock: &stock, StockStatus: "normal", RawData: datatypes.JSON([]byte(`{"barcode":"INVPG-SHARED-BARCODE"}`))},
		{ProductID: item.ID, SKUCode: "INVPG-SECOND-" + suffix, SKUName: "INVPG Shared Green " + suffix, Stock: &stock, StockStatus: "low_stock", RawData: datatypes.JSON([]byte(fmt.Sprintf(`{"barcode":"INVPG-%s-BARCODE"}`, suffix)))},
	}
	require.NoError(t, db.Create(&skus).Error)
	return item, skus
}

func inventorySKUSearchRequest(t *testing.T, handler *product.Handler, tenantID int64, actorID uuid.UUID, query string) (response.Envelope, int) {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/product-skus/search"+query, nil)
	ctx.Set(ctxkey.TraceID, "trace-inventorypg-sku-search")
	ctx.Set(ctxkey.TenantID, tenantID)
	ctx.Set(ctxkey.AdminID, actorID.String())
	security.SetGin(ctx, &security.TenantContext{TenantID: tenantID, UserID: actorID, RequestID: "trace-inventorypg-sku-search", AuthSource: security.AuthSourceAccessToken})
	handler.SearchSKUs(ctx)
	var envelope response.Envelope
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	return envelope, recorder.Code
}

func inventorySKUSearchRows(t *testing.T, envelope response.Envelope) []map[string]any {
	t.Helper()
	data, ok := envelope.Data.(map[string]any)
	require.True(t, ok)
	raw, ok := data["list"].([]any)
	require.True(t, ok)
	rows := make([]map[string]any, 0, len(raw))
	for _, value := range raw {
		row, ok := value.(map[string]any)
		require.True(t, ok)
		rows = append(rows, row)
	}
	return rows
}

func TestInventoryPostgresTenantScopedProductSKUSearch(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))
	gin.SetMode(gin.TestMode)

	productA, _ := seedInventoryTenantSKUs(t, db, 910101, "TENANT-A")
	productB, _ := seedInventoryTenantSKUs(t, db, 910202, "TENANT-B")
	require.NoError(t, db.Model(&product.Product{}).Where("id = ?", productA.ID).Update("updated_at", time.Now().UTC().Add(-time.Hour)).Error)
	require.NoError(t, db.Model(&product.Product{}).Where("id = ?", productB.ID).Update("updated_at", time.Now().UTC()).Error)
	actorA := uuid.New()
	actorB := uuid.New()
	require.NoError(t, db.Create(&admin.Tenant{ID: 910101, Code: "inventory-pg-tenant-a", Name: "Inventory PostgreSQL Tenant A", Status: admin.TenantActive}).Error)
	require.NoError(t, db.Create(&admin.Tenant{ID: 910202, Code: "inventory-pg-tenant-b", Name: "Inventory PostgreSQL Tenant B", Status: admin.TenantActive}).Error)
	require.NoError(t, db.Create(&admin.AdminUser{Base: model.Base{ID: actorA}, TenantID: 910101, Username: admin.NewInternalUsername(), PasswordHash: "test", Role: admin.RoleAdmin, Status: admin.StatusActive}).Error)
	require.NoError(t, db.Create(&admin.AdminUser{Base: model.Base{ID: actorB}, TenantID: 910202, Username: admin.NewInternalUsername(), PasswordHash: "test", Role: admin.RoleAdmin, Status: admin.StatusActive}).Error)
	require.NoError(t, db.Create(&[]admin.TenantMembership{
		{TenantID: 910101, UserID: actorA, Role: admin.RoleAdmin, Status: admin.MembershipActive},
		{TenantID: 910202, UserID: actorB, Role: admin.RoleAdmin, Status: admin.MembershipActive},
	}).Error)
	handler := &product.Handler{Svc: &product.Service{DB: db}}

	cases := []struct {
		name      string
		tenantID  int64
		actorID   uuid.UUID
		query     string
		productID uuid.UUID
		want      int
	}{
		{name: "tenant A default", tenantID: 910101, actorID: actorA, productID: productA.ID, want: 2},
		{name: "tenant B default", tenantID: 910202, actorID: actorB, productID: productB.ID, want: 2},
		{name: "shared sku code", tenantID: 910101, actorID: actorA, query: "?keyword=INVPG-SHARED-CODE", productID: productA.ID, want: 1},
		{name: "shared sku name", tenantID: 910101, actorID: actorA, query: "?keyword=INVPG%20Shared%20Blue", productID: productA.ID, want: 1},
		{name: "shared product title", tenantID: 910101, actorID: actorA, query: "?keyword=Shared%20PostgreSQL%20Product", productID: productA.ID, want: 2},
		{name: "own product id", tenantID: 910101, actorID: actorA, query: "?productId=" + productA.ID.String(), productID: productA.ID, want: 2},
		{name: "own product plus keyword", tenantID: 910101, actorID: actorA, query: "?productId=" + productA.ID.String() + "&keyword=INVPG%20Shared%20Blue", productID: productA.ID, want: 1},
		{name: "tenant spoof ignored", tenantID: 910101, actorID: actorA, query: "?keyword=Shared&tenantId=910202&tenant_id=910202&status=normal&barcode=INVPG-SHARED-BARCODE", productID: productA.ID, want: 2},
		{name: "foreign rows cannot displace limit", tenantID: 910101, actorID: actorA, query: "?keyword=Shared&limit=1", productID: productA.ID, want: 1},
		{name: "limit two stays local", tenantID: 910101, actorID: actorA, query: "?keyword=Shared&limit=2", productID: productA.ID, want: 2},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			envelope, status := inventorySKUSearchRequest(t, handler, test.tenantID, test.actorID, test.query)
			require.Equal(t, http.StatusOK, status)
			require.Equal(t, response.CodeOK, envelope.Code)
			require.Equal(t, "trace-inventorypg-sku-search", envelope.TraceID)
			rows := inventorySKUSearchRows(t, envelope)
			require.Len(t, rows, test.want)
			for _, row := range rows {
				require.Equal(t, test.productID.String(), row["productId"])
				require.NotContains(t, row, "tenantId")
			}
		})
	}

	for _, query := range []string{
		"?productId=" + productB.ID.String(),
		"?productId=" + productB.ID.String() + "&keyword=Shared",
		"?productId=" + productB.ID.String() + "&keyword=TENANT-B",
	} {
		envelope, status := inventorySKUSearchRequest(t, handler, 910101, actorA, query)
		require.Equal(t, http.StatusOK, status)
		require.Empty(t, inventorySKUSearchRows(t, envelope))
	}

	for range 3 {
		envelope, status := inventorySKUSearchRequest(t, handler, 910101, actorA, "?keyword=Shared&limit=1")
		require.Equal(t, http.StatusOK, status)
		rows := inventorySKUSearchRows(t, envelope)
		require.Len(t, rows, 1)
		require.Equal(t, productA.ID.String(), rows[0]["productId"])
	}

	barcodeOnly, status := inventorySKUSearchRequest(t, handler, 910101, actorA, "?keyword=INVPG-SHARED-BARCODE")
	require.Equal(t, http.StatusOK, status)
	require.Empty(t, inventorySKUSearchRows(t, barcodeOnly), "barcode remains outside the existing public search contract")
}

func TestInventoryPostgresAutoMigrateAgainstIsolatedDatabase(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB

	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))

	for _, table := range []string{
		"admin_users",
		"products",
		"product_skus",
		"inventory_sync_runs",
		"inventory_snapshot_items",
		"sku_bindings",
		"sku_binding_calibrations",
		"manual_binding_requests",
		"manual_binding_decisions",
	} {
		require.Truef(t, db.Migrator().HasTable(table), "expected migrated table %s", table)
	}
}

func TestInventoryWarehouseAdjustmentSerializesConcurrentWrites(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))

	tenantID := time.Now().UnixNano()
	warehouseService := &warehouse.Service{DB: db}
	warehouseRow, err := warehouseService.Create(context.Background(), tenantID, nil, warehouse.CreateInput{Code: "INV-CONCURRENT", Name: "Concurrent warehouse", IsDefault: true})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "manual", Status: product.StatusDraft, Title: "Concurrent ledger product"}
	require.NoError(t, db.Create(&productRow).Error)
	legacyStock := 10
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "INV-CONCURRENT-SKU", SKUName: "Concurrent SKU", Stock: &legacyStock, WarningStock: 5}
	require.NoError(t, db.Create(&sku).Error)
	service := &inventory.Service{DB: db, Warehouses: warehouseService}

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, target := range []int{7, 9} {
		wg.Add(1)
		go func(index, stock int) {
			defer wg.Done()
			<-start
			_, adjustErr := service.AdjustWarehouseStock(context.Background(), tenantID, productRow.ID, sku.ID, inventory.AdjustStockBody{
				WarehouseID: warehouseRow.ID, Stock: stock, Reason: "concurrency test",
				IdempotencyKey: fmt.Sprintf("inventory-concurrent-%d", index),
			}, nil)
			errs <- adjustErr
		}(i, target)
	}
	close(start)
	wg.Wait()
	close(errs)
	for adjustErr := range errs {
		require.NoError(t, adjustErr)
	}

	var balance inventory.WarehouseStockBalance
	require.NoError(t, db.Where("tenant_id = ? AND warehouse_id = ? AND product_sku_id = ?", tenantID, warehouseRow.ID, sku.ID).First(&balance).Error)
	var reloaded product.ProductSKU
	require.NoError(t, db.First(&reloaded, "id = ?", sku.ID).Error)
	require.NotNil(t, reloaded.Stock)
	require.Equal(t, balance.OnHand, *reloaded.Stock, "aggregate projection must match the serialized warehouse balance")
	require.Contains(t, []int{7, 9}, balance.OnHand)

	var movements []inventory.InventoryMovement
	require.NoError(t, db.Where("tenant_id = ? AND product_sku_id = ?", tenantID, sku.ID).Order("created_at ASC, id ASC").Find(&movements).Error)
	require.Len(t, movements, 3, "legacy import plus both adjustments must remain immutable")
	manualTargets := map[int]bool{}
	for _, movement := range movements {
		if movement.MovementType == inventory.MovementManualAdjust {
			manualTargets[movement.AfterOnHand] = true
		}
	}
	require.Equal(t, map[int]bool{7: true, 9: true}, manualTargets)
}

func TestInventoryLegacyMigrationAllowsConcurrentWarehouseReaders(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))
	tenantID := time.Now().UnixNano()
	warehouseService := &warehouse.Service{DB: db}
	warehouseRow, err := warehouseService.Create(context.Background(), tenantID, nil, warehouse.CreateInput{
		Code: "LEGACY-READER", Name: "Legacy migration reader", IsDefault: true,
	})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "manual", Status: product.StatusDraft, Title: "Legacy migration under shared warehouse access"}
	require.NoError(t, db.Create(&productRow).Error)
	stock := 5
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "LEGACY-READER-SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)

	// An order may hold this shared warehouse lock while waiting for a SKU.
	// A migration holding that SKU must not request an incompatible warehouse
	// lock, which would close a warehouse -> SKU -> warehouse deadlock cycle.
	reader := db.Begin()
	require.NoError(t, reader.Error)
	t.Cleanup(func() { require.NoError(t, reader.Rollback().Error) })
	var locked warehouse.Warehouse
	require.NoError(t, reader.Clauses(clause.Locking{Strength: "SHARE"}).First(&locked, "id = ?", warehouseRow.ID).Error)
	var migrated *inventory.LegacyStockMigrationResult
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout = '1s'").Error; err != nil {
			return err
		}
		service := &inventory.Service{DB: tx, Warehouses: warehouseService}
		var migrationErr error
		migrated, migrationErr = service.MigrateLegacyStock(context.Background(), tenantID, nil, 100)
		return migrationErr
	})
	require.NoError(t, err, "legacy migration must complete while a concurrent order holds a shared warehouse lock")
	require.Equal(t, 1, migrated.MigratedCount)
	require.Zero(t, migrated.RemainingCount)
	require.Equal(t, warehouseRow.ID, migrated.WarehouseID)
	var balance inventory.WarehouseStockBalance
	require.NoError(t, db.Where("tenant_id = ? AND warehouse_id = ? AND product_sku_id = ?", tenantID, warehouseRow.ID, sku.ID).First(&balance).Error)
	require.Equal(t, stock, balance.OnHand)
	require.Zero(t, balance.Reserved)
}

func TestOrderInventoryReservationSerializesConcurrentOrders(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))

	tenantID := time.Now().UnixNano()
	warehouseService := &warehouse.Service{DB: db}
	warehouseRow, err := warehouseService.Create(context.Background(), tenantID, nil, warehouse.CreateInput{Code: "ORDER-CONCURRENT", Name: "Order concurrent", IsDefault: true})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "manual", Status: product.StatusDraft, Title: "Concurrent order ledger product"}
	require.NoError(t, db.Create(&productRow).Error)
	stock := 5
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "ORDER-CONCURRENT-SKU", SKUName: "Concurrent order SKU", Stock: &stock, WarningStock: 1}
	require.NoError(t, db.Create(&sku).Error)

	orders := []order.Order{
		{TenantID: tenantID, Platform: "manual", WarehouseID: &warehouseRow.ID, OrderNo: "ORDER-CONCURRENT-A-" + uuid.NewString(), CustomerName: "A", Status: order.StatusPaid, PaymentStatus: order.PaymentPaid, FulfillmentStatus: order.FulfillmentUnfulfilled, Currency: "USD"},
		{TenantID: tenantID, Platform: "manual", WarehouseID: &warehouseRow.ID, OrderNo: "ORDER-CONCURRENT-B-" + uuid.NewString(), CustomerName: "B", Status: order.StatusPaid, PaymentStatus: order.PaymentPaid, FulfillmentStatus: order.FulfillmentUnfulfilled, Currency: "USD"},
	}
	require.NoError(t, db.Create(&orders).Error)
	for i := range orders {
		require.NoError(t, db.Create(&order.OrderItem{OrderID: orders[i].ID, ProductID: &productRow.ID, ProductSKUID: &sku.ID, ProductTitle: "Concurrent order item", Quantity: 4}).Error)
	}
	service := &inventory.Service{DB: db, Warehouses: warehouseService}

	start := make(chan struct{})
	errs := make(chan error, len(orders))
	var wg sync.WaitGroup
	for i := range orders {
		wg.Add(1)
		go func(orderID uuid.UUID) {
			defer wg.Done()
			<-start
			_, reserveErr := service.DeductInventoryForOrder(context.Background(), orderID, inventory.OrderInventoryOptions{Reason: "concurrent reserve"})
			errs <- reserveErr
		}(orders[i].ID)
	}
	close(start)
	wg.Wait()
	close(errs)
	var successCount, insufficientCount int
	for reserveErr := range errs {
		if reserveErr == nil {
			successCount++
		} else if errors.Is(reserveErr, inventory.ErrInsufficientSKUStock) {
			insufficientCount++
		} else {
			require.NoError(t, reserveErr)
		}
	}
	require.Equal(t, 1, successCount)
	require.Equal(t, 1, insufficientCount)

	var balance inventory.WarehouseStockBalance
	require.NoError(t, db.Where("tenant_id = ? AND warehouse_id = ? AND product_sku_id = ?", tenantID, warehouseRow.ID, sku.ID).First(&balance).Error)
	require.Equal(t, 5, balance.OnHand)
	require.Equal(t, 4, balance.Reserved)
	var reloaded product.ProductSKU
	require.NoError(t, db.First(&reloaded, "id = ?", sku.ID).Error)
	require.NotNil(t, reloaded.Stock)
	require.Equal(t, 5, *reloaded.Stock)

	var reserveMovements int64
	require.NoError(t, db.Model(&inventory.InventoryMovement{}).Where("product_sku_id = ? AND movement_type = ?", sku.ID, inventory.MovementOrderReserve).Count(&reserveMovements).Error)
	require.EqualValues(t, 1, reserveMovements)
	var reservation inventory.OrderInventoryEffect
	require.NoError(t, db.Where("tenant_id=? AND product_sku_id=? AND effect_type=? AND status=?", tenantID, sku.ID, inventory.EffectTypeReserve, inventory.InventoryEffectSuccess).First(&reservation).Error)
	for _, restore := range []bool{false, true} {
		gate := make(chan struct{})
		applied := make(chan int, 2)
		failures := make(chan error, 2)
		for range 2 {
			go func() {
				<-gate
				if restore {
					row, err := service.RestoreInventoryForOrder(t.Context(), reservation.OrderID, inventory.OrderInventoryOptions{TenantID: &tenantID})
					failures <- err
					if err == nil {
						applied <- row.LinesSynced
					}
				} else {
					row, err := service.DeductInventoryForOrder(t.Context(), reservation.OrderID, inventory.OrderInventoryOptions{TenantID: &tenantID, ForceDeduct: true})
					failures <- err
					if err == nil {
						applied <- row.LinesSynced
					}
				}
			}()
		}
		close(gate)
		a, b := <-failures, <-failures
		require.NoError(t, a)
		require.NoError(t, b)
		require.Equal(t, 1, (<-applied)+(<-applied))
		require.NoError(t, db.First(&balance, "id=?", balance.ID).Error)
		require.NoError(t, db.First(&reloaded, "id=?", sku.ID).Error)
		require.Zero(t, balance.Reserved)
		require.Equal(t, balance.OnHand, *reloaded.Stock)
		if restore {
			require.Equal(t, 5, balance.OnHand)
		} else {
			require.Equal(t, 1, balance.OnHand)
		}
	}
}

func TestOrderWarehouseAllocationRejectsConcurrentStaleCandidate(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))

	tenantID := time.Now().UnixNano()
	warehouseService := &warehouse.Service{DB: db}
	warehouseRow, err := warehouseService.Create(context.Background(), tenantID, nil, warehouse.CreateInput{
		Code: "ALLOC-CONCURRENT", Name: "Allocation concurrent", IsDefault: true,
	})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "manual", Status: product.StatusDraft, Title: "Allocation concurrent product"}
	require.NoError(t, db.Create(&productRow).Error)
	stock := 5
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "ALLOC-CONCURRENT-SKU", SKUName: "Allocation concurrent SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)
	require.NoError(t, db.Create(&inventory.WarehouseStockBalance{
		TenantID: tenantID, WarehouseID: warehouseRow.ID, ProductSKUID: sku.ID, OnHand: stock, Version: 1,
	}).Error)

	orders := []order.Order{
		{TenantID: tenantID, Platform: "manual", OrderNo: "ALLOC-CONCURRENT-A-" + uuid.NewString(), CustomerName: "A", Status: order.StatusPaid, PaymentStatus: order.PaymentPaid, FulfillmentStatus: order.FulfillmentUnfulfilled, Currency: "USD"},
		{TenantID: tenantID, Platform: "manual", OrderNo: "ALLOC-CONCURRENT-B-" + uuid.NewString(), CustomerName: "B", Status: order.StatusPaid, PaymentStatus: order.PaymentPaid, FulfillmentStatus: order.FulfillmentUnfulfilled, Currency: "USD"},
	}
	require.NoError(t, db.Create(&orders).Error)
	for i := range orders {
		require.NoError(t, db.Create(&order.OrderItem{OrderID: orders[i].ID, ProductID: &productRow.ID, ProductSKUID: &sku.ID, ProductTitle: productRow.Title, Quantity: 4}).Error)
	}
	service := &inventory.Service{DB: db, Warehouses: warehouseService}
	orderIDs := []uuid.UUID{orders[0].ID, orders[1].ID}
	evaluations, err := service.EvaluateOrderWarehouseAllocations(context.Background(), tenantID, orderIDs)
	require.NoError(t, err)
	revisions := map[uuid.UUID]string{}
	for _, orderID := range orderIDs {
		evaluation := evaluations[orderID]
		require.Equal(t, inventory.WarehouseAllocationAllocatable, evaluation.Status)
		require.Len(t, evaluation.Candidates, 1)
		require.True(t, evaluation.Candidates[0].Eligible)
		revisions[orderID] = evaluation.Candidates[0].Revision
	}

	start := make(chan struct{})
	errs := make(chan error, len(orderIDs))
	var wg sync.WaitGroup
	for _, orderID := range orderIDs {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			<-start
			_, reserveErr := service.DeductInventoryForOrder(context.Background(), id, inventory.OrderInventoryOptions{
				Reason: "concurrent_warehouse_allocation", WarehouseID: &warehouseRow.ID, TenantID: &tenantID,
				ExpectedAllocationRevision: revisions[id], RequireAllLinesApplied: true,
			})
			errs <- reserveErr
		}(orderID)
	}
	close(start)
	wg.Wait()
	close(errs)

	var successCount, rejectedCount int
	for reserveErr := range errs {
		if reserveErr == nil {
			successCount++
			continue
		}
		if errors.Is(reserveErr, inventory.ErrOrderAllocationRevisionConflict) ||
			errors.Is(reserveErr, inventory.ErrOrderAllocationBlocked) ||
			errors.Is(reserveErr, inventory.ErrInsufficientSKUStock) {
			rejectedCount++
			continue
		}
		require.NoError(t, reserveErr)
	}
	require.Equal(t, 1, successCount)
	require.Equal(t, 1, rejectedCount)

	var balance inventory.WarehouseStockBalance
	require.NoError(t, db.Where("tenant_id = ? AND warehouse_id = ? AND product_sku_id = ?", tenantID, warehouseRow.ID, sku.ID).First(&balance).Error)
	require.Equal(t, 4, balance.Reserved)
	var assignedCount int64
	require.NoError(t, db.Model(&order.Order{}).Where("id IN ? AND warehouse_id = ?", orderIDs, warehouseRow.ID).Count(&assignedCount).Error)
	require.EqualValues(t, 1, assignedCount, "rejected confirmation must roll back its warehouse binding")
}

func TestInventoryPostgresDashboardAggregatePlans(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	tenant := int64(910303)
	_, skus := seedInventoryTenantSKUs(t, db, tenant, "SUMMARY")
	require.NoError(t, db.Model(&product.ProductSKU{}).Where("product_id = ?", skus[0].ProductID).Update("warning_stock", 9).Error)
	changedAt := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	for _, sku := range skus {
		require.NoError(t, db.Create(&inventory.InventoryChangeLog{
			HardDeleteBase: model.HardDeleteBase{CreatedAt: changedAt},
			TenantID:       tenant, ProductID: sku.ProductID, ProductSKUID: sku.ID,
			ChangeType: "adjust", BeforeStock: 6, AfterStock: 5, Delta: -1, BusinessEventKey: uuid.NewString(),
		}).Error)
	}
	// 129 shops straddle a batch. Two publications per SKU and a skewed
	// history exercise both the deduplication and newer-task anti-join.
	stores := make([]shop.Shop, 129)
	for i := range stores {
		stores[i] = shop.Shop{TenantID: tenant, Platform: "mock", ShopName: fmt.Sprintf("store-%d", i), Status: "active"}
	}
	require.NoError(t, db.CreateInBatches(&stores, 64).Error)
	ids := make([]uuid.UUID, len(stores))
	var publications []productpublish.ProductPublication
	for i, store := range stores {
		ids[i] = store.ID
		for range 2 {
			publications = append(publications, productpublish.ProductPublication{TenantID: tenant, ShopID: store.ID, ProductID: skus[0].ProductID, Platform: "mock", Status: "published", PublishStatus: "success", ExternalProductID: uuid.NewString()})
		}
	}
	require.NoError(t, db.CreateInBatches(&publications, 64).Error)
	var bindings []productpublish.ProductPublicationSKU
	remote := 12
	for _, pub := range publications {
		for i := range skus {
			bindings = append(bindings, productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &skus[i].ID, ExternalSKUID: uuid.NewString(), Stock: &remote})
		}
	}
	require.NoError(t, db.CreateInBatches(&bindings, 64).Error)
	var history []inventory.InventorySyncTask
	for i, b := range bindings {
		depth := 4
		if i == 0 {
			depth = 512
		}
		for j := 0; j < depth; j++ {
			status := inventory.StatusFailed
			if j == 0 && i%2 == 1 {
				status = inventory.StatusSuccess
			}
			history = append(history, inventory.InventorySyncTask{
				HardDeleteBase: model.HardDeleteBase{CreatedAt: changedAt.Add(-time.Duration(j+1) * time.Minute), UpdatedAt: changedAt},
				TenantID:       tenant, ShopID: ids[i/4], ProductID: skus[0].ProductID, ProductSKUID: b.ProductSKUID, PublicationSKUID: &bindings[i].ID, Platform: "mock", TaskType: inventory.TaskTypeInventorySync, Status: status, Mode: "manual",
			})
		}
	}
	batch := inventory.InventorySyncBatch{TenantID: tenant, BatchNo: "summary-plan", Source: inventory.BatchSourceManual, Status: inventory.BatchStatusFailed, TotalCount: 25, FailedCount: 25}
	require.NoError(t, db.Create(&batch).Error)
	for i := range 25 {
		history[i].BatchID = &batch.ID
	}
	history[0].ErrorMessage = inventory.UnknownInventoryResult + ": provider response unconfirmed"
	require.NoError(t, db.CreateInBatches(&history, 100).Error)
	for _, table := range []string{"shops", "product_publications", "product_publication_skus", "inventory_sync_tasks"} {
		require.NoError(t, db.Exec("ANALYZE "+table).Error)
	}
	// Capture only parameterized statements from this isolated read. Do not
	// interpolate binds or print raw plans. This distribution is synthetic, not a production benchmark.
	type query struct {
		sql  string
		args []any
	}
	var queries []query
	record := true
	capture := func(tx *gorm.DB) {
		if record && !tx.DryRun {
			queries = append(queries, query{tx.Statement.SQL.String(), append([]any(nil), tx.Statement.Vars...)})
		}
	}
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("inventory:aggregate_rows", capture))
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("inventory:aggregate_counts", capture))
	svc := inventory.Service{DB: db}
	result, err := svc.ReadAlertSummary(t.Context(), inventory.AlertSummaryQuery{TenantID: tenant, ShopIDs: ids[:128]})
	require.NoError(t, err)
	require.Len(t, queries, 3)
	require.Equal(t, inventory.AlertCount{Total: 256, SuccessfulBatches: 1}, result.Low)
	require.Equal(t, inventory.AlertCount{SuccessfulBatches: 1}, result.Out)
	require.Equal(t, result.Low, result.Mismatch)
	require.Equal(t, inventory.AlertCount{Total: 128, SuccessfulBatches: 1}, result.SyncFailed)
	pool, err := db.DB()
	require.NoError(t, err)
	explain := func(q query, name string, rows int, required, excluded []string) {
		t.Helper()
		stmt := strings.Join(strings.Fields(strings.ToUpper(q.sql)), " ")
		require.True(t, strings.HasPrefix(stmt, "SELECT ") || strings.HasPrefix(stmt, "WITH "))
		for _, forbidden := range []string{"FOR UPDATE", "FOR SHARE", "UPDATE ", "DELETE ", "INSERT ", "RETURNING "} {
			require.NotContains(t, stmt, forbidden)
		}
		var raw []byte
		require.NoError(t, pool.QueryRowContext(t.Context(), "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+q.sql, q.args...).Scan(&raw))
		checkDashboardPlan(t, raw, name, rows, len(q.args), required, excluded)
	}
	record = false
	for i, q := range queries {
		require.Less(t, len(q.args), 200)
		required := []string{"product_publication_skus"}
		excluded := []string{"inventory_change_logs"}
		for idx, relation := range map[int]string{0: "tenant_shop_inventory_overrides", 2: "inventory_sync_tasks"} {
			if i == idx {
				required = append(required, relation)
			} else {
				excluded = append(excluded, relation)
			}
		}
		explain(q, []string{"local_stock", "stock_mismatch", "sync_failures"}[i], 1, required, excluded)
	}
	queries, record = nil, true
	result, err = svc.ReadAlertSummary(t.Context(), inventory.AlertSummaryQuery{TenantID: tenant, ShopIDs: ids})
	record = false
	require.Len(t, queries, 6, "two 128-store windows perform three aggregate reads each")
	require.NoError(t, err)
	require.Equal(t, 2, result.Batches)
	require.EqualValues(t, 258, result.Low.Total)
	require.EqualValues(t, 129, result.SyncFailed.Total)
	for kind, want := range map[string]int64{"low_or_out": result.Low.Total, inventory.AlertTypeInventorySyncFailed: result.SyncFailed.Total, inventory.AlertTypePlatformStockMismatch: result.Mismatch.Total} {
		page, err := svc.ListInventoryAlerts(t.Context(), inventory.AlertsListQuery{TenantID: tenant, AllowedShopIDs: ids, AlertType: kind, Page: 2, PageSize: 20})
		require.NoError(t, err)
		require.Equal(t, want, page.Total)
		require.Len(t, page.Items, 20)
		for _, row := range page.Items {
			require.Len(t, row.PlatformStocks, 2)
		}
	}
	result, err = svc.ReadAlertSummary(t.Context(), inventory.AlertSummaryQuery{TenantID: tenant, AllShops: true, SampleLimit: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, result.Low.Total)
	require.False(t, result.SampleFailed)
	require.Len(t, result.Recent, 1)
	require.True(t, changedAt.Equal(result.Recent[0].OccurredAt))
	syncs := make([]ordersync.OrderSyncTask, 505)
	for i := range syncs {
		syncs[i] = ordersync.OrderSyncTask{HardDeleteBase: model.HardDeleteBase{CreatedAt: changedAt, UpdatedAt: changedAt}, TenantID: tenant, ShopID: ids[0], Platform: "mock", TaskType: "orders", Mode: "manual", Status: "failed"}
	}
	syncs[0].Output = datatypes.JSON(`{"recoveryStatus":"manual_review","provider":{"details":"not part of classification"}}`)
	syncs[1].Output = datatypes.JSON(`{"recoveryStatus":42}`)
	require.NoError(t, db.CreateInBatches(&syncs, 64).Error)
	tasks := &taskcenter.Service{DB: db}
	p := taskcenter.ListFailureParams{TenantID: tenant, TenantScopeSet: true, NormalizedStatus: "failed", Page: 51, PageSize: 20}
	require.NoError(t, db.Exec("ANALYZE order_sync_tasks").Error)
	queries, record = nil, true
	n, err := tasks.DashboardFailedCount(t.Context(), p)
	record = false
	require.NoError(t, err)
	require.EqualValues(t, len(history)-len(bindings)/2+len(syncs), n)
	require.Len(t, queries, 1)
	explain(queries[0], "failed_tasks", 9, []string{"order_sync_tasks", "inventory_sync_tasks", "task_failure_marks"}, []string{"task_alert_notifications"})
	page, err := tasks.ListFailures(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, n, page.Total)
	require.Equal(t, n, page.Summary.TotalFailed)
	require.Equal(t, n-1, page.Summary.RetryableCount, "unconfirmed inventory outcomes must not be retried")
	require.Len(t, page.List, 20)
	require.EqualValues(t, 505, page.Summary.ByType[taskcenter.TaskTypeOrderSync])
	p.Keyword = "mock"
	p.UseCursor = true
	p.Limit = 19
	first, err := tasks.ListFailures(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, n, first.Total)
	require.Equal(t, page.Summary.RetryableCount, first.Summary.RetryableCount, "SQL grouping must agree with classified windows")
	require.NotEmpty(t, first.NextCursor)
	p.Cursor = first.NextCursor
	queries, record = nil, true
	second, err := tasks.ListFailures(t.Context(), p)
	record = false
	require.NoError(t, err)
	require.Equal(t, n, second.Total)
	require.Len(t, second.List, 19)
	// Count every classified window, including rows before the cursor
	// needed for the full summary. Explain one real window per source.
	for _, src := range []struct {
		table      string
		candidates int
	}{
		{"order_sync_tasks", len(syncs)}, {"inventory_sync_tasks", len(history) - len(bindings)/2},
	} {
		windows := 0
		for _, q := range queries {
			if !strings.Contains(q.sql, "jsonb_typeof(output") || !strings.Contains(q.sql, src.table) {
				continue
			}
			require.NotContains(t, q.sql, "input")
			if windows == 0 {
				explain(q, src.table+"_window", 128, []string{src.table, "shops"}, []string{"task_alert_notifications"})
			}
			windows++
		}
		require.Equal(t, (src.candidates+127)/128, windows, src.table)
	}
	recovery, err := tasks.ListFailures(t.Context(), taskcenter.ListFailureParams{TenantID: tenant, TenantScopeSet: true,
		TaskType: taskcenter.TaskTypeOrderSync, RecoveryStatus: "manual_review", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, recovery.Total)
	require.Len(t, recovery.List, 1)
	require.Equal(t, syncs[0].ID.String(), recovery.List[0].ID)
	for _, a := range first.List {
		for _, b := range second.List {
			require.NotEqual(t, a.TaskType+a.ID, b.TaskType+b.ID)
		}
	}
	_, err = tasks.DashboardFailedCount(t.Context(), taskcenter.ListFailureParams{TenantID: tenant, TenantScopeSet: true, AllowedShopIDs: ids, RestrictShopScope: true})
	require.NoError(t, err)
	partial := ordersync.OrderSyncTask{TenantID: tenant, ShopID: ids[0], Platform: "mock", TaskType: "orders", Mode: "manual", Status: ordersync.StatusPartialSuccess}
	require.NoError(t, db.Create(&partial).Error)
	large := append([]uuid.UUID{}, ids...)
	for len(large) < 513 {
		large = append(large, uuid.New())
	}
	// Exercise real service reads, including one SKU with many bindings. A
	// sample of one must not change the full count or discard the other key.
	queries, record = nil, true
	preview, err := svc.PreviewStockSettingsBatch(t.Context(), tenant, inventory.StockSettingsBatchPreviewBody{IncludeNormal: true, PageSize: 1})
	record = false
	require.NoError(t, err)
	require.EqualValues(t, len(skus), preview.MatchedCount)
	require.Len(t, preview.SampleSKUs, 1)
	require.Len(t, queries, 2)
	explain(queries[0], "threshold_scope", len(bindings), []string{"product_skus", "product_publication_skus"}, []string{"inventory_sync_tasks", "inventory_change_logs"})
	explain(queries[1], "threshold_sample", 1, []string{"product_skus", "products"}, []string{"product_publication_skus"})
	fixedIDs := []string{skus[0].ID.String(), skus[1].ID.String()}
	for len(fixedIDs) < 513 {
		fixedIDs = append(fixedIDs, uuid.NewString())
	}
	queries, record = nil, true
	fixed, err := svc.PreviewStockSettingsBatch(t.Context(), tenant, inventory.StockSettingsBatchPreviewBody{IncludeNormal: true, ProductSKUIDs: fixedIDs, PageSize: 1})
	record = false
	require.NoError(t, err)
	require.EqualValues(t, len(skus), fixed.MatchedCount)
	require.Len(t, queries, 2)
	require.Less(t, len(queries[0].args), 100)
	explain(queries[0], "threshold_fixed_ids", len(bindings), []string{"product_skus", "product_publication_skus"}, []string{"inventory_sync_tasks", "inventory_change_logs"})
	queries, record = nil, true
	center, err := svc.ListInventoryCenter(t.Context(), inventory.CenterListQuery{TenantID: tenant, AllowedShopIDs: large, PageSize: 1})
	record = false
	require.NoError(t, err)
	require.EqualValues(t, 2, center.Total)
	require.Len(t, center.Items, 1)
	var pages []query
	for _, q := range queries {
		if strings.Contains(q.sql, "DISTINCT sk.id,sk.product_id,sk.sku_code") {
			pages = append(pages, q)
		}
	}
	require.Len(t, pages, 1)
	require.Less(t, len(pages[0].args), 100)
	explain(pages[0], "inventory_page", 1, []string{"product_skus", "product_publication_skus"}, []string{"inventory_change_logs"})
	queries, record = nil, true
	batches, err := svc.ListInventorySyncBatches(t.Context(), inventory.InventorySyncBatchListQuery{TenantID: tenant, PageSize: 1})
	record = false
	require.NoError(t, err)
	require.EqualValues(t, 1, batches.Total)
	require.Len(t, queries, 2)
	explain(queries[1], "sync_batch_page", 1, []string{"inventory_sync_batches"}, []string{"inventory_sync_tasks"})
	queries, record = nil, true
	details, err := svc.GetInventorySyncBatch(t.Context(), tenant, batch.ID, 10)
	record = false
	require.NoError(t, err)
	require.Len(t, details.RecentTasks, 10)
	require.Len(t, queries, 2)
	explain(queries[0], "sync_batch_detail", 1, []string{"inventory_sync_batches", "inventory_sync_tasks"}, []string{"inventory_change_logs"})
	explain(queries[1], "sync_task_page", 10, []string{"inventory_sync_tasks"}, []string{"inventory_change_logs"})
	require.Zero(t, pool.Stats().InUse)
	exceptions := &orderexception.Service{DB: db}
	req := orderexception.ListOrderExceptionsRequest{TenantID: &tenant, AllowedShopIDs: large, ExceptionType: orderexception.TypeOrderSyncPartialFailed}
	queries, record = nil, true
	open, err := exceptions.OpenSummary(t.Context(), req, true)
	record = false
	require.NoError(t, err)
	require.EqualValues(t, 1, open.Counts.TotalOpen)
	require.Len(t, queries, 1)
	require.Less(t, len(queries[0].args), 100, "large store scopes must stay bound as a single parameter")
	explain(queries[0], "order_exceptions", 1, []string{"order_sync_tasks", "order_exception_marks"}, []string{"product_skus", "product_images"})
	rows, err := exceptions.ListOrderExceptions(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, open.Counts.TotalOpen, rows.Total)
	require.Len(t, rows.List, 1)
	require.Equal(t, partial.ID.String(), rows.List[0].SourceID)
	require.Equal(t, stores[0].ShopName, rows.List[0].ShopName)

	seedDashboardDrafts(t, db, tenant)
	queries, record = nil, true
	dash := operationdashboard.Service{DB: db}
	overview, err := dash.GetOverview(t.Context(), operationdashboard.Query{Source: "custom"}, operationdashboard.Scope{TenantID: &tenant, IsAdmin: true})
	record = false
	require.NoError(t, err)
	counts := map[string]int64{}
	for _, card := range overview.Cards {
		counts[card.Key] = card.Count
	}
	require.EqualValues(t, 256, counts["product_drafts"])
	require.EqualValues(t, 128, counts["readiness_blocked"])
	var products []query
	for _, q := range queries {
		if strings.Contains(q.sql, "products.status") && strings.Contains(q.sql, "product_images") {
			products = append(products, q)
		}
	}
	require.Len(t, products, 1)
	explain(products[0], "draft_quality", 1, []string{"products", "product_skus", "product_images"}, []string{"inventory_sync_tasks"})

	// This synthetic listing has an unresolved predecessor. The worker
	// must refuse the claim before it could invoke any adapter. Capture
	// only the two nonlocking SELECTs, never the transition or row locks.
	pending := inventory.InventorySyncTask{TenantID: tenant, ShopID: ids[0], ProductID: skus[0].ProductID, ProductSKUID: bindings[0].ProductSKUID,
		PublicationSKUID: &bindings[0].ID, BatchID: &batch.ID, Platform: "mock", TaskType: inventory.TaskTypeInventorySync, Status: inventory.StatusPending, Mode: "manual"}
	require.NoError(t, db.Create(&pending).Error)
	queries, record = nil, true
	err = svc.ProcessQueuedTask(t.Context(), pending.ID, "isolated-review")
	record = false
	require.ErrorContains(t, err, inventory.UnknownInventoryResult)
	var historyReads, recounts int
	for _, q := range queries {
		if strings.Contains(q.sql, "JOIN inventory_sync_tasks sibling") {
			historyReads++
			explain(q, "listing_history", 1, []string{"inventory_sync_tasks"}, []string{"products", "shops"})
		}
		if strings.Contains(q.sql, "status, COUNT(*) AS n") && strings.Contains(q.sql, "inventory_sync_tasks") {
			recounts++
			explain(q, "batch_terminal", 1, []string{"inventory_sync_tasks"}, []string{"products", "shops"})
		}
	}
	require.Equal(t, 1, historyReads)
	require.Equal(t, 1, recounts)
	// Keep the sparse 513-ID sample above comparable to earlier runs. Now
	// exercise the same parameter shape with 513 real hits, including 511
	// local-only SKUs which must survive the outer join to live listings.
	added := make([]product.ProductSKU, len(fixedIDs)-len(skus))
	for i := range added {
		added[i] = product.ProductSKU{ProductID: skus[0].ProductID, SKUCode: fmt.Sprintf("dense-%03d", i)}
		added[i].ID = uuid.MustParse(fixedIDs[i+len(skus)])
	}
	require.NoError(t, db.CreateInBatches(&added, 64).Error)
	require.NoError(t, db.Exec("ANALYZE product_skus").Error)
	queries, record = nil, true
	dense, err := svc.PreviewStockSettingsBatch(t.Context(), tenant, inventory.StockSettingsBatchPreviewBody{IncludeNormal: true, ProductSKUIDs: fixedIDs, PageSize: 1})
	record = false
	require.NoError(t, err)
	require.EqualValues(t, len(fixedIDs), dense.MatchedCount)
	require.NotEqual(t, fixed.ScopeDigest, dense.ScopeDigest)
	require.Len(t, queries, 2)
	require.Less(t, len(queries[0].args), 100)
	explain(queries[0], "threshold_dense_ids", len(bindings)+len(added), []string{"product_skus", "product_publication_skus"}, []string{"inventory_sync_tasks", "inventory_change_logs"})
	require.Zero(t, pool.Stats().InUse)
}

func seedDashboardDrafts(t *testing.T, db *gorm.DB, tenant int64) {
	t.Helper()
	items := make([]product.Product, 256)
	for i := range items {
		items[i] = product.Product{TenantID: tenant, Source: "custom", Title: fmt.Sprintf("sample product %d", i), Description: "Sample product with a complete description", Currency: "CNY", Status: product.StatusDraft}
	}
	require.NoError(t, db.CreateInBatches(&items, 64).Error)
	var variants []product.ProductSKU
	var images []product.ProductImage
	for i, item := range items {
		for j := range 4 {
			price := float64(j + 1)
			if i%2 == 0 && j == 3 {
				price = 0
			}
			variants = append(variants, product.ProductSKU{ProductID: item.ID, SKUCode: fmt.Sprintf("sample-%d-%d", i, j), Price: &price})
		}
		for j := range 2 {
			images = append(images, product.ProductImage{ProductID: item.ID, ImageType: product.ImageTypeMain, ObjectKey: fmt.Sprintf("sample/%d/%d", i, j)})
		}
	}
	require.NoError(t, db.CreateInBatches(&variants, 100).Error)
	require.NoError(t, db.CreateInBatches(&images, 100).Error)
	for _, table := range []string{"products", "product_skus", "product_images"} {
		require.NoError(t, db.Exec("ANALYZE "+table).Error)
	}
}

func waitForBlockedWriters(ctx context.Context, db *gorm.DB, pid, want int) (int, error) {
	waitCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	var waiting int
	var probeErr error
	for waiting < want {
		probeErr = db.WithContext(waitCtx).Raw(`WITH RECURSIVE blocked(pid) AS (
			SELECT CAST(? AS integer)
			UNION
			SELECT a.pid FROM pg_stat_activity a JOIN blocked b ON b.pid = ANY(pg_blocking_pids(a.pid))
			WHERE a.datname=current_database() AND a.wait_event_type='Lock'
		) SELECT count(*)-1 FROM blocked`, pid).Row().Scan(&waiting)
		if probeErr != nil || waiting >= want {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return waiting, probeErr
}

func TestInventoryPostgresHeartbeatCannotReviveLeaseAfterRowWait(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&inventory.InventorySyncTask{}))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	worker, execution := "delayed-worker", uuid.NewString()
	until := time.Now().UTC().Add(time.Minute)
	task := inventory.InventorySyncTask{TenantID: 910306, ShopID: uuid.New(), ProductID: uuid.New(), Platform: "mock", TaskType: inventory.TaskTypeInventorySync, Status: inventory.StatusRunning, Mode: "manual", LockedBy: &worker, ExecutionID: &execution, LockVersion: 3, LockedUntil: &until}
	require.NoError(t, db.Create(&task).Error)
	blocker := db.WithContext(ctx).Begin()
	require.NoError(t, blocker.Error)
	defer blocker.Rollback()
	var pid int
	require.NoError(t, blocker.Raw("SELECT pg_backend_pid() FROM inventory_sync_tasks WHERE id=? FOR UPDATE", task.ID).Row().Scan(&pid))
	done := make(chan error, 1)
	go func() {
		done <- tasklease.RenewHeartbeat(ctx, db, task.TableName(), inventory.StatusRunning, task.ID, worker, uuid.MustParse(execution), 3, time.Minute)
	}()
	waiting, probeErr := waitForBlockedWriters(ctx, db, pid, 1)
	// Set the deadline after the renewal began but before it can own the
	// row. A timestamp captured before waiting would resurrect this lease.
	expiry := time.Now().UTC().Truncate(time.Microsecond)
	saveErr := blocker.Model(&inventory.InventorySyncTask{}).Where("id=?", task.ID).UpdateColumn("locked_until", expiry).Error
	commitErr := blocker.Commit().Error
	renewErr := <-done
	require.NoError(t, probeErr)
	require.Equal(t, 1, waiting)
	require.NoError(t, saveErr)
	require.NoError(t, commitErr)
	require.ErrorIs(t, renewErr, tasklease.ErrLeaseLost)
	var current inventory.InventorySyncTask
	require.NoError(t, db.First(&current, "id=?", task.ID).Error)
	require.NotNil(t, current.LockedUntil)
	require.True(t, expiry.Equal(*current.LockedUntil))
	require.Nil(t, current.HeartbeatAt)
	writeIntegrationSummary(t, "blocked_writers 1 expired_renewal_rejected 1")
}

func TestInventoryPostgresOverlappingThresholdsRollbackEntireSelection(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	const tenant = int64(910305)
	require.NoError(t, db.Create(&admin.Tenant{ID: tenant, Code: "inventory-overlap", Name: "Inventory overlap", Status: admin.TenantActive}).Error)
	item, skus := seedInventoryTenantSKUs(t, db, tenant, "OVERLAP")
	third := product.ProductSKU{ProductID: item.ID, SKUCode: "INVPG-THIRD", Stock: skus[0].Stock}
	require.NoError(t, db.Create(&third).Error)
	skus = append(skus, third)
	handler := inventory.Handler{Svc: &inventory.Service{DB: db, OpLog: &operationlog.Service{DB: db}}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	request := func(actor uuid.UUID, action string, body any) (*gin.Context, *httptest.ResponseRecorder) {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/inventory/stock-settings/batch-"+action, strings.NewReader(string(raw)))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(ctxkey.TenantID, tenant)
		c.Set(ctxkey.AdminID, actor.String())
		c.Set(auth.ContextTokenVersionKey, 1)
		security.SetGin(c, &security.TenantContext{TenantID: tenant, UserID: actor, AuthSource: security.AuthSourceAccessToken})
		return c, rec
	}
	actors := [2]uuid.UUID{uuid.New(), uuid.New()}
	var requests [2]*gin.Context
	var responses [2]*httptest.ResponseRecorder
	for i := range requests {
		actor := actors[i]
		require.NoError(t, db.Create(&admin.AdminUser{Base: model.Base{ID: actor}, TenantID: tenant, Username: admin.NewInternalUsername(), PasswordHash: "test", Role: admin.RoleAdmin, Status: admin.StatusActive}).Error)
		require.NoError(t, db.Create(&admin.TenantMembership{TenantID: tenant, UserID: actor, Role: admin.RoleAdmin, Status: admin.MembershipActive}).Error)
		filter := inventory.StockSettingsBatchPreviewBody{IncludeNormal: true,
			ProductSKUIDs: []string{skus[i+1].ID.String(), skus[i].ID.String()}}
		c, rec := request(actor, "preview", filter)
		handler.BatchPreviewStockSettings(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var preview struct {
			Data inventory.StockSettingsBatchPreviewResult
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &preview))
		require.EqualValues(t, 2, preview.Data.MatchedCount)
		require.Len(t, preview.Data.ScopeDigest, 64)
		requests[i], responses[i] = request(actor, "update", inventory.StockSettingsBatchUpdateBody{StockSettingsBatchPreviewBody: filter,
			WarningStock: 8 + i, SafetyStock: 1, ScopeDigest: preview.Data.ScopeDigest, Confirm: true})
	}
	untouched := product.ProductSKU{ProductID: item.ID, SKUCode: "INVPG-UNSELECTED", Stock: skus[0].Stock}
	require.NoError(t, db.Create(&untouched).Error)
	// A start barrier alone also passes with sequential requests. Hold the
	// common SKU until PostgreSQL sees both writers waiting in its lock chain.
	blocker := db.WithContext(ctx).Begin()
	require.NoError(t, blocker.Error)
	defer blocker.Rollback()
	var pid int
	require.NoError(t, blocker.Raw("SELECT pg_backend_pid() FROM product_skus WHERE id=? FOR UPDATE", skus[1].ID).Row().Scan(&pid))
	start := make(chan struct{})
	var workers sync.WaitGroup
	for _, c := range requests {
		workers.Go(func() {
			<-start
			handler.BatchUpdateStockSettings(c)
		})
	}
	close(start)
	started := time.Now()
	waiting, probeErr := waitForBlockedWriters(ctx, db, pid, len(requests))
	releaseErr := blocker.Rollback().Error
	workers.Wait()
	elapsed := time.Since(started)
	require.NoError(t, releaseErr)
	require.NoError(t, probeErr)
	require.Equal(t, len(requests), waiting)
	require.ElementsMatch(t, []int{http.StatusOK, http.StatusBadRequest}, []int{responses[0].Code, responses[1].Code},
		"overlapping writes: %s / %s", responses[0].Body.String(), responses[1].Body.String())
	var shared product.ProductSKU
	require.NoError(t, db.First(&shared, "id=?", skus[1].ID).Error)
	require.Equal(t, skus[1].Stock, shared.Stock)
	var excluded product.ProductSKU
	require.NoError(t, db.First(&excluded, "id=?", untouched.ID).Error)
	require.Equal(t, untouched.Stock, excluded.Stock)
	require.Equal(t, untouched.WarningStock, excluded.WarningStock)
	require.Equal(t, untouched.SafetyStock, excluded.SafetyStock)
	for i, original := range []product.ProductSKU{skus[0], third} {
		var got product.ProductSKU
		require.NoError(t, db.First(&got, "id=?", original.ID).Error)
		require.Equal(t, original.Stock, got.Stock)
		if responses[i].Code == http.StatusOK {
			require.Equal(t, 8+i, shared.WarningStock)
			require.Equal(t, shared.WarningStock, got.WarningStock)
			require.Equal(t, 1, got.SafetyStock)
		} else {
			require.Contains(t, responses[i].Body.String(), "selected SKU scope changed")
			require.Equal(t, original.WarningStock, got.WarningStock)
			require.Equal(t, original.SafetyStock, got.SafetyStock)
		}
	}
	// Both preflight and write must resolve the current membership, even
	// when an earlier request populated the user's permission cache.
	require.NoError(t, db.Model(&admin.TenantMembership{}).Where("tenant_id=? AND user_id=?", tenant, actors[0]).
		Update("status", admin.MembershipDisabled).Error)
	c, rec := request(actors[0], "preview", inventory.StockSettingsBatchPreviewBody{IncludeNormal: true})
	handler.BatchPreviewStockSettings(c)
	require.Equal(t, http.StatusForbidden, rec.Code)
	c, rec = request(actors[0], "update", inventory.StockSettingsBatchUpdateBody{Confirm: true, ConfirmAll: true})
	handler.BatchUpdateStockSettings(c)
	require.Equal(t, http.StatusForbidden, rec.Code)
	var audits int64
	require.NoError(t, db.Model(&operationlog.OperationLog{}).Where("tenant_id=? AND action=?", tenant, "inventory.stock_alert.batch_update").Count(&audits).Error)
	require.EqualValues(t, 1, audits)
	writeIntegrationSummary(t, fmt.Sprintf("blocked_writers %d overlap_wall_ms %d successful_audits %d revoked_requests_denied 2", waiting, elapsed.Milliseconds(), audits))
}

func TestInventoryPostgresThresholdRaceAndConcurrentRecovery(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	const tenant = int64(910304)
	productRow, skus := seedInventoryTenantSKUs(t, db, tenant, "SCOPE")
	config := &settings.Service{DB: db}
	svc := inventory.Service{DB: db, Settings: config, OpLog: &operationlog.Service{DB: db}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// No policy row exists. Exercise the real upsert from a separate
	// connection, and distinguish a lock timeout from any other SQL error.
	reader := db.WithContext(ctx).Begin()
	require.NoError(t, reader.Error)
	defer reader.Rollback()
	require.NoError(t, settings.LockInventoryPolicyForRead(reader))
	writer := db.WithContext(ctx).Begin()
	require.NoError(t, writer.Error)
	defer writer.Rollback()
	require.NoError(t, writer.Exec("SET LOCAL lock_timeout = '250ms'").Error)
	policy := []settings.PutItem{{GroupKey: "inventory", ItemKey: "inventory_stock_settings_batch_max_size", ItemValue: "17", ValueType: "number"}}
	require.ErrorContains(t, config.PutBulkTx(writer, policy), "55P03")
	require.NoError(t, writer.Rollback().Error)
	require.NoError(t, reader.Commit().Error)
	require.NoError(t, config.PutBulk(ctx, policy))
	filter := inventory.StockSettingsBatchPreviewBody{ProductID: productRow.ID.String(), IncludeNormal: true}
	preview, err := svc.PreviewStockSettingsBatch(ctx, tenant, filter)
	require.NoError(t, err)
	require.Equal(t, 17, preview.BatchMaxSize)
	require.EqualValues(t, 2, preview.MatchedCount)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, warning := range []int{7, 12} {
		go func() {
			<-start
			_, err := svc.BatchUpdateStockSettings(ctx, tenant, inventory.StockSettingsBatchUpdateBody{
				StockSettingsBatchPreviewBody: filter, WarningStock: warning, SafetyStock: 1, ScopeDigest: preview.ScopeDigest, Confirm: true,
			}, nil)
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	require.NotEqual(t, a == nil, b == nil, "exactly one writer may consume the old preview")
	require.ErrorContains(t, errors.Join(a, b), "selected SKU scope changed")
	require.NoError(t, ctx.Err())
	var rows []product.ProductSKU
	require.NoError(t, db.Where("product_id=?", productRow.ID).Find(&rows).Error)
	require.Len(t, rows, 2)
	require.Contains(t, []int{7, 12}, rows[0].WarningStock)
	require.Equal(t, rows[0].WarningStock, rows[1].WarningStock)
	expectedStock := map[uuid.UUID]*int{skus[0].ID: skus[0].Stock, skus[1].ID: skus[1].Stock}
	for _, row := range rows {
		require.Contains(t, expectedStock, row.ID)
		require.Equal(t, expectedStock[row.ID], row.Stock)
	}
	var audits int64
	require.NoError(t, db.Model(&operationlog.OperationLog{}).Where("tenant_id=? AND action=?", tenant, "inventory.stock_alert.batch_update").Count(&audits).Error)
	require.EqualValues(t, 1, audits)

	batch := inventory.InventorySyncBatch{TenantID: tenant, BatchNo: "expired-leases", Source: inventory.BatchSourceManual, Status: inventory.BatchStatusRunning, TotalCount: 5, RunningCount: 2, SuccessCount: 1, FailedCount: 1, SkippedCount: 1}
	require.NoError(t, db.Create(&batch).Error)
	expired := time.Now().UTC().Add(-time.Minute)
	tasks := make([]inventory.InventorySyncTask, 4)
	for i, status := range []string{inventory.StatusRunning, inventory.StatusRunning, inventory.StatusSuccess, inventory.StatusCancelled} {
		tasks[i] = inventory.InventorySyncTask{TenantID: tenant, ShopID: uuid.New(), ProductID: productRow.ID, Platform: "mock", BatchID: &batch.ID, Status: status, TaskType: inventory.TaskTypeInventorySync, Mode: "manual"}
		if status == inventory.StatusRunning {
			tasks[i].LockedUntil = &expired
		}
	}
	require.NoError(t, db.Create(&tasks).Error)
	gate := make(chan struct{})
	done := make(chan error, 4)
	for i := range 4 {
		go func() { <-gate; done <- svc.RecoverLeaseExpired(ctx, tasks[i%2].ID) }()
	}
	close(gate)
	for range 4 {
		require.NoError(t, <-done)
	}
	detail, err := svc.GetInventorySyncBatch(ctx, tenant, batch.ID, 10)
	require.NoError(t, err)
	require.Equal(t, inventory.BatchStatusPartialSuccess, detail.Status)
	require.Equal(t, 3, detail.FailedCount)
	require.Equal(t, detail.TotalCount, detail.FailedCount+detail.RunningCount+detail.PendingCount+detail.SuccessCount+detail.SkippedCount)
	require.Len(t, detail.RecentTasks, 4)
	unknown := 0
	for _, task := range detail.RecentTasks {
		if inventory.SyncResultUnknown(task.ErrorMessage) {
			unknown++
		}
	}
	require.Equal(t, 2, unknown)
	require.NotNil(t, detail.FinishedAt)
}
