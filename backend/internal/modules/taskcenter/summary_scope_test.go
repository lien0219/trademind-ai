package taskcenter

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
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
	p.AllowedShopIDs = nil
	_, err = svc.DashboardFailedCount(t.Context(), p)
	require.Error(t, err)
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
	require.Equal(t, map[uuid.UUID]string{stores[0]: "store"}, svc.batchShopNames(t.Context(), 11, stores))
	require.Equal(t, map[uuid.UUID]string{products[0]: "product"}, svc.batchProductTitles(t.Context(), 11, products))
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
