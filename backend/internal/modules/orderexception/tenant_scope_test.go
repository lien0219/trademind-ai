package orderexception

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/ordersync"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"gorm.io/gorm"
)

func TestExceptionSourcesAndMarksAreTenantScoped(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:order_exception_tenant_scope?mode=memory&cache=shared"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&order.Order{}, &order.OrderItem{}, &order.OrderItemSKUMatch{},
		&inventory.OrderInventoryEffect{}, &inventory.InventorySyncTask{},
		&ordersync.OrderSyncTask{}, &OrderExceptionMark{}, &shop.Shop{}, &product.Product{}, &product.ProductSKU{},
	); err != nil {
		t.Fatal(err)
	}

	orderRow := &order.Order{TenantID: 101, Platform: "douyin_shop", OrderNo: "TENANT-EXC-101", CustomerName: "A", Status: order.StatusPaid, PaymentStatus: order.PaymentPaid, FulfillmentStatus: order.FulfillmentUnfulfilled, Currency: "USD"}
	if err := db.Create(orderRow).Error; err != nil {
		t.Fatal(err)
	}
	item := &order.OrderItem{OrderID: orderRow.ID, ProductTitle: "Tenant scoped item", Quantity: 1}
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}

	svc := &Service{DB: db}
	foreignTenant := int64(202)
	if _, err := svc.ResolveOrderItemForBind(context.Background(), &foreignTenant, SourceOrderItem, item.ID.String()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign tenant must not resolve order item, got %v", err)
	}
	if _, err := svc.GetOrderExceptionDetail(context.Background(), &foreignTenant, SourceOrderItem, item.ID.String()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign tenant must not read exception detail, got %v", err)
	}
	if err := svc.UpsertMark(context.Background(), &foreignTenant, TypeSKUUnmatched, SourceOrderItem, item.ID.String(), MarkHandled, "foreign", nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign tenant must not mark exception, got %v", err)
	}

	ownerTenant := int64(101)
	check := func(tenant *int64, allowed []uuid.UUID, n int64) {
		req := ListOrderExceptionsRequest{TenantID: tenant, AllowedShopIDs: allowed, Platform: "douyin_shop", Status: "open"}
		counts, err := svc.OpenSummary(t.Context(), req, false)
		require.NoError(t, err)
		require.EqualValues(t, n, counts.Counts.SKUUnmatched)
		list, err := svc.ListOrderExceptions(t.Context(), req)
		require.NoError(t, err)
		require.Equal(t, list.Summary, counts.Counts)
		require.EqualValues(t, n, list.Total)
	}
	check(&ownerTenant, nil, 1)
	check(&ownerTenant, []uuid.UUID{uuid.New()}, 0)
	check(&foreignTenant, nil, 0)
	if err := svc.UpsertMark(context.Background(), &ownerTenant, TypeSKUUnmatched, SourceOrderItem, item.ID.String(), MarkHandled, "owner", nil); err != nil {
		t.Fatal(err)
	}
	check(&ownerTenant, nil, 0)
	yes := true
	handled, err := svc.ListOrderExceptions(t.Context(), ListOrderExceptionsRequest{TenantID: &ownerTenant, Handled: &yes})
	require.NoError(t, err)
	require.Len(t, handled.List, 1)
	require.Equal(t, StatusHandled, handled.List[0].Status)
	require.Equal(t, int64(0), handled.Summary.TotalOpen)
	var mark OrderExceptionMark
	if err := db.Where("source_id = ?", item.ID.String()).First(&mark).Error; err != nil {
		t.Fatal(err)
	}
	if mark.TenantID != ownerTenant {
		t.Fatalf("mark tenant mismatch: got %d", mark.TenantID)
	}
	if err := svc.DeleteMarks(context.Background(), &foreignTenant, SourceOrderItem, item.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&mark, "id = ?", mark.ID).Error; err != nil {
		t.Fatalf("foreign delete must preserve mark: %v", err)
	}
	if err := svc.DeleteMarks(context.Background(), &ownerTenant, SourceOrderItem, item.ID.String()); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(db.First(&mark, "id = ?", mark.ID).Error, gorm.ErrRecordNotFound) {
		t.Fatal("owner tenant should delete its own mark")
	}

	require.ErrorIs(t, svc.UpsertMark(t.Context(), &ownerTenant, TypeSKUAmbiguous, SourceOrderItem, item.ID.String(), MarkIgnored, "", nil), gorm.ErrRecordNotFound)
	syncs := make([]ordersync.OrderSyncTask, 133)
	sid := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	for i := range syncs {
		syncs[i] = ordersync.OrderSyncTask{TenantID: ownerTenant, ShopID: sid, Platform: "mock", Status: ordersync.StatusPartialSuccess, ErrorMessage: "test partial"}
		syncs[i].UpdatedAt = now
	}
	require.NoError(t, db.CreateInBatches(&syncs, 20).Error)
	req := ListOrderExceptionsRequest{TenantID: &ownerTenant, AllowedShopIDs: []uuid.UUID{sid}, ExceptionType: TypeOrderSyncPartialFailed, Page: 7, PageSize: 20}
	page, err := svc.ListOrderExceptions(t.Context(), req)
	require.NoError(t, err)
	require.EqualValues(t, 133, page.Total)
	require.Equal(t, page.Total, page.Summary.OrderSyncPartial)
	require.Len(t, page.List, 13)
	detail, err := svc.GetOrderExceptionDetail(t.Context(), &ownerTenant, SourceOrderSyncTask, page.List[0].ID)
	require.NoError(t, err)
	require.Equal(t, page.List[0], *detail)
	req.Keyword = "partial"
	filtered, err := svc.ListOrderExceptions(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, page, filtered)
	req.AllowedShopIDs = []uuid.UUID{}
	empty, err := svc.ListOrderExceptions(t.Context(), req)
	require.NoError(t, err)
	require.Zero(t, empty.Total)
}
