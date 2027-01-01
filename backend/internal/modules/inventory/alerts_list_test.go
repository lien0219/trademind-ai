package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/modules/tenantconfig"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"github.com/trademind-ai/trademind/backend/internal/pkg/tasklease"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
	"github.com/trademind-ai/trademind/backend/internal/rdb"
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

	filter := StockSettingsBatchPreviewBody{IncludeNormal: true, allowedShops: []uuid.UUID{shopID}, ProductSKUIDs: []string{sku.ID.String()}}
	preview := func() string {
		res, err := svc.PreviewStockSettingsBatch(t.Context(), 11, filter)
		require.NoError(t, err)
		require.EqualValues(t, 1, res.MatchedCount)
		return res.ScopeDigest
	}
	digest := preview()
	filter.allowedShops = append(filter.allowedShops, uuid.New())
	require.NotEqual(t, digest, preview(), "permission changes invalidate the same SKU result")
	filter.allowedShops = filter.allowedShops[:1]
	require.NoError(t, db.Model(&bind).UpdateColumn("bind_status", "bound").Error)
	require.NotEqual(t, digest, preview())
	digest = preview()
	require.NoError(t, db.Model(&shopRow).UpdateColumn("auth_status", "revoked").Error)
	require.NotEqual(t, digest, preview())
	digest = preview()
	require.NoError(t, db.Model(&tenantconfig.ShopInventoryOverride{}).Where("tenant_id=? AND shop_id=?", 11, shopID).Updates(map[string]any{"warning_stock": 13, "version": 2}).Error)
	update := StockSettingsBatchUpdateBody{StockSettingsBatchPreviewBody: filter, ScopeDigest: digest, WarningStock: 14, Confirm: true}
	_, err = svc.BatchUpdateStockSettings(t.Context(), 11, update, nil)
	require.ErrorIs(t, err, errStockScopeChanged)
	require.NoError(t, db.Model(&item).Update("status", product.StatusArchived).Error)
	result, err := svc.PreviewStockSettingsBatch(t.Context(), 11, filter)
	require.NoError(t, err)
	require.Zero(t, result.MatchedCount)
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

// Intercept LPUSH before dialing. A failed reply is deliberately ambiguous.
type fakeInventoryQueue struct {
	calls    int
	depth    int64
	probeErr error
	reserved []string
	scanErr  error
	watchErr error
	onPush   func() error
}

func (*fakeInventoryQueue) DialHook(next redis.DialHook) redis.DialHook { return next }
func (q *fakeInventoryQueue) ProcessPipelineHook(_ redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(_ context.Context, cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			switch cmd.Name() {
			case "multi", "exec":
			case "llen":
				cmd.(*redis.IntCmd).SetVal(q.depth)
			default:
				return errors.New("unexpected probe pipeline command")
			}
		}
		return q.watchErr
	}
}
func (q *fakeInventoryQueue) ProcessHook(_ redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "watch" || cmd.Name() == "unwatch" {
			return nil
		}
		if cmd.Name() == "scan" {
			cmd.(*redis.ScanCmd).SetVal([]string{"inventory:sync:tasks:processing:slot"}, 0)
			return q.scanErr
		}
		if cmd.Name() == "lrange" {
			cmd.(*redis.StringSliceCmd).SetVal(q.reserved)
			return nil
		}
		if cmd.Name() == "llen" {
			cmd.(*redis.IntCmd).SetVal(q.depth)
			return q.probeErr
		}
		if cmd.Name() != "lpush" {
			return errors.New("unexpected redis command")
		}
		q.calls++
		if q.onPush != nil {
			return q.onPush()
		}
		if q.calls == 2 {
			return context.DeadlineExceeded
		}
		return nil
	}
}

func TestInventoryRetryGroupRollsBackStaleSelectionAndTracksDispatch(t *testing.T) {
	ctx := t.Context()
	db := newInventoryAlertsTestDB(t)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}, &operationlog.OperationLog{}))
	store := shop.Shop{TenantID: 7, Platform: "mock", ShopName: "retry"}
	require.NoError(t, db.Create(&store).Error)
	original := InventorySyncBatch{TenantID: 7, BatchNo: "previous", Source: BatchSourceManual, Status: BatchStatusFailed, FailedCount: 3, SkippedCount: 1, TotalCount: 4}
	require.NoError(t, db.Create(&original).Error)
	rows := make([]InventorySyncTask, 3)
	for i := range rows {
		rows[i] = InventorySyncTask{TenantID: 7, BatchID: &original.ID, BatchNo: original.BatchNo, ShopID: store.ID, ProductID: uuid.New(), Status: StatusFailed, ErrorMessage: "previous failure", Input: []byte("{\"targetStock\":5}"), Output: []byte("{\"evidence\":true}")}
	}
	require.NoError(t, db.Create(&rows).Error)
	queue := &fakeInventoryQueue{}
	client := redis.NewClient(&redis.Options{Addr: "invalid.invalid:0"})
	client.AddHook(queue)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	svc := Service{DB: db, Redis: &rdb.Client{Client: client}, QueueEnabled: true, OpLog: &operationlog.Service{DB: db}}
	selected := append([]InventorySyncTask(nil), rows...)
	selected[1].UpdatedAt = selected[1].UpdatedAt.Add(time.Minute)
	target := InventorySyncBatch{TenantID: 7, Source: BatchSourceFailedRetry, Status: BatchStatusRunning, TotalCount: 3, PendingCount: 3}
	require.Error(t, svc.retryInventoryGroup(ctx, selected, &target, true, nil))
	require.Zero(t, queue.calls)
	var count int64
	require.NoError(t, db.Model(&InventorySyncBatch{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("batch_id=? AND status=?", original.ID, StatusFailed).Count(&count).Error)
	require.EqualValues(t, 3, count)
	_, err := svc.retrySelected(ctx, 7, []uuid.UUID{rows[0].ID, rows[1].ID, rows[2].ID}, nil, []uuid.UUID{store.ID})
	require.ErrorContains(t, err, "dispatched 2/3")
	require.Equal(t, 3, queue.calls)
	var audit operationlog.OperationLog
	require.NoError(t, db.Where("action=?", "inventory.sync_batch.retry_failed").First(&audit).Error)
	require.Equal(t, "failed", audit.Status)
	require.Contains(t, audit.Message, "dispatched=2")
	var old, next InventorySyncBatch
	require.NoError(t, db.First(&old, "id=?", original.ID).Error)
	require.Equal(t, 1, old.TotalCount)
	require.Equal(t, 1, old.SkippedCount)
	require.Zero(t, old.FailedCount)
	require.NoError(t, db.First(&next, "id<>?", old.ID).Error)
	require.Equal(t, 3, next.TotalCount)
	require.Equal(t, 2, next.PendingCount)
	require.Equal(t, 1, next.FailedCount)
	require.Nil(t, next.FinishedAt)
	var moved []InventorySyncTask
	require.NoError(t, db.Where("batch_id=?", next.ID).Order("id").Find(&moved).Error)
	require.Len(t, moved, 3)
	require.Equal(t, StatusFailed, moved[1].Status)
	require.Contains(t, moved[1].ErrorMessage, "dispatch")
	require.JSONEq(t, string(rows[0].Input), string(moved[1].Input))
	require.JSONEq(t, string(rows[0].Output), string(moved[1].Output))
	queue.depth = 2
	require.NoError(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)))
	queue.depth, queue.probeErr = 0, context.DeadlineExceeded
	require.ErrorIs(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)), context.DeadlineExceeded)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("batch_id=? AND status=?", next.ID, StatusPending).Count(&count).Error)
	require.EqualValues(t, 2, count)
	queue.probeErr = nil
	queue.scanErr = context.DeadlineExceeded
	require.ErrorIs(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)), context.DeadlineExceeded)
	queue.scanErr = nil
	queue.watchErr = redis.TxFailedErr
	require.ErrorIs(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)), redis.TxFailedErr)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("batch_id=? AND status=?", next.ID, StatusPending).Count(&count).Error)
	require.EqualValues(t, 2, count)
	queue.watchErr = nil
	queue.reserved = []string{fmt.Sprintf(`{"taskId":%q,"version":1}`, moved[0].ID.String())}
	require.NoError(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)))
	var remaining []uuid.UUID
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("status=?", StatusPending).Pluck("id", &remaining).Error)
	require.Equal(t, []uuid.UUID{moved[0].ID}, remaining)
	queue.reserved = []string{"", "{", fmt.Sprintf(`{"taskId":%q}`, moved[0].ID.String()),
		fmt.Sprintf(`{"taskId":%q,"version":-1}`, moved[0].ID.String())}
	require.NoError(t, svc.RecoverPending(ctx, time.Now().Add(time.Minute)))
	require.Equal(t, 3, queue.calls)
	var final InventorySyncBatch
	require.NoError(t, db.First(&final, "id=?", next.ID).Error)
	require.Equal(t, 3, final.FailedCount)
	require.Nil(t, final.StartedAt)
	require.NotNil(t, final.FinishedAt)
}

func TestInventoryReservationsDoNotStarveTheNextTenant(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	queue := &fakeInventoryQueue{}
	client := redis.NewClient(&redis.Options{Addr: "invalid.invalid:0"})
	client.AddHook(queue)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	svc := Service{DB: db, QueueEnabled: true, Redis: &rdb.Client{Client: client}}
	for i := range 51 {
		task := InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), Status: StatusPending}
		task.UpdatedAt = time.Date(2025, 1, 1, 0, i, 0, 0, time.UTC)
		if i == 50 {
			task.TenantID = 8
		}
		require.NoError(t, db.Create(&task).Error)
		if i < 50 {
			queue.reserved = append(queue.reserved, fmt.Sprintf(`{"taskId":%q}`, task.ID.String()))
		}
	}
	cutoff := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	reservations := queue.reserved
	queue.reserved = make([]string, 257)
	require.Error(t, svc.RecoverPending(t.Context(), cutoff))
	var n int64
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("status=?", StatusPending).Count(&n).Error)
	require.EqualValues(t, 51, n)
	queue.reserved = reservations
	require.NoError(t, svc.RecoverPending(t.Context(), cutoff))
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("tenant_id=? AND status=?", 7, StatusPending).Count(&n).Error)
	require.EqualValues(t, 50, n)
	require.NoError(t, db.Model(&InventorySyncTask{}).Where("tenant_id=? AND status=?", 8, StatusFailed).Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.Zero(t, queue.calls)
}

func TestLostInventoryPushReplyCannotFailClaimedVersion(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	ctx := t.Context()
	row := InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), Status: StatusPending}
	require.NoError(t, db.Create(&row).Error)
	client := redis.NewClient(&redis.Options{Addr: "invalid.invalid:0"})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	svc := Service{DB: db, Redis: &rdb.Client{Client: client}, QueueEnabled: true}
	client.AddHook(&fakeInventoryQueue{onPush: func() error {
		_, _, ok, err := svc.tryClaimInventorySyncTask(ctx, row.ID, "worker", time.Minute, &row.LockVersion)
		require.NoError(t, err)
		require.True(t, ok)
		return context.DeadlineExceeded
	}})
	require.ErrorIs(t, svc.enqueueOrRunInventoryTask(ctx, row), context.DeadlineExceeded)
	var saved InventorySyncTask
	require.NoError(t, db.First(&saved, "id=?", row.ID).Error)
	require.Equal(t, StatusRunning, saved.Status)
	require.NotNil(t, saved.ExecutionID)
	require.Greater(t, saved.LockVersion, row.LockVersion)
}

func TestInventoryLeaseGuardsSideEffectsAndDelayedDelivery(t *testing.T) {
	ctx := t.Context()
	db := newInventoryAlertsTestDB(t)
	svc := Service{DB: db}
	task := InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), Status: StatusPending, LockVersion: 2}
	require.NoError(t, db.Create(&task).Error)
	stale := 0
	_, _, ok, err := svc.tryClaimInventorySyncTask(ctx, task.ID, "old", time.Minute, &stale)
	require.NoError(t, err)
	require.False(t, ok)
	row, claim, ok, err := svc.tryClaimInventorySyncTask(ctx, task.ID, "owner", time.Minute, &task.LockVersion)
	require.NoError(t, err)
	require.True(t, ok)
	_, _, ok, err = svc.tryClaimInventorySyncTask(ctx, task.ID, "duplicate", time.Minute, nil)
	require.NoError(t, err)
	require.False(t, ok)
	changed, err := svc.failUnclaimed(ctx, task, "lost ack", nil)
	require.NoError(t, err)
	require.False(t, changed)
	failure := errors.New("mirror failed")
	finish := func(apply func(*gorm.DB) error) error {
		return svc.finishInventorySyncTask(ctx, row, "owner", claim, map[string]any{"status": StatusSuccess}, apply)
	}
	require.ErrorIs(t, finish(func(*gorm.DB) error { return failure }), failure)
	require.NoError(t, svc.validateInventoryLease(ctx, row, "owner", claim))
	require.NoError(t, db.Model(&task).UpdateColumn("target_stock", 12).Error)
	require.ErrorIs(t, svc.validateInventoryLease(ctx, row, "owner", claim), tasklease.ErrLeaseLost)
	require.ErrorIs(t, finish(nil), tasklease.ErrLeaseLost)
	require.NoError(t, db.Model(&task).UpdateColumn("target_stock", row.TargetStock).Error)
	require.NoError(t, db.Model(&task).Update("locked_until", time.Now().UTC().Add(-time.Minute)).Error)
	called := false
	require.ErrorIs(t, finish(func(*gorm.DB) error { called = true; return nil }), tasklease.ErrLeaseLost)
	require.False(t, called)
	require.NoError(t, svc.RecoverLeaseExpired(ctx, task.ID))
	var recovered InventorySyncTask
	require.NoError(t, db.First(&recovered, "id=?", task.ID).Error)
	require.True(t, SyncResultUnknown(recovered.ErrorMessage))
	require.Error(t, claimSyncRetry(db, recovered, nil))
	require.NoError(t, db.Model(&task).Updates(map[string]any{"status": StatusSuccess, "lock_version": claim.LeaseVersion + 1}).Error)
	require.ErrorIs(t, finish(nil), tasklease.ErrLeaseLost)
	err = svc.finishUnknown(ctx, row, "owner", claim, "provider accepted, local persistence unconfirmed")
	require.ErrorIs(t, err, tasklease.ErrLeaseLost)
	require.True(t, SyncResultUnknown(SyncDispatchMessage(err)))
	require.Contains(t, SyncDispatchMessage(err), task.ID.String())
	require.NoError(t, svc.RecoverLeaseExpired(ctx, task.ID))
	require.NoError(t, db.First(&recovered, "id=?", task.ID).Error)
	require.Equal(t, StatusSuccess, recovered.Status)
}

func TestFixedThresholdSelectionCannotShrinkOrSubstitute(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	svc := Service{DB: db}
	item := product.Product{TenantID: 7, Source: "manual", Title: "fixed scope", Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)
	skus := []product.ProductSKU{{ProductID: item.ID, SKUCode: "first"}, {ProductID: item.ID, SKUCode: "second"}}
	require.NoError(t, db.Create(&skus).Error)
	body := StockSettingsBatchPreviewBody{ProductSKUIDs: []string{skus[0].ID.String(), skus[1].ID.String()}, IncludeNormal: true}
	result, err := svc.PreviewStockSettingsBatch(t.Context(), 7, body)
	require.NoError(t, err)
	require.EqualValues(t, 2, result.MatchedCount)
	revoked := body
	revoked.allowedShops = []uuid.UUID{}
	_, err = svc.BatchUpdateStockSettings(t.Context(), 7, StockSettingsBatchUpdateBody{StockSettingsBatchPreviewBody: revoked, Confirm: true, WarningStock: 12, SafetyStock: 3}, nil)
	require.Error(t, err)
	require.NoError(t, db.Delete(&skus[1]).Error)
	require.NoError(t, db.Create(&product.ProductSKU{ProductID: item.ID, SKUCode: "replacement"}).Error)
	update := StockSettingsBatchUpdateBody{StockSettingsBatchPreviewBody: body, Confirm: true, WarningStock: 12, SafetyStock: 3}
	_, err = svc.BatchUpdateStockSettings(t.Context(), 7, update, nil)
	require.ErrorContains(t, err, "scope changed")
	var n int64
	require.NoError(t, db.Model(&product.ProductSKU{}).Where("warning_stock=12").Count(&n).Error)
	require.Zero(t, n)
}

func TestInventoryDispatchCancelledOnlyClosesUnclaimedVersions(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}))
	b := InventorySyncBatch{TenantID: 7, BatchNo: "cancel", Source: BatchSourceManual, Status: BatchStatusRunning, TotalCount: 2, PendingCount: 2}
	require.NoError(t, db.Create(&b).Error)
	tasks := []InventorySyncTask{
		{TenantID: 7, ProductID: uuid.New(), ShopID: uuid.New(), BatchID: &b.ID, Status: StatusPending},
		{TenantID: 7, ProductID: uuid.New(), ShopID: uuid.New(), BatchID: &b.ID, Status: StatusPending, LockVersion: 3},
	}
	require.NoError(t, db.Create(&tasks).Error)
	tasks[1].LockVersion--
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc := Service{DB: db, QueueEnabled: true}
	require.ErrorIs(t, svc.dispatchInventoryBatch(ctx, b, tasks, nil, false), context.Canceled)
	var actual InventorySyncBatch
	require.NoError(t, db.First(&actual, "id=?", b.ID).Error)
	require.Equal(t, 1, actual.PendingCount)
	require.Equal(t, 1, actual.FailedCount)
	require.True(t, inventoryOutcomeUncertain(errors.New("connection reset by peer")))
	require.False(t, inventoryOutcomeUncertain(platformp.ErrPlatformInventorySyncPermissionDenied))
	require.True(t, inventoryOutcomeUncertain(errors.New("permission denied")), "untyped adapter text is not evidence of rejection")
	require.True(t, inventoryOutcomeUncertain(fmt.Errorf("wrapped: %w", platformp.ErrInventoryUnconfirmed)))
	require.False(t, inventoryOutcomeUncertain(fmt.Errorf("wrapped: %w", platformp.InventoryNotSent(context.DeadlineExceeded))))
	require.True(t, inventoryOutcomeUncertain(errors.New("HTTP status 502")))
	require.True(t, inventoryOutcomeUncertain(errors.New("json: cannot unmarshal string")))
}

func TestInventoryMockBatchCommitsMirrorOnceOnDuplicateDelivery(t *testing.T) {
	platformp.Bootstrap()
	ctx := t.Context()
	db := newInventoryAlertsTestDB(t)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}, &InventoryChangeLog{}, &shop.ShopAuthToken{}, &operationlog.OperationLog{}))
	svc := Service{DB: db, Shops: &shop.Service{DB: db}, OpLog: &operationlog.Service{DB: db}}
	item := product.Product{TenantID: 7, Title: "sync", Source: "manual", Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)
	stock, prior := 7, 2
	sku := product.ProductSKU{ProductID: item.ID, SKUCode: "sync-mock", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)
	store := shop.Shop{TenantID: 7, Platform: "mock", ShopName: "sync", Status: shop.StatusActive, AuthStatus: shop.AuthAuthorized}
	require.NoError(t, db.Create(&store).Error)
	pub := productpublish.ProductPublication{TenantID: 7, ProductID: item.ID, ShopID: store.ID, Platform: store.Platform, Status: "published", ExternalProductID: "listing"}
	require.NoError(t, db.Create(&pub).Error)
	line := productpublish.ProductPublicationSKU{PublicationID: pub.ID, ProductSKUID: &sku.ID, ExternalSKUID: "listing-sku", Stock: &prior}
	require.NoError(t, db.Create(&line).Error)
	batch, err := svc.CreateInventorySyncBatch(ctx, 7, CreateInventorySyncBatchBody{Source: BatchSourceManual, PublicationSKUIDs: []string{line.ID.String()}}, nil)
	require.NoError(t, err)
	require.Equal(t, BatchStatusSuccess, batch.Status)
	require.Equal(t, 1, batch.SuccessCount)
	require.Equal(t, 1, batch.TotalCount)
	require.NotNil(t, batch.StartedAt)
	require.NotNil(t, batch.FinishedAt)
	var task InventorySyncTask
	require.NoError(t, db.Where("batch_id=?", batch.ID).First(&task).Error)
	require.Equal(t, StatusSuccess, task.Status)
	require.NoError(t, svc.ProcessQueuedTask(ctx, task.ID, "duplicate"))
	var mirror productpublish.ProductPublicationSKU
	require.NoError(t, db.First(&mirror, "id=?", line.ID).Error)
	require.Equal(t, &stock, mirror.Stock)
	var changes []InventoryChangeLog
	require.NoError(t, db.Find(&changes).Error)
	require.Len(t, changes, 1)
	require.Equal(t, prior, changes[0].BeforeStock)
	require.Equal(t, stock, changes[0].AfterStock)
	require.Equal(t, fmt.Sprintf("inventory_sync:%s:%d", task.ID, task.LockVersion), changes[0].BusinessEventKey)
	var audits int64
	require.NoError(t, db.Model(&operationlog.OperationLog{}).Where("action=? AND resource_id=? AND status=?", "inventory.sync.success", task.ID.String(), "success").Count(&audits).Error)
	require.EqualValues(t, 1, audits)

	// Replaying an older failed task must not overwrite this success. A
	// subsequent unknown attempt must also block the old retry route.
	stale := InventorySyncTask{TenantID: 7, ShopID: store.ID, ProductID: item.ID, ProductSKUID: &sku.ID, PublicationID: &pub.ID, PublicationSKUID: &line.ID, Platform: "mock", Status: StatusFailed, TargetStock: prior}
	stale.CreatedAt = task.CreatedAt.Add(-time.Minute)
	require.NoError(t, db.Create(&stale).Error)
	_, err = svc.RetryInventorySyncTasksIntoBatch(ctx, 7, []uuid.UUID{stale.ID}, nil)
	require.ErrorContains(t, err, "newer listing sync")
	uncertain := InventorySyncTask{TenantID: 7, ShopID: store.ID, ProductID: item.ID, PublicationSKUID: &line.ID, Status: StatusFailed, ErrorMessage: UnknownInventoryResult}
	uncertain.CreatedAt = task.CreatedAt.Add(time.Minute)
	require.NoError(t, db.Create(&uncertain).Error)
	_, err = svc.RetryInventorySyncTasksIntoBatch(ctx, 7, []uuid.UUID{stale.ID}, nil)
	require.ErrorContains(t, err, UnknownInventoryResult)
	// A later ordinary failure cannot hide an unresolved platform result.
	newer := InventorySyncTask{TenantID: 7, ShopID: store.ID, ProductID: item.ID, PublicationSKUID: &line.ID, Status: StatusFailed}
	newer.CreatedAt = uncertain.CreatedAt.Add(time.Minute)
	require.NoError(t, db.Create(&newer).Error)
	_, err = svc.RetryInventorySyncTasksIntoBatch(ctx, 7, []uuid.UUID{newer.ID}, nil)
	require.ErrorContains(t, err, UnknownInventoryResult)
	_, err = svc.CreateInventorySyncBatch(ctx, 7, CreateInventorySyncBatchBody{Source: BatchSourceManual, PublicationSKUIDs: []string{line.ID.String()}, Force: true}, nil)
	require.ErrorIs(t, err, errListingUncertain)
	var batches int64
	require.NoError(t, db.Model(&InventorySyncBatch{}).Count(&batches).Error)
	require.EqualValues(t, 1, batches)

	// Simulate an in-flight write prepared for this account and binding.
	token := shop.ShopAuthToken{ShopID: store.ID, Platform: store.Platform, TokenVersion: 1}
	require.NoError(t, db.Create(&token).Error)
	target := inventoryWriteTarget{task: &task, store: &store, pub: &pub, sku: &sku, productUpdatedAt: item.UpdatedAt, line: &mirror,
		auth: shop.ProviderAuthRevision{ID: token.ID, Version: token.TokenVersion, UpdatedAt: token.UpdatedAt}}
	require.NoError(t, target.validate(db, false))
	for _, change := range []struct {
		model any
		id    uuid.UUID
		key   string
		value any
	}{
		{&shop.ShopAuthToken{}, token.ID, "token_version", 2}, {&shop.ShopAuthToken{}, token.ID, "reauthorization_required", true}, {&shop.Shop{}, store.ID, "status", "disabled"},
		{&productpublish.ProductPublicationSKU{}, mirror.ID, "product_sku_id", uuid.New()}, {&product.ProductSKU{}, sku.ID, "stock", 9}, {&productpublish.ProductPublication{}, pub.ID, "status", "archived"}, {&product.Product{}, item.ID, "updated_at", item.UpdatedAt.Add(time.Second)},
	} {
		tx := db.Begin()
		require.NoError(t, tx.Error)
		require.NoError(t, tx.Model(change.model).Where("id=?", change.id).UpdateColumn(change.key, change.value).Error)
		err := target.validate(tx, true)
		require.NoError(t, tx.Rollback().Error)
		require.ErrorIs(t, err, errListingChanged, change.key)
	}
}

func TestThresholdPreviewBindsTailActorPolicyAndPriorWrite(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&settings.Setting{}))
	limit := settings.Setting{GroupKey: "inventory", ItemKey: "inventory_stock_settings_batch_max_size", ItemValue: "101"}
	require.NoError(t, db.Create(&limit).Error)
	svc := Service{DB: db, Settings: &settings.Service{DB: db}}
	actor := uuid.New()
	item := product.Product{TenantID: 7, Source: "manual", Title: "scope", Status: product.StatusDraft}
	require.NoError(t, db.Create(&item).Error)
	skus := make([]product.ProductSKU, 101)
	for i := range skus {
		skus[i] = product.ProductSKU{ProductID: item.ID, SKUCode: fmt.Sprintf("preview-%03d", i)}
		skus[i].UpdatedAt = time.Now().UTC().Add(-time.Duration(i) * time.Minute)
	}
	require.NoError(t, db.CreateInBatches(&skus, 25).Error)
	filter := StockSettingsBatchPreviewBody{actor: &actor, IncludeNormal: true, PageSize: 100}
	preview := func() *StockSettingsBatchPreviewResult {
		out, err := svc.PreviewStockSettingsBatch(ctx, 7, filter)
		require.NoError(t, err)
		require.EqualValues(t, 101, out.MatchedCount)
		require.Len(t, out.SampleSKUs, 100)
		require.Len(t, out.ScopeDigest, 64)
		return out
	}
	first := preview()
	require.Equal(t, 101, first.BatchMaxSize)
	fixed := filter
	fixed.ProductSKUIDs = []string{skus[1].ID.String(), skus[0].ID.String()}
	left, err := svc.PreviewStockSettingsBatch(ctx, 7, fixed)
	require.NoError(t, err)
	fixed.ProductSKUIDs = []string{skus[0].ID.String(), skus[1].ID.String(), skus[0].ID.String()}
	right, err := svc.PreviewStockSettingsBatch(ctx, 7, fixed)
	require.NoError(t, err)
	require.Equal(t, left.ScopeDigest, right.ScopeDigest)
	update := StockSettingsBatchUpdateBody{StockSettingsBatchPreviewBody: filter, ScopeDigest: first.ScopeDigest, WarningStock: 16, SafetyStock: 2, Confirm: true, ConfirmAll: true}
	other := uuid.New()
	_, err = svc.BatchUpdateStockSettings(ctx, 7, update, &other)
	require.ErrorIs(t, err, errStockScopeChanged)
	require.NoError(t, db.Delete(&skus[100]).Error)
	replacement := product.ProductSKU{ProductID: item.ID, SKUCode: "replacement"}
	replacement.UpdatedAt = skus[100].UpdatedAt
	require.NoError(t, db.Create(&replacement).Error)
	next := preview()
	require.Equal(t, first.SampleSKUs, next.SampleSKUs)
	require.NotEqual(t, first.ScopeDigest, next.ScopeDigest)
	_, err = svc.BatchUpdateStockSettings(ctx, 7, update, &actor)
	require.ErrorIs(t, err, errStockScopeChanged)
	update.ScopeDigest = next.ScopeDigest
	require.NoError(t, db.Model(&limit).Update("item_value", "100").Error)
	update.ConfirmLarge = true
	_, err = svc.BatchUpdateStockSettings(ctx, 7, update, &actor)
	require.ErrorIs(t, err, errStockScopeChanged)
	current := preview()
	require.Equal(t, 100, current.BatchMaxSize)
	update.ScopeDigest = current.ScopeDigest
	update.ConfirmLarge = false
	_, err = svc.BatchUpdateStockSettings(ctx, 7, update, &actor)
	require.ErrorContains(t, err, "confirmLarge")
	update.ConfirmLarge = true
	result, err := svc.BatchUpdateStockSettings(ctx, 7, update, &actor)
	require.NoError(t, err)
	require.EqualValues(t, 101, result.UpdatedCount)
	update.WarningStock = 20
	_, err = svc.BatchUpdateStockSettings(ctx, 7, update, &actor)
	require.ErrorIs(t, err, errStockScopeChanged)
	var n int64
	require.NoError(t, db.Model(&product.ProductSKU{}).Where("warning_stock = 16").Count(&n).Error)
	require.EqualValues(t, 101, n)
}

func TestInventoryAttemptGuardsSiblingTaskAndReopenedBatch(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	ctx := t.Context()
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}))
	old := time.Now().UTC().Add(-time.Hour)
	b := InventorySyncBatch{TenantID: 7, BatchNo: "retry", Source: BatchSourceManual, Status: BatchStatusFailed, FailedCount: 2, TotalCount: 2, StartedAt: &old, FinishedAt: &old}
	require.NoError(t, db.Create(&b).Error)
	line := productpublish.ProductPublicationSKU{PublicationID: uuid.New()}
	require.NoError(t, db.Create(&line).Error)
	store := uuid.New()
	rows := []InventorySyncTask{
		{TenantID: 7, ShopID: store, ProductID: uuid.New(), PublicationSKUID: &line.ID, BatchID: &b.ID, Status: StatusPending, TargetStock: 3},
		{TenantID: 7, ShopID: store, ProductID: uuid.New(), PublicationSKUID: &line.ID, BatchID: &b.ID, Status: StatusPending, TargetStock: 9},
	}
	require.NoError(t, db.Create(&rows).Error)
	_, err := reconcileInventorySyncBatch(db, 7, b.ID, "", "")
	require.NoError(t, err)
	var reopened InventorySyncBatch
	require.NoError(t, db.First(&reopened, "id=?", b.ID).Error)
	require.Nil(t, reopened.StartedAt)
	require.Nil(t, reopened.FinishedAt)
	svc := Service{DB: db}
	task, claim, ok, err := svc.tryClaimInventorySyncTask(ctx, rows[1].ID, "first", time.Minute, nil)
	require.NoError(t, err)
	require.True(t, ok)
	require.ErrorIs(t, svc.ProcessQueuedTask(ctx, rows[0].ID, "second"), errListingBusy)
	require.ErrorContains(t, svc.finishUnknown(ctx, task, "first", claim, "mock transport"), UnknownInventoryResult)
	blocked := InventorySyncTask{TenantID: 7, ShopID: store, ProductID: rows[1].ProductID, PublicationSKUID: &line.ID, Status: StatusPending}
	require.NoError(t, db.Create(&blocked).Error)
	err = svc.enqueueOrRunInventoryTask(ctx, blocked)
	require.ErrorIs(t, err, errListingUncertain)
	require.Contains(t, SyncDispatchMessage(err), blocked.ID.String())
	require.False(t, SyncResultUnknown(SyncDispatchMessage(err)))
	require.Equal(t, blockedByUnknown, SyncDispatchMessage(errListingUncertain))
	require.NoError(t, db.First(&blocked, "id=?", blocked.ID).Error)
	require.Equal(t, StatusFailed, blocked.Status)
	require.Nil(t, blocked.ExecutionID)
	require.Nil(t, blocked.StartedAt)
	require.False(t, SyncResultUnknown(blocked.ErrorMessage))
	require.True(t, SyncNeedsReview(blocked.ErrorMessage))
	require.ErrorContains(t, claimSyncRetry(db, blocked, nil), UnknownInventoryResult)
	next := InventorySyncBatch{TenantID: 7, BatchNo: "review", Source: BatchSourceManual, Status: BatchStatusRunning, TotalCount: 1, PendingCount: 1}
	require.NoError(t, db.Create(&next).Error)
	sibling := InventorySyncTask{TenantID: 7, ShopID: store, BatchID: &next.ID, ProductID: rows[1].ProductID, PublicationSKUID: &line.ID, Status: StatusPending}
	require.NoError(t, db.Create(&sibling).Error)
	err = svc.dispatchInventoryBatch(ctx, next, []InventorySyncTask{sibling}, nil, false)
	require.ErrorIs(t, err, errListingUncertain)
	require.Contains(t, SyncDispatchMessage(err), blockedByUnknown+": inventory batch "+next.ID.String()+" committed, dispatched 0/1")
	var final InventorySyncBatch
	require.NoError(t, db.First(&final, "id=?", b.ID).Error)
	require.Equal(t, 2, final.TotalCount)
	require.Equal(t, 2, final.FailedCount)
	require.Zero(t, final.PendingCount+final.RunningCount+final.SkippedCount+final.SuccessCount)
	require.NotNil(t, final.StartedAt)
	require.NotNil(t, final.FinishedAt)
}

func TestInventoryTaskDetailsMaskNestedCredentialsAndPreserveBusinessFields(t *testing.T) {
	task := InventorySyncTask{Input: []byte(`{"options":[{"token":"private","shopId":"store"}]}`),
		Output: []byte(`{"skuCode":"SKU-A","appliedStock":0,"providerSummary":{"accessToken":"private"}}`)}
	row := taskToDTO(&task, "", "", "")
	require.NotContains(t, fmt.Sprint(row.Input, row.Output), "private")
	require.Contains(t, fmt.Sprint(row.Input), "store")
	require.Contains(t, fmt.Sprint(row.Output), "SKU-A")
	require.Contains(t, string(task.Output), "private")
	for _, text := range []string{"?sign=private", "accessKey=private", "rediss://private", "authorization=private"} {
		require.NotContains(t, SyncDiagnostic(text), "private")
	}
	require.NotContains(t, fmt.Sprint(syncPayload([]byte(`{"items":[{"access-key":"private","signature":"private","dsn":"private"}]}`))), "private")
	require.Equal(t, blockedByUnknown, SyncDiagnostic(blockedByUnknown+": Bearer private"))
	require.Equal(t, UnknownInventoryResult, SyncDiagnostic(UnknownInventoryResult+": https://example.invalid/?access_token=private"))
}

func TestBatchTerminalRecountPreservesSkipsAndCancellation(t *testing.T) {
	db := newInventoryAlertsTestDB(t)
	require.NoError(t, db.AutoMigrate(&InventorySyncBatch{}))
	batch := InventorySyncBatch{TenantID: 7, BatchNo: "stale", Source: BatchSourceManual, Status: BatchStatusRunning, TotalCount: 3, RunningCount: 1, SuccessCount: 1, SkippedCount: 1}
	require.NoError(t, db.Create(&batch).Error)
	for _, status := range []string{StatusSuccess, StatusCancelled} {
		require.NoError(t, db.Create(&InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), BatchID: &batch.ID, Status: status}).Error)
	}
	final, err := reconcileInventorySyncBatch(db, 7, batch.ID, StatusRunning, StatusSuccess)
	require.NoError(t, err)
	require.NotNil(t, final)
	require.Equal(t, BatchStatusPartialSuccess, final.Status)
	require.Equal(t, 3, final.TotalCount)
	require.Equal(t, 1, final.SuccessCount)
	require.Equal(t, 1, final.FailedCount)
	require.Equal(t, 1, final.SkippedCount)
	require.Zero(t, final.PendingCount+final.RunningCount)
	require.NoError(t, db.Model(&batch).Updates(map[string]any{"status": BatchStatusRunning, "running_count": 1, "pending_count": 1, "success_count": 0, "failed_count": 0, "finished_at": nil}).Error)
	view, err := (&Service{DB: db}).GetInventorySyncBatch(t.Context(), 7, batch.ID, 0)
	require.NoError(t, err)
	require.Equal(t, BatchStatusPartialSuccess, view.Status)
	require.Equal(t, 1, view.SuccessCount)
	require.Equal(t, 1, view.FailedCount)
	require.Equal(t, 1, view.SkippedCount)
	var persisted InventorySyncBatch
	require.NoError(t, db.First(&persisted, "id=?", batch.ID).Error)
	require.Equal(t, BatchStatusRunning, persisted.Status)
	recounted, err := reconcileInventorySyncBatch(db, 7, batch.ID, StatusRunning, StatusSuccess)
	require.NoError(t, err)
	require.NotNil(t, recounted)
	require.Equal(t, BatchStatusPartialSuccess, recounted.Status)
	require.Zero(t, recounted.RunningCount+recounted.PendingCount)
	require.Equal(t, 1, recounted.FailedCount)
	require.NoError(t, db.Create(&InventorySyncTask{TenantID: 7, ShopID: uuid.New(), ProductID: uuid.New(), BatchID: &batch.ID, Status: StatusPending}).Error)
	view, err = (&Service{DB: db}).GetInventorySyncBatch(t.Context(), 7, batch.ID, 0)
	require.NoError(t, err)
	require.Equal(t, BatchStatusRunning, view.Status)
	require.Equal(t, 1, view.PendingCount)
	require.Nil(t, view.FinishedAt)
	require.NoError(t, db.First(&persisted, "id=?", batch.ID).Error)
	require.Equal(t, BatchStatusPartialSuccess, persisted.Status)
	require.NoError(t, db.Model(&batch).UpdateColumn("skipped_count", -1).Error)
	_, err = reconcileInventorySyncBatch(db, 7, batch.ID, "", "")
	require.ErrorContains(t, err, "invalid batch skip count")
}
