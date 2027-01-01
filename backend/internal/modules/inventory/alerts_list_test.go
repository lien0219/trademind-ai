package inventory

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/tenantconfig"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"gorm.io/gorm"
)

func newInventoryAlertsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(
		&product.Product{},
		&product.ProductSKU{},
		&productpublish.ProductPublication{},
		&productpublish.ProductPublicationSKU{},
		&shop.Shop{},
		&tenantconfig.ShopInventoryOverride{},
		&warehouse.Warehouse{},
		&WarehouseStockBalance{},
		&InventorySyncTask{},
	))
	return db
}

func TestListInventoryCenterUsesWarehouseFactsAndScopedAvailability(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	item := product.Product{TenantID: 11, Source: "manual", Title: "Warehouse stock item", Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)
	projection := 13
	sku := product.ProductSKU{
		ProductID: item.ID, SKUCode: "CENTER-SKU-1", SKUName: "Center SKU", Stock: &projection,
		WarningStock: 8, SafetyStock: 2,
	}
	require.NoError(t, db.Create(&sku).Error)
	main := warehouse.Warehouse{TenantID: 11, Code: "MAIN", Name: "Main warehouse", Status: warehouse.StatusActive, IsDefault: true}
	second := warehouse.Warehouse{TenantID: 11, Code: "SECOND", Name: "Second warehouse", Status: warehouse.StatusActive}
	require.NoError(t, db.Create(&main).Error)
	require.NoError(t, db.Create(&second).Error)
	require.NoError(t, db.Create(&[]WarehouseStockBalance{
		{TenantID: 11, WarehouseID: main.ID, ProductSKUID: sku.ID, OnHand: 10, Reserved: 2, InTransit: 3, Damaged: 1, Version: 1},
		{TenantID: 11, WarehouseID: second.ID, ProductSKUID: sku.ID, OnHand: 4, Reserved: 1, Damaged: 0, Version: 1},
	}).Error)

	svc := &Service{DB: db}
	global, err := svc.ListInventoryCenter(context.Background(), CenterListQuery{TenantID: 11, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, global.Items, 1)
	row := global.Items[0]
	require.Equal(t, 13, row.ProjectionStock)
	require.Equal(t, 14, row.OnHandStock)
	require.Equal(t, 3, row.ReservedStock)
	require.Equal(t, 3, row.InTransitStock)
	require.Equal(t, 1, row.DamagedStock)
	require.Equal(t, 13, row.SellableStock)
	require.Equal(t, 10, row.AvailableStock)
	require.Equal(t, 2, row.WarehouseBalanceCount)
	require.Equal(t, reconciliationMatched, row.ReconciliationStatus)
	require.Equal(t, product.StockStatusNormal, row.StockStatus)
	require.Equal(t, centerInventoryScopeGlobal, row.InventoryScope)

	scoped, err := svc.ListInventoryCenter(context.Background(), CenterListQuery{
		TenantID: 11, WarehouseID: &main.ID, StockStatus: product.StockStatusLowStock, Page: 1, PageSize: 20,
	})
	require.NoError(t, err)
	require.Len(t, scoped.Items, 1)
	row = scoped.Items[0]
	require.Equal(t, main.ID, *row.WarehouseID)
	require.Equal(t, "MAIN", row.WarehouseCode)
	require.Equal(t, "Main warehouse", row.WarehouseName)
	require.Equal(t, 10, row.OnHandStock)
	require.Equal(t, 2, row.ReservedStock)
	require.Equal(t, 1, row.DamagedStock)
	require.Equal(t, 9, row.SellableStock)
	require.Equal(t, 7, row.AvailableStock)
	require.Equal(t, product.StockStatusLowStock, row.StockStatus)
	require.Equal(t, reconciliationMatched, row.ReconciliationStatus)
	require.Equal(t, centerInventoryScopeWarehouse, row.InventoryScope)
}

func TestListInventoryAlertsUsesCanonicalPublicationSKUColumn(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	item := product.Product{Source: "manual", Title: "Low stock item", Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)

	stock := 0
	sku := product.ProductSKU{
		ProductID:    item.ID,
		SKUCode:      "ALERT-SKU-1",
		SKUName:      "Alert SKU",
		Stock:        &stock,
		WarningStock: 5,
	}
	require.NoError(t, db.Create(&sku).Error)

	result, err := (&Service{DB: db}).ListInventoryAlerts(context.Background(), AlertsListQuery{
		Page:     1,
		PageSize: 20,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), result.Total)
	require.Len(t, result.Items, 1)
	require.Equal(t, sku.ID, result.Items[0].ProductSKUID)
	require.Contains(t, result.Items[0].AlertTypes, AlertTypeOutOfStock)
}

func TestListInventoryAlertsScopesTenant(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	for tenantID, code := range map[int64]string{11: "TENANT-11", 22: "TENANT-22"} {
		item := product.Product{TenantID: tenantID, Source: "manual", Title: code}
		require.NoError(t, db.Create(&item).Error)
		stock := 0
		sku := product.ProductSKU{ProductID: item.ID, SKUCode: code, SKUName: code, Stock: &stock, WarningStock: 5}
		require.NoError(t, db.Create(&sku).Error)
	}

	result, err := (&Service{DB: db}).ListInventoryAlerts(context.Background(), AlertsListQuery{
		TenantID: 11,
		Page:     1,
		PageSize: 20,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), result.Total)
	require.Len(t, result.Items, 1)
	require.Equal(t, "TENANT-11", result.Items[0].SKUCode)
}

func TestHasDuplicateInventorySyncScopesTenant(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	publicationSKU := uuid.New()
	for _, tenantID := range []int64{11, 22} {
		task := InventorySyncTask{
			TenantID: tenantID, ProductID: uuid.New(), PublicationSKUID: &publicationSKU,
			ShopID: uuid.New(), Platform: "mock", TaskType: TaskTypeInventorySync,
			Status: StatusPending, TargetStock: 7,
		}
		require.NoError(t, db.Create(&task).Error)
	}

	svc := &Service{DB: db}
	dup, err := svc.hasDuplicateInventorySync(context.Background(), 11, publicationSKU, 7)
	require.NoError(t, err)
	require.True(t, dup)

	dup, err = svc.hasDuplicateInventorySync(context.Background(), 33, publicationSKU, 7)
	require.NoError(t, err)
	require.False(t, dup)
}

func TestInventoryAlertsUseShopOverrideWithoutCrossTenantLeak(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	shopID := uuid.New()
	item := product.Product{TenantID: 11, Source: "manual", Title: "Shop threshold"}
	require.NoError(t, db.Create(&item).Error)
	stock := 8
	sku := product.ProductSKU{ProductID: item.ID, SKUCode: "OVERRIDE-8", Stock: &stock, WarningStock: 5}
	require.NoError(t, db.Create(&sku).Error)
	shopRow := shop.Shop{TenantID: 11, Platform: "mock", ShopName: "One", Status: "active"}
	shopRow.ID = shopID
	require.NoError(t, db.Create(&shopRow).Error)
	pub := productpublish.ProductPublication{TenantID: 11, ProductID: item.ID, ShopID: shopID, Platform: "mock", Status: "published"}
	require.NoError(t, db.Create(&pub).Error)
	bind := productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &sku.ID}
	require.NoError(t, db.Create(&bind).Error)
	require.NoError(t, db.Create(&tenantconfig.ShopInventoryOverride{TenantID: 11, ShopID: shopID, WarningStock: 12, Version: 1, UpdatedBy: uuid.New()}).Error)
	svc := &Service{DB: db}
	out, err := svc.ListInventoryAlerts(context.Background(), AlertsListQuery{TenantID: 11, ShopID: &shopID, AlertType: AlertTypeLowStock, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), out.Total)
	require.Len(t, out.Items, 1)
	require.Equal(t, 12, out.Items[0].WarningStock)
	require.Equal(t, product.StockStatusLowStock, out.Items[0].StockStatus)
	other, err := svc.ListInventoryAlerts(context.Background(), AlertsListQuery{TenantID: 22, ShopID: &shopID, AlertType: AlertTypeLowStock, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Zero(t, other.Total)
}

func TestAlertSummaryMatchesScopedListsAndBoundsQueries(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	svc := &Service{DB: db}
	item := product.Product{TenantID: 11, Title: "shared", Source: "manual"}
	require.NoError(t, db.Create(&item).Error)
	stock, zero, remote := 8, 0, 15
	low := product.ProductSKU{ProductID: item.ID, SKUCode: "shared", Stock: &stock, WarningStock: 10}
	empty := product.ProductSKU{ProductID: item.ID, SKUCode: "empty", Stock: &zero}
	require.NoError(t, db.Create(&low).Error)
	require.NoError(t, db.Create(&empty).Error)
	var shops []uuid.UUID
	for i, platform := range []string{"mock", "other", "denied"} {
		sh := shop.Shop{TenantID: 11, Platform: platform, ShopName: platform, Status: "active"}
		require.NoError(t, db.Create(&sh).Error)
		shops = append(shops, sh.ID)
		if i == 1 {
			require.NoError(t, db.Create(&tenantconfig.ShopInventoryOverride{TenantID: 11, ShopID: sh.ID, WarningStock: 5, Version: 1, UpdatedBy: uuid.New()}).Error)
		}
		for j := 0; j < 2; j++ {
			pub := productpublish.ProductPublication{TenantID: 11, ProductID: item.ID, ShopID: sh.ID, Platform: platform, Status: "published", ExternalProductID: uuid.NewString()}
			require.NoError(t, db.Create(&pub).Error)
			bind := productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &low.ID, Stock: &remote}
			require.NoError(t, db.Create(&bind).Error)
			require.NoError(t, db.Create(&productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &empty.ID, Stock: &zero}).Error)
			task := InventorySyncTask{TenantID: 11, ProductID: item.ID, PublicationSKUID: &bind.ID, ShopID: sh.ID, Platform: platform, TaskType: TaskTypeInventorySync, Status: StatusFailed}
			task.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			require.NoError(t, db.Create(&task).Error)
			if i == 1 {
				task.ID = uuid.New()
				task.Status = StatusPending
				task.CreatedAt = task.CreatedAt.Add(time.Second)
				require.NoError(t, db.Create(&task).Error)
			}
		}
	}
	var statements []string
	capture := func(tx *gorm.DB) {
		// GORM invokes query callbacks while compiling nested SELECTs too.
		if !tx.DryRun {
			statements = append(statements, tx.Statement.SQL.String())
		}
	}
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("inventory:observe_rows", capture))
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("inventory:observe_count", capture))
	for _, test := range []struct {
		tenant   int64
		ids      []uuid.UUID
		platform string
		want     [4]int64
	}{
		{11, nil, "", [4]int64{1, 1, 1, 1}},
		{11, []uuid.UUID{shops[0], shops[1], shops[0]}, "", [4]int64{1, 2, 2, 1}},
		{11, shops[:2], "OTHER", [4]int64{0, 1, 1, 0}},
		{11, shops[:1], "other", [4]int64{}},
		{22, shops, "", [4]int64{}},
	} {
		statements = nil
		result, err := svc.ReadAlertSummary(t.Context(), AlertSummaryQuery{TenantID: test.tenant, AllShops: test.ids == nil, ShopIDs: test.ids, Platform: test.platform})
		require.NoError(t, err)
		require.Len(t, statements, 3)
		for _, sql := range statements {
			require.NotContains(t, sql, "inventory_change_logs")
			require.NotContains(t, sql, "error_message")
			require.NotContains(t, sql, "LIMIT")
		}
		for i, kind := range []string{AlertTypeLowStock, AlertTypeOutOfStock, AlertTypePlatformStockMismatch, AlertTypeInventorySyncFailed} {
			n := []AlertCount{result.Low, result.Out, result.Mismatch, result.SyncFailed}[i]
			require.Equal(t, AlertCount{Total: test.want[i], SuccessfulBatches: 1}, n, "%s %s", kind, test.platform)
			list, err := svc.ListInventoryAlerts(t.Context(), AlertsListQuery{TenantID: test.tenant, AllowedShopIDs: test.ids, Platform: test.platform, AlertType: kind})
			require.NoError(t, err)
			require.Equal(t, n.Total, list.Total, kind)
			require.Len(t, list.Items, int(n.Total))
			for _, row := range list.Items {
				for _, p := range row.PlatformStocks {
					if test.ids != nil {
						require.Contains(t, test.ids, p.ShopID)
					}
					if test.platform != "" {
						require.Equal(t, strings.ToLower(test.platform), p.Platform)
					}
				}
			}
		}
	}
	list, err := svc.ListInventoryAlerts(t.Context(), AlertsListQuery{TenantID: 11, AllowedShopIDs: shops[:2], AlertType: "low_or_out"})
	require.NoError(t, err)
	require.EqualValues(t, 3, list.Total)
	ids := append([]uuid.UUID{}, shops[:2]...)
	for len(ids) <= alertShopBatchSize {
		ids = append(ids, uuid.New())
	}
	statements = nil
	boundary, err := svc.ReadAlertSummary(t.Context(), AlertSummaryQuery{TenantID: 11, ShopIDs: ids[:128]})
	require.NoError(t, err)
	require.Len(t, statements, 3)
	require.Equal(t, 1, boundary.Batches)
	statements = nil
	result, err := svc.ReadAlertSummary(t.Context(), AlertSummaryQuery{TenantID: 11, ShopIDs: ids})
	require.NoError(t, err)
	require.Len(t, statements, 6)
	require.Equal(t, 2, result.Low.SuccessfulBatches)
	require.EqualValues(t, 2, result.Out.Total)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = svc.ReadAlertSummary(ctx, AlertSummaryQuery{TenantID: 11, AllShops: true})
	require.ErrorIs(t, err, context.Canceled)
	_, err = svc.ReadAlertSummary(t.Context(), AlertSummaryQuery{TenantID: 11})
	require.Error(t, err)
	require.Len(t, statements, 6)
	require.NoError(t, db.Migrator().DropTable(&InventorySyncTask{}))
	result, err = svc.ReadAlertSummary(t.Context(), AlertSummaryQuery{TenantID: 11, ShopIDs: shops[:2]})
	require.NoError(t, err)
	require.Equal(t, 1, result.SyncFailed.FailedBatches)
	require.EqualValues(t, 2, result.Out.Total)
	require.EqualValues(t, 2, result.Mismatch.Total)
}

func TestAlertBindingsAndBatchTargetsStayWithinSelectedShop(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	svc := Service{DB: db}
	item := product.Product{TenantID: 7, Title: "shared", Source: "manual"}
	require.NoError(t, db.Create(&item).Error)
	stock := 3
	sku := product.ProductSKU{ProductID: item.ID, Stock: &stock, WarningStock: 6, SafetyStock: 3, SKUCode: "shared"}
	require.NoError(t, db.Create(&sku).Error)
	var stores, bindings []uuid.UUID
	for _, platform := range []string{"first", "second"} {
		store := shop.Shop{TenantID: 7, Platform: platform, ShopName: platform}
		require.NoError(t, db.Create(&store).Error)
		stores = append(stores, store.ID)
		pub := productpublish.ProductPublication{TenantID: 7, ProductID: item.ID, ShopID: store.ID, Platform: platform, Status: "published"}
		require.NoError(t, db.Create(&pub).Error)
		line := productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &sku.ID, Stock: &stock}
		require.NoError(t, db.Create(&line).Error)
		bindings = append(bindings, line.ID)
	}
	q := AlertsListQuery{TenantID: 7, AllowedShopIDs: stores, AlertType: "low_or_out"}
	page, err := svc.ListInventoryAlerts(t.Context(), q)
	require.NoError(t, err)
	require.Zero(t, page.Total, "safety is not low stock")
	require.NoError(t, db.Model(&sku).Update("stock", nil).Error)
	page, err = svc.ListInventoryAlerts(t.Context(), q)
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	large := append([]uuid.UUID{}, stores...)
	for len(large) < 513 {
		large = append(large, uuid.New())
	}
	wide, err := svc.ListInventoryAlerts(t.Context(), AlertsListQuery{TenantID: 7, AllowedShopIDs: large, AlertType: q.AlertType})
	require.NoError(t, err)
	require.Equal(t, page.Total, wide.Total)
	require.Len(t, wide.Items, 2)

	require.NoError(t, db.AutoMigrate(&product.ProductPlatformPublishConfig{}))
	for _, scope := range []struct {
		tenant int64
		shops  []uuid.UUID
		want   int64
	}{
		{7, stores[:1], 0}, {7, []uuid.UUID{}, 0}, {8, nil, 0}, {7, large, 1},
	} {
		query := db.Model(&product.ProductSKU{}).Where("id=?", sku.ID)
		update := product.RestrictSKUStockUpdate(query, scope.tenant, scope.shops).Updates(product.StockThresholdUpdates(6, 3))
		require.NoError(t, update.Error)
		require.Equal(t, scope.want, update.RowsAffected)
	}

	body := CreateInventorySyncBatchBody{Source: BatchSourceInventoryAlert, allowedShops: stores, ProductSKUIDs: []string{sku.ID.String()}}
	_, err = svc.queryInventoryBatchCandidates(t.Context(), 7, body)
	require.Error(t, err)
	body.PublicationSKUIDs = []string{bindings[0].String()}
	rows, err := svc.queryInventoryBatchCandidates(t.Context(), 7, body)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, stores[0], rows[0].ShopID)
	body.allowedShops = stores[1:]
	_, err = svc.queryInventoryBatchCandidates(t.Context(), 7, body)
	require.Error(t, err)
	preview, err := svc.PreviewStockSettingsBatch(t.Context(), 7, StockSettingsBatchPreviewBody{allowedShops: stores, ShopID: stores[0].String(), ProductSKUIDs: body.ProductSKUIDs, IncludeNormal: true})
	require.NoError(t, err)
	require.Zero(t, preview.MatchedCount, "a global setting cannot be applied to just one shop")
	for _, status := range []string{StatusFailed, StatusSuccess} {
		task := InventorySyncTask{TenantID: 7, ShopID: stores[0], ProductID: item.ID, PublicationSKUID: &bindings[0], Status: status}
		task.CreatedAt = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
		require.NoError(t, db.Create(&task).Error)
	}
	q.AlertType = AlertTypeInventorySyncFailed
	page, err = svc.ListInventoryAlerts(t.Context(), q)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, StatusFailed, page.Items[0].LastSyncStatus)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}))
	batch := InventorySyncBatch{TenantID: 7, BatchNo: "multi", Source: BatchSourceInventoryAlert, TotalCount: 2}
	require.NoError(t, db.Create(&batch).Error)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("tenant_id=?", 7).Updates(map[string]any{"batch_id": batch.ID, "product_sku_id": sku.ID}).Error)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("tenant_id=? AND status=?", 7, StatusSuccess).Update("shop_id", stores[1]).Error)
	tasks, err := svc.listTasks(t.Context(), 7, stores[:1], ListQuery{})
	require.NoError(t, err)
	require.EqualValues(t, 1, tasks.Total)
	require.Len(t, tasks.Items, 1)
	require.Equal(t, sku.SKUCode, tasks.Items[0].SKUCode)
	require.Equal(t, "first", tasks.Items[0].ShopName)
	_, err = svc.readTask(t.Context(), 7, tasks.Items[0].ID, stores[1:])
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = svc.readBatch(t.Context(), 7, batch.ID, 20, stores[:1])
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = svc.retryBatch(t.Context(), 7, batch.ID, nil, stores[:1])
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	all, err := svc.readBatch(t.Context(), 7, batch.ID, 20, stores)
	require.NoError(t, err)
	require.Equal(t, batch.ID, all.ID)
	q.AllowedShopIDs = []uuid.UUID{}
	q.ShopID = &stores[0]
	_, err = svc.ListInventoryAlerts(t.Context(), q)
	require.Error(t, err)
}

func TestSyncRetryDoesNotReassignConcurrentAttempt(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}))
	first := InventorySyncBatch{TenantID: 7, BatchNo: "first", Source: BatchSourceFailedRetry}
	second := InventorySyncBatch{TenantID: 7, BatchNo: "second", Source: BatchSourceFailedRetry}
	require.NoError(t, db.Create(&first).Error)
	require.NoError(t, db.Create(&second).Error)
	task := InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), Status: StatusFailed, ErrorMessage: "failed"}
	require.NoError(t, db.Create(&task).Error)
	var old InventorySyncTask
	require.NoError(t, db.Select(retryColumns).First(&old, "id=?", task.ID).Error)
	require.NoError(t, claimSyncRetry(db, old, &first))
	require.Error(t, claimSyncRetry(db, old, &second))
	var claimed InventorySyncTask
	require.NoError(t, db.First(&claimed, "id=?", task.ID).Error)
	require.Equal(t, StatusPending, claimed.Status)
	require.Equal(t, &first.ID, claimed.BatchID)
	require.Empty(t, claimed.ErrorMessage)
	require.NoError(t, db.Model(&task).Updates(map[string]any{"status": StatusFailed, "updated_at": old.UpdatedAt.Add(time.Minute)}).Error)
	claimed.Status = StatusFailed
	require.Error(t, claimSyncRetry(db, claimed, &second))
	require.NoError(t, db.First(&claimed, "id=?", task.ID).Error)
	require.Equal(t, StatusFailed, claimed.Status)
	require.Equal(t, &first.ID, claimed.BatchID)
}
