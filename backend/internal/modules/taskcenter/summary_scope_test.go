package taskcenter

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"gorm.io/gorm"
)

func TestSummaryCountsMarksOnlyForAuthorizedShops(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:taskcenter_summary_scope_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&ordersync.OrderSyncTask{}, &TaskFailureMark{}, &shop.Shop{}, &TaskAlert{}))

	const tenantID int64 = 27
	allowedShopID := uuid.New()
	deniedShopID := uuid.New()
	for _, id := range []uuid.UUID{allowedShopID, deniedShopID} {
		require.NoError(t, db.Create(&shop.Shop{Base: model.Base{ID: id}, TenantID: tenantID, Platform: "test", ShopName: "test"}).Error)
	}
	allowedTaskID := uuid.New()
	deniedTaskID := uuid.New()
	now := time.Now().UTC()
	for _, task := range []ordersync.OrderSyncTask{
		{HardDeleteBase: model.HardDeleteBase{ID: allowedTaskID, CreatedAt: now, UpdatedAt: now}, TenantID: tenantID, ShopID: allowedShopID, Platform: "test", TaskType: "orders", Status: "failed", Mode: "manual"},
		{HardDeleteBase: model.HardDeleteBase{ID: deniedTaskID, CreatedAt: now, UpdatedAt: now}, TenantID: tenantID, ShopID: deniedShopID, Platform: "test", TaskType: "orders", Status: "failed", Mode: "manual"},
	} {
		require.NoError(t, db.Create(&task).Error)
	}
	for _, mark := range []TaskFailureMark{
		{TenantID: tenantID, TaskType: TaskTypeOrderSync, SourceID: allowedTaskID.String(), SourceTable: SourceTableOrderSyncTasks, MarkType: MarkIgnored},
		{TenantID: tenantID, TaskType: TaskTypeOrderSync, SourceID: deniedTaskID.String(), SourceTable: SourceTableOrderSyncTasks, MarkType: MarkIgnored},
	} {
		require.NoError(t, db.Create(&mark).Error)
	}

	summary, err := (&Service{DB: db}).Summary(context.Background(), ListFailureParams{
		TenantID: tenantID, TenantScopeSet: true, TaskType: TaskTypeOrderSync, IncludeMarked: true,
		RestrictShopScope: true, AllowedShopIDs: []uuid.UUID{allowedShopID},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, summary.IgnoredCount)
	require.EqualValues(t, 0, summary.HandledCount)
	svc := &Service{DB: db}
	_, err = svc.Summary(t.Context(), ListFailureParams{TaskType: TaskTypeOrderSync})
	require.ErrorIs(t, err, errTaskTenantMissing)
	_, err = svc.ListFailures(t.Context(), ListFailureParams{TaskType: TaskTypeOrderSync})
	require.ErrorIs(t, err, errTaskTenantMissing)
	p := ListFailureParams{TenantID: tenantID, TenantScopeSet: true, TaskType: TaskTypeOrderSync, RestrictShopScope: true, AllowedShopIDs: []uuid.UUID{allowedShopID}}
	count, err := svc.DashboardFailedCount(t.Context(), p)
	require.NoError(t, err)
	require.Zero(t, count)
	tasks := make([]ordersync.OrderSyncTask, 505)
	for i := range tasks {
		tasks[i] = ordersync.OrderSyncTask{TenantID: tenantID, ShopID: allowedShopID, Platform: "test", TaskType: "orders", Status: "failed", Mode: "manual"}
	}
	tasks[0].TenantID++
	tasks[1].ShopID = deniedShopID
	tasks[2].Status = "partial_success"
	tasks[3].Status = "retrying"
	require.NoError(t, db.CreateInBatches(tasks, 20).Error)
	count, err = svc.DashboardFailedCount(t.Context(), p)
	require.NoError(t, err)
	require.EqualValues(t, 501, count)
	p.NormalizedStatus = NormFailed
	p.Page, p.PageSize = 26, 20
	list, err := svc.ListFailures(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, count, list.Total)
	require.Equal(t, count, list.Summary.TotalFailed)
	require.Equal(t, count, list.Summary.ByType[TaskTypeOrderSync])
	require.Len(t, list.List, 1)
	require.Equal(t, allowedShopID.String(), list.List[0].ShopID)
	require.False(t, list.HasMore)
	p.NormalizedStatus = ""
	p.Keyword = "test"
	windows, shopReads := 0, 0
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:count_order_windows", func(tx *gorm.DB) {
		if tx.Statement.Table == "order_sync_tasks" {
			windows++
		}
		if tx.Statement.Table == "shops" {
			shopReads++
		}
	}))
	page, err := svc.ListFailures(t.Context(), p)
	require.NoError(t, db.Callback().Query().Remove("test:count_order_windows"))
	require.Equal(t, 4, windows, "classification and page must share the same 128-row windows")
	require.Equal(t, 1, shopReads, "reuse the authorized store label only inside this snapshot")
	require.NoError(t, err)
	require.EqualValues(t, 503, page.Total)
	require.Len(t, page.List, 3)
	require.EqualValues(t, 501, page.Summary.TotalFailed)
	require.EqualValues(t, 502, page.Summary.RetryableCount)
	require.EqualValues(t, 1, page.Summary.RetryingTotal)
	require.EqualValues(t, 503, page.Summary.ByPlatform["test"])
	require.EqualValues(t, 1, page.Summary.IgnoredCount)
	again, err := svc.Summary(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, page.Summary, again)
	cursor := p
	cursor.UseCursor, cursor.Limit = true, 100
	seen := map[string]bool{}
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:cursor_windows", func(tx *gorm.DB) {
		if tx.Statement.Table == "order_sync_tasks" {
			windows++
			require.NotContains(t, tx.Statement.SQL.String(), "input")
			require.NotContains(t, tx.Statement.SQL.String(), "cursor")
			require.NotContains(t, tx.Statement.SQL.String(), "success_count")
			require.Contains(t, tx.Statement.SQL.String(), "execution_id")
			require.NotContains(t, tx.Statement.SQL.String(), "SELECT *")
		}
	}))
	for i := 0; i < 6; i++ {
		windows = 0
		part, err := svc.ListFailures(t.Context(), cursor)
		require.NoError(t, err)
		require.Equal(t, 4, windows, "a cursor page must not rescan classified rows")
		require.Equal(t, page.Summary, part.Summary)
		require.Equal(t, page.Total, part.Total)
		require.Equal(t, i < 5, part.HasMore)
		require.Equal(t, part.HasMore, part.NextCursor != "")
		for _, task := range part.List {
			require.False(t, seen[task.ID])
			seen[task.ID] = true
		}
		cursor.Cursor = part.NextCursor
	}
	require.Len(t, seen, 503)
	require.NoError(t, db.Callback().Query().Remove("test:cursor_windows"))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = svc.ListFailures(cancelled, p)
	require.ErrorIs(t, err, context.Canceled)
	pool, err := db.DB()
	require.NoError(t, err)
	require.Zero(t, pool.Stats().InUse)
	p.Keyword = tasks[4].ID.String()
	p.Status = NormFailed
	p.Page = 1
	p.UseCursor = true
	p.Limit = 2
	one, err := svc.ListFailures(t.Context(), p)
	require.NoError(t, err)
	require.EqualValues(t, 1, one.Total)
	require.Len(t, one.List, 1)
	require.Equal(t, tasks[4].ID.String(), one.List[0].ID)
	p.AllowedShopIDs = nil
	_, err = svc.DashboardFailedCount(t.Context(), p)
	require.Error(t, err)
}

func TestLabelWindowDistinguishesEmptyLabelsFromMissingIDs(t *testing.T) {
	known, missing := uuid.New(), uuid.New()
	cache := map[uuid.UUID]string{known: ""}
	labels, pending := labelWindow(cache, []uuid.UUID{known, missing, known, missing})
	require.Equal(t, map[uuid.UUID]string{known: ""}, labels)
	require.Equal(t, []uuid.UUID{missing}, pending)
	rememberLabels(cache, labels)
	require.NotContains(t, cache, missing)
}

func TestDashboardFailureLabelsAndCustomerEventsStayInScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:task_scope_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&shop.Shop{}, &product.Product{}, &customerchat.CustomerConversation{}, &customerchat.CustomerFailureEvent{}, &TaskFailureMark{}, &TaskAlert{}))
	svc := &Service{DB: db}
	stores := []uuid.UUID{}
	products := []uuid.UUID{}
	for _, tenant := range []int64{11, 22} {
		store := shop.Shop{TenantID: tenant, ShopName: "store", Platform: "demo"}
		item := product.Product{TenantID: tenant, Title: "product", Source: "manual"}
		require.NoError(t, db.Create(&store).Error)
		require.NoError(t, db.Create(&item).Error)
		stores = append(stores, store.ID)
		products = append(products, item.ID)
	}
	storesFound, err := svc.batchShopNames(t.Context(), 11, stores)
	require.NoError(t, err)
	require.Equal(t, map[uuid.UUID]string{stores[0]: "store"}, storesFound)
	productsFound, err := svc.batchProductTitles(t.Context(), 11, products)
	require.NoError(t, err)
	require.Equal(t, map[uuid.UUID]string{products[0]: "product"}, productsFound)
	for _, source := range []struct {
		tenant int64
		shop   uuid.UUID
	}{{11, stores[0]}, {11, uuid.New()}, {22, stores[0]}} {
		conv := customerchat.CustomerConversation{TenantID: source.tenant, ShopID: &source.shop, Platform: "demo", CustomerName: "test", Status: customerchat.StatusOpen}
		require.NoError(t, db.Create(&conv).Error)
		for _, sid := range []*uuid.UUID{&stores[0], nil} {
			ev := customerchat.CustomerFailureEvent{ConversationID: conv.ID, ShopID: sid, Category: customerchat.FailureCategoryReplySendFailed, Status: customerchat.FailureEventStatusOpen}
			require.NoError(t, db.Create(&ev).Error)
		}
	}
	p := ListFailureParams{TenantID: 11, TenantScopeSet: true, TaskType: TaskTypeCustomerFailure, NormalizedStatus: NormFailed, RestrictShopScope: true, AllowedShopIDs: stores[:1]}
	count, err := svc.DashboardFailedCount(t.Context(), p)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	page, err := svc.ListFailures(t.Context(), p)
	require.NoError(t, err)
	require.Equal(t, count, page.Total)
	require.Len(t, page.List, 1)
	require.Equal(t, p.TenantID, page.List[0].TenantID)
	require.Equal(t, stores[0].String(), page.List[0].ShopID)
}

func TestRecoveryDetailsKeepScalarMetadataWithoutCredentials(t *testing.T) {
	extra := map[string]any{}
	raw := []byte(`{"userMessage":"access_token=private","technicalCode":{"payload":"private"},"lastErrorCode":"REJECTED","retryAttempts":0,"recoveryStatus":"stale"}`)
	mergeRecoveryExtra(extra, raw)
	require.Equal(t, "stale", extra["recoveryStatus"])
	require.Equal(t, "REJECTED", extra["lastErrorCode"])
	require.Equal(t, float64(0), extra["retryAttempts"])
	require.NotContains(t, extra, "technicalCode")
	require.NotContains(t, extra["userMessage"], "private")
	require.NotContains(t, parseRecoveryStatusFromOutput([]byte(`{"recoveryStatus":"Bearer private"}`)), "private")
}

func TestUnknownInventoryFailureNeedsReview(t *testing.T) {
	row := inventory.InventorySyncTask{TenantID: 9, Status: inventory.StatusFailed, ErrorMessage: inventory.UnknownInventoryResult + ": interrupted"}
	dto := mapInventorySyncTask(&row, nil, nil, markSet{}, time.Now())
	applyClassification(&dto)
	require.True(t, dto.UnknownResult)
	require.True(t, dto.ManualReviewRequired)
	require.False(t, dto.Retryable)
	require.False(t, dto.SafeRetry)
	row.ErrorMessage += " access_token=private"
	dto = mapInventorySyncTask(&row, nil, nil, markSet{}, time.Now())
	applyClassification(&dto)
	require.NotContains(t, dto.ErrorMessage, "private")
	require.True(t, dto.UnknownResult)
	require.False(t, dto.SafeRetry)
	row.ErrorMessage = inventory.UnknownInventoryResult + ": not sent, previous result unresolved"
	dto = mapInventorySyncTask(&row, nil, nil, markSet{}, time.Now())
	applyClassification(&dto)
	require.False(t, dto.UnknownResult)
	require.True(t, dto.ManualReviewRequired)
	require.False(t, dto.Retryable)
	require.False(t, dto.SafeRetry)
}
