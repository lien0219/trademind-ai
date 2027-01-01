package operationdashboard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/aioperationbatch"
	"github.com/trademind-ai/trademind/backend/internal/modules/aitask"
	"github.com/trademind-ai/trademind/backend/internal/modules/customerchat"
	"github.com/trademind-ai/trademind/backend/internal/modules/imagetask"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestProductOperationDashboardScopesAITasksAndImageTasksToTenant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:operation_dashboard_tenant_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&product.Product{},
		&product.ProductSKU{}, &product.ProductImage{},
		&aitask.AITask{},
		&imagetask.ImageTask{},
		&aioperationbatch.AIOperationBatch{},
	))

	now := time.Now().UTC().Truncate(time.Microsecond)
	productA := product.Product{
		Base:     model.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TenantID: 41,
		Source:   "manual",
		Title:    "tenant-a",
		Status:   product.StatusDraft,
	}
	productB := product.Product{
		Base:     model.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TenantID: 42,
		Source:   "manual",
		Title:    "tenant-b",
		Status:   product.StatusDraft,
	}
	require.NoError(t, db.Create(&productA).Error)
	require.NoError(t, db.Create(&productB).Error)

	require.NoError(t, db.Create(&aitask.AITask{
		HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TaskType:       "title_optimize",
		Status:         aitask.StatusFailed,
		ProductID:      &productA.ID,
	}).Error)
	require.NoError(t, db.Create(&aitask.AITask{
		HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TaskType:       "title_optimize",
		Status:         aitask.StatusFailed,
		ProductID:      &productB.ID,
	}).Error)
	require.NoError(t, db.Create(&imagetask.ImageTask{
		HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TenantID:       41,
		TaskType:       imagetask.TaskTypeGenerateScene,
		Provider:       "test",
		Status:         imagetask.StatusFailed,
	}).Error)
	require.NoError(t, db.Create(&imagetask.ImageTask{
		HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		TenantID:       42,
		TaskType:       imagetask.TaskTypeGenerateScene,
		Provider:       "test",
		Status:         imagetask.StatusFailed,
	}).Error)

	tenantID := int64(41)
	svc := &Service{DB: db}
	out, err := svc.GetProductOperationDashboard(context.Background(), Query{}, Scope{
		IsAdmin:  true,
		TenantID: &tenantID,
	})
	require.NoError(t, err)
	// Missing optional tables/services degrade only their metrics. The
	// migrated task tables must still report the authorized counts.
	require.Equal(t, unavailable, out.MetricIssues["publishFailedTasks"])
	require.Equal(t, unavailable, out.MetricIssues["orderExceptions"])
	require.Equal(t, unavailable, out.MetricIssues["failedTasks"])
	require.Equal(t, unavailable, out.MetricIssues["customerPendingConversations"])
	require.Equal(t, restricted, out.MetricIssues["customerSendFailedCount"])
	require.NotContains(t, out.MetricIssues, "aiTaskFailedCount")
	require.NotContains(t, out.MetricIssues, "imageTaskFailed")
	require.NotContains(t, out.MetricIssues, "imageTaskPending")
	require.Equal(t, int64(0), out.Summary.ImageTaskPending)
	require.Equal(t, int64(1), out.Summary.AiTaskFailedCount)
	require.Equal(t, int64(1), out.Summary.ImageTaskFailed)
	require.Len(t, out.Recent.AiTasks, 1)
	require.Len(t, out.Recent.ImageTasks, 1)
	sc := Scope{TenantID: &tenantID, IsAdmin: true}
	summary, err := svc.GetProductOperationDashboard(t.Context(), Query{summaryOnly: true}, sc)
	require.NoError(t, err)
	require.Equal(t, out.Summary, summary.Summary)
	require.Equal(t, out.MetricIssues, summary.MetricIssues)
	require.Empty(t, summary.Recent)
	require.Empty(t, summary.Exceptions)
	overview, err := svc.GetOverview(t.Context(), Query{}, sc)
	require.NoError(t, err)
	for _, card := range overview.Cards {
		if card.Key == "inventory_alerts" || card.Key == "order_exceptions" {
			require.Equal(t, unavailable, card.Status)
			require.Empty(t, card.EmptyHint)
		}
	}
	todos, err := svc.GetTodos(t.Context(), Query{}, sc)
	require.NoError(t, err)
	for _, item := range todos.Items {
		if item.Type == "low_stock" || item.Type == "failed_tasks" {
			require.Equal(t, unavailable, item.Issue)
		}
	}
	health, err := svc.GetHealth(t.Context(), Query{}, sc)
	require.NoError(t, err)
	for _, mod := range health.Modules {
		if mod.Key == "order" || mod.Key == "inventory" {
			require.Equal(t, unavailable, mod.Status)
		}
	}
}

func TestProductOperationDashboardScopesRecentAIDataToAllowedShops(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:operation_dashboard_shop_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&product.Product{},
		&product.ProductPlatformPublishConfig{},
		&productpublish.ProductPublication{},
		&aitask.AITask{},
		&imagetask.ImageTask{},
		&aioperationbatch.AIOperationBatch{},
	))

	shopA, shopB := uuid.New(), uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	productA := product.Product{Base: model.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TenantID: 41, Source: "manual", Title: "shop-a", Status: product.StatusDraft}
	productB := product.Product{Base: model.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TenantID: 41, Source: "manual", Title: "shop-b", Status: product.StatusDraft}
	require.NoError(t, db.Create(&productA).Error)
	require.NoError(t, db.Create(&productB).Error)
	require.NoError(t, db.Create(&product.ProductPlatformPublishConfig{HardDeleteBase: model.HardDeleteBase{ID: uuid.New()}, ProductID: productA.ID, Platform: "douyin_shop", ShopID: &shopA}).Error)
	require.NoError(t, db.Create(&product.ProductPlatformPublishConfig{HardDeleteBase: model.HardDeleteBase{ID: uuid.New()}, ProductID: productB.ID, Platform: "douyin_shop", ShopID: &shopB}).Error)
	require.NoError(t, db.Create(&aitask.AITask{HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TaskType: "title_optimize", Status: aitask.StatusFailed, ProductID: &productA.ID}).Error)
	require.NoError(t, db.Create(&aitask.AITask{HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TaskType: "title_optimize", Status: aitask.StatusFailed, ProductID: &productB.ID}).Error)
	require.NoError(t, db.Create(&imagetask.ImageTask{HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TenantID: 41, TaskType: imagetask.TaskTypeGenerateScene, Provider: "test", Status: imagetask.StatusFailed, ProductID: &productA.ID}).Error)
	require.NoError(t, db.Create(&imagetask.ImageTask{HardDeleteBase: model.HardDeleteBase{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TenantID: 41, TaskType: imagetask.TaskTypeGenerateScene, Provider: "test", Status: imagetask.StatusFailed, ProductID: &productB.ID}).Error)

	tenantID := int64(41)
	svc := &Service{DB: db}
	out := svc.buildRecent(context.Background(), Query{Scope: Scope{AllowedShopIDs: []uuid.UUID{shopA}, TenantID: &tenantID}}, nil)
	require.Len(t, out.AiTasks, 1)
	require.Len(t, out.ImageTasks, 1)
}

func TestDashboardDoesNotTreatUnavailableQualityAsZeroIssues(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&product.Product{}))
	tenantID := int64(41)
	out, err := (&Service{DB: db}).GetProductOperationDashboard(t.Context(), Query{}, Scope{IsAdmin: true, TenantID: &tenantID})
	require.ErrorIs(t, err, errDraftQualityUnavailable)
	require.Nil(t, out)
}

func TestInventoryTotalsDistinguishPartialUnavailableAndVerifiedZero(t *testing.T) {
	tenant := int64(41)
	first, second := uuid.New(), uuid.New()
	q := Query{Scope: Scope{TenantID: &tenant, AllowedShopIDs: []uuid.UUID{first, second}}}
	out := &ProductOperationsDTO{MetricIssues: MetricIssues{}}
	calls := 0
	inventoryTotals(t.Context(), q, nil, out, func(_ context.Context, query inventory.AlertsListQuery, kind string) (int64, error) {
		calls++
		require.Equal(t, tenant, query.TenantID)
		require.NotNil(t, query.ShopID)
		require.Contains(t, q.Scope.AllowedShopIDs, *query.ShopID)
		switch kind {
		case inventory.AlertTypeLowStock:
			if *query.ShopID == first {
				return 3, nil
			}
			return 0, errors.New("one store offline")
		case inventory.AlertTypeInventorySyncFailed:
			return 0, errors.New("sync unavailable")
		default:
			return 0, nil
		}
	})
	require.Equal(t, 8, calls)
	require.Equal(t, int64(3), out.Summary.LowStockSKUs)
	require.Equal(t, partial, out.MetricIssues["lowStockSkus"])
	require.Equal(t, partial, out.MetricIssues.item("inventory_alerts"))
	require.Equal(t, unavailable, out.MetricIssues.item("inventory"))
	require.NotContains(t, out.MetricIssues, "outOfStockSkus")
	require.Zero(t, out.Summary.OutOfStockSKUs)
}

func TestDashboardDoesNotWidenMissingStoreOrTenantScope(t *testing.T) {
	tenant := int64(41)
	sc := Scope{TenantID: &tenant, AllowedShopIDs: []uuid.UUID{}}
	out := &ProductOperationsDTO{MetricIssues: MetricIssues{}}
	inventoryTotals(t.Context(), Query{Scope: sc}, nil, out, func(context.Context, inventory.AlertsListQuery, string) (int64, error) {
		t.Fatal("must not send an unscoped inventory query")
		return 0, nil
	})
	require.Equal(t, restricted, out.MetricIssues.item("inventory"))
	svc := &Service{DB: &gorm.DB{}}
	_, err := svc.GetProductOperationDashboard(t.Context(), Query{ShopID: uuid.NewString()}, sc)
	require.ErrorIs(t, err, errDashboardScope)
	_, err = svc.GetProductOperationDashboard(t.Context(), Query{}, Scope{IsAdmin: true})
	require.ErrorIs(t, err, errDashboardScope)
	_, err = svc.GetHealth(t.Context(), Query{ShopID: uuid.Nil.String()}, Scope{TenantID: &tenant, IsAdmin: true})
	require.ErrorIs(t, err, errDashboardScope)
}

func TestCustomerSendFailureCountsScopedConversationsOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:operation_dashboard_chat_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&customerchat.CustomerConversation{}, &customerchat.CustomerFailureEvent{}))
	tenant := int64(41)
	allowed, other := uuid.New(), uuid.New()
	addConversation := func(id int64, shop uuid.UUID) uuid.UUID {
		row := customerchat.CustomerConversation{Base: model.Base{ID: uuid.New()}, TenantID: id, ShopID: &shop, Platform: "manual", CustomerName: "test", Status: customerchat.StatusOpen}
		require.NoError(t, db.Create(&row).Error)
		for _, category := range []string{customerchat.FailureCategoryReplySendFailed, customerchat.FailureCategoryReplyPermissionDenied} {
			e := customerchat.CustomerFailureEvent{HardDeleteBase: model.HardDeleteBase{ID: uuid.New()}, ConversationID: row.ID, Category: category, Status: customerchat.FailureEventStatusOpen}
			require.NoError(t, db.Create(&e).Error)
		}
		return row.ID
	}
	visible := addConversation(tenant, allowed)
	addConversation(tenant, other)
	addConversation(42, allowed)
	svc := &Service{DB: db}
	q := Query{Scope: Scope{TenantID: &tenant, AllowedShopIDs: []uuid.UUID{allowed}, CanViewCustomer: true}}
	count := func() int64 {
		var n int64
		require.NoError(t, customerchat.WithOpenSendFailure(svc.customerConvScope(t.Context(), q)).Count(&n).Error)
		return n
	}
	require.Equal(t, int64(1), count())
	require.NoError(t, db.Model(&customerchat.CustomerFailureEvent{}).Where("conversation_id = ?", visible).Update("status", customerchat.FailureEventStatusResolved).Error)
	require.Zero(t, count())
}
