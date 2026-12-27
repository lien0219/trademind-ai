package procurement

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
)

func TestPayableRegisterScopePaymentsAndReversals(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 4)
	ctx, actor := t.Context(), uuid.New()
	q := PayableRegisterQuery{SupplierNames: true, WarehouseNames: true, Products: true}
	read := func(query PayableRegisterQuery) *PayableRegister {
		data, err := fx.Service.PayableRegister(ctx, 1, query)
		require.NoError(t, err)
		return data
	}
	other, err := fx.Service.PayableRegister(ctx, 2, q)
	require.NoError(t, err)
	require.Zero(t, other.Total)
	require.Empty(t, read(PayableRegisterQuery{SupplierID: uuid.New()}).Orders)
	require.Empty(t, read(PayableRegisterQuery{WarehouseID: uuid.New()}).Orders)
	require.Equal(t, 1, read(q).Counts.Unconfirmed)
	record := func(kind, amount, key string) *PayableEntry {
		account, err := fx.Service.Payable(ctx, 1, fx.Order.ID)
		require.NoError(t, err)
		cmd := PayableCommand{Kind: kind, AmountMinor: amount, Reference: key, IdempotencyKey: key, Currency: "CNY", ExpectedVersion: account.Version}
		if kind == "confirm" {
			cmd.DueDate = time.Now().UTC().AddDate(0, 0, 4).Format(time.DateOnly)
		}
		if kind == "reverse" {
			cmd.Reverses = account.ReversibleID
		}
		entry, err := fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, func(*gorm.DB, *PayableEntry) error { return nil })
		require.NoError(t, err)
		return entry
	}
	record("confirm", "1000", "opening-01")
	require.Empty(t, read(q).Orders[0].Payments)
	first := record("payment", "2250", "payment-01")
	record("payment", "200", "payment-02")
	record("reverse", "200", "reversal-02")
	data := read(q)
	require.Len(t, data.Orders, 1)
	row := data.Orders[0]
	require.Equal(t, 1, data.Counts.NextSeven)
	require.Equal(t, int64(6750), *row.Outstanding)
	require.Equal(t, int64(1000), *row.OpeningMinor)
	require.Equal(t, map[string]string{first.CreatedAt.UTC().Format("2006-01"): "2250"}, row.Payments)
	require.Equal(t, fx.Supplier.Name, row.SupplierName)
	require.Equal(t, fx.Warehouse.Name, row.WarehouseName)
	require.NotNil(t, row.ProductID)
	require.Equal(t, fx.ProductSKU.ProductID, *row.ProductID)
	require.Equal(t, "Test product", row.ProductTitle)
	require.Empty(t, row.Entries)
	require.Empty(t, row.Receipts)
	require.Empty(t, row.Version)
	scoped := read(PayableRegisterQuery{Products: true, ProductStores: []uuid.UUID{}}).Orders[0]
	require.Nil(t, scoped.ProductID)
	require.Empty(t, scoped.SupplierName)
	require.Empty(t, scoped.WarehouseName)
	require.Equal(t, row.Payments, scoped.Payments)
	summary := read(PayableRegisterQuery{Summary: true})
	require.Equal(t, data.Counts, summary.Counts)
	require.Empty(t, summary.Orders)
	require.Nil(t, summary.Forecast)
	forecast := read(PayableRegisterQuery{Forecast: true})
	require.Empty(t, forecast.Orders)
	require.Equal(t, data.Counts, forecast.Counts)
	require.Equal(t, "6750", (*forecast.Forecast)["CNY"].NextSeven)
	_, err = fx.Service.PayableRegister(ctx, 1, PayableRegisterQuery{Forecast: true, SupplierID: fx.Supplier.ID})
	require.ErrorIs(t, err, ErrInvalidInput)
	require.NoError(t, fx.DB.Model(&PayableEntry{}).Where("id=?", first.ID).Update("amount_minor", 45).Error)
	broken := read(q)
	require.Equal(t, 1, broken.Counts.Blocked)
	require.Nil(t, broken.Orders[0].Outstanding)
	require.Empty(t, broken.Orders[0].Payments)
}

func TestPayableRegisterBucketBoundariesAndAttribution(t *testing.T) {
	data := PayableRegister{AsOf: time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)}
	for _, row := range []Payable{{Status: "overdue"}, {Status: "credit"}, {Status: "due_today"}, {Status: "open", DueDate: "2027-01-02"}, {Status: "open", DueDate: "2027-01-03"}} {
		data.count(row)
	}
	require.Equal(t, PayableCounts{Overdue: 1, Credit: 1, DueToday: 1, NextSeven: 1}, data.Counts)
	a, b, product := uuid.New(), uuid.New(), uuid.New()
	po := PurchaseOrder{Items: []PurchaseOrderItem{{ProductSKUID: a, ReceivedQuantity: 1}, {ProductSKUID: b, ReceivedQuantity: 2}}}
	names := map[uuid.UUID]registerProduct{a: {ProductID: product}}
	require.Nil(t, singleReceivedProduct(po, names))
	names[b] = registerProduct{ProductID: uuid.New()}
	require.Nil(t, singleReceivedProduct(po, names))
	names[b] = registerProduct{ProductID: product}
	require.Equal(t, product, singleReceivedProduct(po, names).ProductID)
}

func TestPayableRegisterRefusesPartialScope(t *testing.T) {
	fx := newProcurementFixture(t)
	orders := make([]PurchaseOrder, registerLimit+1)
	for i := range orders {
		key := uuid.NewString()
		orders[i] = PurchaseOrder{TenantID: 1, PurchaseOrderNo: key, IdempotencyKey: key, SupplierID: fx.Supplier.ID, WarehouseID: fx.Warehouse.ID, Status: StatusClosed, Currency: "CNY"}
	}
	require.NoError(t, fx.DB.CreateInBatches(orders, 100).Error)
	for _, summary := range []bool{false, true} {
		result, err := fx.Service.PayableRegister(t.Context(), 1, PayableRegisterQuery{Summary: summary})
		require.ErrorIs(t, err, errRegisterLimit)
		require.Nil(t, result)
	}
	other, err := fx.Service.PayableRegister(t.Context(), 1, PayableRegisterQuery{WarehouseID: uuid.New()})
	require.NoError(t, err)
	require.Zero(t, other.Total)
}

func TestPayableRegisterHTTP(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 2)
	path := "/api/v1/procurement/payables"
	viewer := purchaseReturnHTTPRouter(t, fx.procurementFixture, 1, adminperm.RoleOperator, uuid.New())
	rec, _ := performPurchaseReturnRequest(t, viewer, http.MethodGet, path+"?mode=summary", "")
	require.Equal(t, 403, rec.Code)
	admin := purchaseReturnHTTPRouter(t, fx.procurementFixture, 1, adminperm.RoleAdmin, uuid.New())
	for _, q := range []string{"?warehouseId=bad", "?supplierId=", "?mode=summary&mode=all", "?mode=forecast&warehouseId=" + uuid.NewString(), "?format=csv"} {
		rec, _ = performPurchaseReturnRequest(t, admin, http.MethodGet, path+q, "")
		require.Equal(t, 400, rec.Code)
	}
	rec, env := performPurchaseReturnRequest(t, admin, http.MethodGet, path+"?mode=summary", "")
	require.Equal(t, 200, rec.Code)
	var out PayableRegister
	require.NoError(t, json.Unmarshal(env.Data, &out))
	require.Equal(t, 1, out.Counts.Unconfirmed)
	require.Empty(t, out.Orders)
	rec, env = performPurchaseReturnRequest(t, admin, http.MethodGet, path+"?supplierId="+fx.Supplier.ID.String(), "")
	require.Equal(t, 200, rec.Code)
	require.Contains(t, string(env.Data), `"openingMinor":null`)
	require.NotContains(t, string(env.Data), "actorId")
}
