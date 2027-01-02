package procurement

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
)

func TestPayableEntryGroupsDoNotShareAppendCapacity(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	entries := []PayableEntry{{PurchaseOrderID: a, Sequence: 1}, {PurchaseOrderID: a, Sequence: 2}, {PurchaseOrderID: b, Sequence: 1}}
	grouped := groupPayableEntryRows(entries)
	require.Len(t, grouped[a], 2)
	require.Same(t, &entries[1], &grouped[a][1])
	grouped[a] = append(grouped[a], PayableEntry{PurchaseOrderID: a, Sequence: 3})
	require.Equal(t, b, grouped[b][0].PurchaseOrderID)
	require.Empty(t, groupPayableEntryRows(nil))
}

func TestPayableReconciliationAndReversal(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 5)
	ctx, orderID, actor := t.Context(), fx.Order.ID, uuid.New()
	calls := 0
	audit := func(*gorm.DB, *PayableEntry) error { calls++; return nil }
	read := func() *Payable { row, err := fx.Service.Payable(ctx, 1, orderID); require.NoError(t, err); return row }
	before := read()
	require.Equal(t, "unconfirmed", before.Status)
	require.Nil(t, before.Outstanding)
	require.Nil(t, before.Paid)
	require.Equal(t, int64(12500), *before.Received)
	statement, err := fx.Service.SupplierStatement(ctx, 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.Equal(t, 1, statement.Unconfirmed)
	require.Empty(t, statement.Currencies)
	_, err = fx.Service.Payable(ctx, 2, orderID)
	require.ErrorIs(t, err, ErrPurchaseOrderAbsent)
	open := PayableCommand{Kind: "confirm", Currency: "CNY", AmountMinor: "500", Reference: "Opening-01", DueDate: time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly), ExpectedVersion: before.Version, IdempotencyKey: "confirm-01"}
	failure := errors.New("audit unavailable")
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, open, func(*gorm.DB, *PayableEntry) error { return failure })
	require.ErrorIs(t, err, failure)
	require.Equal(t, before.Version, read().Version)
	first, err := fx.Service.RecordPayable(ctx, 1, orderID, actor, open, audit)
	require.NoError(t, err)
	again, err := fx.Service.RecordPayable(ctx, 1, orderID, actor, open, audit)
	require.NoError(t, err)
	require.Equal(t, first.ID, again.ID)
	require.Equal(t, 1, calls)
	open.AmountMinor = "501"
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, open, audit)
	require.ErrorIs(t, err, ErrIdempotencyConflict)
	current := read()
	require.Equal(t, "overdue", current.Status)
	require.Equal(t, 3, current.OverdueDays)
	require.Equal(t, int64(12000), *current.Outstanding)
	pay := PayableCommand{Kind: "payment", Currency: "CNY", AmountMinor: "8500", Reference: "Partial-01", ExpectedVersion: before.Version, IdempotencyKey: "payment-01"}
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	pay.ExpectedVersion = current.Version
	for _, amount := range []string{"0", "01", "-1", "0.01", "9223372036854775808"} {
		pay.AmountMinor = amount
		_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
		require.ErrorIs(t, err, ErrInvalidInput)
	}
	pay.AmountMinor = "12001"
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	pay.AmountMinor = "8500"
	pay.OccurredOn = time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrInvalidInput)
	pay.OccurredOn = time.Now().UTC().Format(time.DateOnly)
	originalPayment := pay
	entry, err := fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.NoError(t, err)
	current = read()
	require.Equal(t, int64(3500), *current.Outstanding)
	require.Equal(t, pay.OccurredOn, current.Entries[1].OccurredOn)
	retry, err := fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.NoError(t, err)
	require.Equal(t, entry.ID, retry.ID)
	pay.OccurredOn = ""
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrIdempotencyConflict)
	pay.ExpectedVersion = current.Version
	pay.IdempotencyKey = "payment-02"
	pay.AmountMinor = "500"
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	creator, approver := uuid.New(), uuid.New()
	ret, err := fx.Service.CreatePurchaseReturn(ctx, 1, &creator, CreatePurchaseReturnInput{PurchaseOrderID: orderID, IdempotencyKey: "return-ap-001", Reason: "damaged", Items: []CreatePurchaseReturnItemInput{{GoodsReceiptItemID: fx.ReceiptItem.ID, Quantity: 2}}})
	require.NoError(t, err)
	require.Equal(t, current.Version, read().Version)
	_, err = fx.Service.SubmitPurchaseReturn(ctx, 1, ret.ID, &creator, PurchaseReturnActionInput{ExpectedRevision: 1, IdempotencyKey: "return-ap-002"})
	require.NoError(t, err)
	_, err = fx.Service.ApprovePurchaseReturn(ctx, 1, ret.ID, &approver, PurchaseReturnActionInput{ExpectedRevision: 2, IdempotencyKey: "return-ap-003"})
	require.NoError(t, err)
	_, err = fx.Service.CompletePurchaseReturn(ctx, 1, ret.ID, &actor, PurchaseReturnActionInput{ExpectedRevision: 3, IdempotencyKey: "return-ap-004"})
	require.NoError(t, err)
	pay.Reference = "Partial-02"
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, pay, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	current = read()
	require.Equal(t, "credit", current.Status)
	require.Equal(t, int64(1500), *current.Credit)
	facts := paymentDocument(*current)
	require.Len(t, facts.Movements, 1)
	require.Equal(t, "out", facts.Direction)
	require.NotEmpty(t, facts.CreditSince)
	require.Equal(t, int64(8500), facts.Movements[0].Amount)
	statement, err = fx.Service.SupplierStatement(ctx, 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.Len(t, statement.Currencies, 1)
	require.Equal(t, "1500", statement.Currencies[0].Credit)
	require.Equal(t, "0", statement.Currencies[0].Outstanding)
	reverse := PayableCommand{Kind: "reverse", Currency: "CNY", AmountMinor: "8500", Reference: "correction", Reverses: &first.ID, ExpectedVersion: current.Version, IdempotencyKey: "reverse-01"}
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, reverse, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	reverse.Reverses = &entry.ID
	_, err = fx.Service.RecordPayable(ctx, 1, orderID, actor, reverse, audit)
	require.NoError(t, err)
	current = read()
	require.Equal(t, int64(7000), *current.Outstanding)
	require.Len(t, current.Entries, 3)
	replayedPayment, err := fx.Service.RecordPayable(ctx, 1, orderID, actor, originalPayment, func(*gorm.DB, *PayableEntry) error { t.Fatal("unexpected audit on replay"); return nil })
	require.NoError(t, err)
	require.Equal(t, entry.ID, replayedPayment.ID)
	require.Equal(t, current.Version, read().Version)
	require.NoError(t, fx.DB.Model(&GoodsReceiptItem{}).Where("id = ?", fx.ReceiptItem.ID).Update("quantity", 4).Error)
	damaged := read()
	require.Equal(t, "blocked", damaged.Status)
	require.Nil(t, damaged.Outstanding)
	require.Empty(t, damaged.Version)
}

func TestPayableHTTPAccessAndEvidence(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 2)
	path := "/api/v1/purchase-orders/" + fx.Order.ID.String() + "/payable"
	for _, role := range []string{adminperm.RoleOperator, adminperm.RoleReviewer, adminperm.RoleReadonly} {
		r := purchaseReturnHTTPRouter(t, fx.procurementFixture, 1, role, uuid.New())
		res, _ := performPurchaseReturnRequest(t, r, http.MethodGet, path, "")
		require.Equal(t, 403, res.Code)
		res, _ = performPurchaseReturnRequest(t, r, http.MethodPost, path+"-entries", "{}")
		require.Equal(t, 403, res.Code)
	}
	actor := uuid.New()
	r := purchaseReturnHTTPRouter(t, fx.procurementFixture, 1, adminperm.RoleAdmin, actor)
	res, env := performPurchaseReturnRequest(t, r, http.MethodGet, path, "")
	require.Equal(t, 200, res.Code)
	var row Payable
	require.NoError(t, json.Unmarshal(env.Data, &row))
	require.Equal(t, "unconfirmed", row.Status)
	require.Contains(t, string(env.Data), `"receivedMinor":"5000"`)
	require.Contains(t, string(env.Data), `"paidMinor":null`)
	data, err := json.Marshal(PayableCommand{Kind: "confirm", Currency: "CNY", AmountMinor: "0", Reference: "book-1", DueDate: "2030-01-01", ExpectedVersion: row.Version, IdempotencyKey: "book-ap-01"})
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		res, env = performPurchaseReturnRequest(t, r, http.MethodPost, path+"-entries", string(data))
		require.Equal(t, 200, res.Code)
		require.NotContains(t, string(env.Data), "idempotencyKey")
	}
	var count int64
	require.NoError(t, fx.DB.Model(&operationlog.OperationLog{}).Where("tenant_id = ? AND action = ?", 1, "procurement.payable.confirm").Count(&count).Error)
	require.Equal(t, int64(1), count)
	res, env = performPurchaseReturnRequest(t, r, http.MethodGet, "/api/v1/procurement/supplier-statement?supplierId="+fx.Supplier.ID.String(), "")
	require.Equal(t, 200, res.Code)
	require.Contains(t, string(env.Data), `"outstandingMinor":"5000"`)
}

func TestPayableClosedPartialAndMultiCurrency(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 2)
	ctx, actor := t.Context(), uuid.New()
	usd := makeFollowUpOrder(t, fx.procurementFixture, "ap-closed-partial", "USD", 123, time.Now().UTC().Add(-time.Hour))
	rec, err := fx.Service.Receive(ctx, 1, usd.ID, &actor, ReceivePurchaseOrderInput{ExpectedRevision: usd.Revision, IdempotencyKey: "ap-closed-receipt", Items: []ReceivePurchaseOrderItemInput{{PurchaseOrderItemID: usd.Items[0].ID, Quantity: 3}}})
	require.NoError(t, err)
	open, err := fx.Service.Payable(ctx, 1, usd.ID)
	require.NoError(t, err)
	require.Equal(t, "blocked", open.Status)
	_, err = fx.Service.Close(ctx, 1, usd.ID, rec.PurchaseOrder.Revision)
	require.NoError(t, err)
	audit := func(*gorm.DB, *PayableEntry) error { return nil }
	for _, po := range []*PurchaseOrder{usd, fx.Order} {
		row, err := fx.Service.Payable(ctx, 1, po.ID)
		require.NoError(t, err)
		require.Equal(t, "unconfirmed", row.Status)
		cmd := PayableCommand{Kind: "confirm", AmountMinor: "0", Currency: po.Currency, DueDate: time.Now().UTC().Format(time.DateOnly), Reference: "REF-" + po.Currency, ExpectedVersion: row.Version, IdempotencyKey: "confirm-" + po.Currency}
		_, err = fx.Service.RecordPayable(ctx, 1, po.ID, actor, cmd, audit)
		require.NoError(t, err)
	}
	statement, err := fx.Service.SupplierStatement(ctx, 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.Len(t, statement.Currencies, 2)
	require.Equal(t, "5000", statement.Currencies[0].Outstanding)
	require.Equal(t, "369", statement.Currencies[1].Outstanding)
	require.Equal(t, "due_today", statement.Orders[0].Status)
	row, err := fx.Service.Payable(ctx, 1, usd.ID)
	require.NoError(t, err)
	_, err = fx.Service.RecordPayable(ctx, 1, usd.ID, actor, PayableCommand{Kind: "reverse", Currency: "USD", AmountMinor: "0", Reference: "reverse-open", Reverses: row.ReversibleID, ExpectedVersion: row.Version, IdempotencyKey: "ap-undo-opening"}, audit)
	require.NoError(t, err)
	row, err = fx.Service.Payable(ctx, 1, usd.ID)
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", row.Status)
	require.Nil(t, row.Paid)
	require.Len(t, row.Entries, 2)
	require.NoError(t, fx.DB.Model(&PayableEntry{}).Where("purchase_order_id = ?", fx.Order.ID).Update("amount_minor", 1).Error)
	row, err = fx.Service.Payable(ctx, 1, fx.Order.ID)
	require.NoError(t, err)
	require.Equal(t, "blocked", row.Status)
}

func TestPayableInstallmentsCloseExactlyOnce(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 1)
	ctx, actor := t.Context(), uuid.New()
	audit := func(*gorm.DB, *PayableEntry) error { return nil }
	for i, value := range []string{"0", "1200", "1300"} {
		row, err := fx.Service.Payable(ctx, 1, fx.Order.ID)
		require.NoError(t, err)
		cmd := PayableCommand{Kind: "payment", Currency: "CNY", AmountMinor: value, Reference: "DOC-" + value, IdempotencyKey: "installment-" + value, ExpectedVersion: row.Version}
		if i == 0 {
			cmd.Kind = "confirm"
			cmd.DueDate = "2030-01-01"
		}
		if i == 1 {
			wrong := cmd
			wrong.Currency = "USD"
			_, err = fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, wrong, audit)
			require.ErrorIs(t, err, ErrPayableConflict)
		}
		entry, err := fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, audit)
		require.NoError(t, err)
		replay, err := fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, audit)
		require.NoError(t, err)
		require.Equal(t, entry.ID, replay.ID)
	}
	row, err := fx.Service.Payable(ctx, 1, fx.Order.ID)
	require.NoError(t, err)
	require.Len(t, row.Entries, 3)
	require.Equal(t, "settled", row.Status)
	require.Zero(t, *row.Outstanding)
	require.Zero(t, *row.Credit)
	require.Equal(t, int64(2500), *row.Paid)
	_, err = fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, PayableCommand{Kind: "payment", Currency: "CNY", AmountMinor: "1", Reference: "EXTRA", IdempotencyKey: "overpayment", ExpectedVersion: row.Version}, audit)
	require.ErrorIs(t, err, ErrPayableConflict)
	_, err = fx.Service.SupplierStatement(ctx, 2, fx.Supplier.ID)
	require.ErrorIs(t, err, errSupplierAbsent)
}

func TestPayableV1EncodingUnchanged(t *testing.T) {
	raw, err := json.Marshal(PayableCommand{Kind: "payment", AmountMinor: "1"})
	require.NoError(t, err)
	require.Equal(t, `{"kind":"payment","amountMinor":"1","currency":"","dueDate":"","reference":"","reverses":null,"expectedVersion":"","idempotencyKey":""}`, string(raw))
	old := PayableEntry{Kind: "payment"}
	raw, err = json.Marshal(old)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "occurredOn")
	changed := old
	changed.OccurredOn = "2026-01-01"
	require.NotEqual(t, payableHash("basis", nil, []PayableEntry{old}), payableHash("basis", nil, []PayableEntry{changed}))
}

func TestPayableReplayRejectsDamagedEvidenceOutsideRequestHash(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 5)
	ctx := t.Context()
	row, err := fx.Service.Payable(ctx, 1, fx.Order.ID)
	require.NoError(t, err)
	actor := uuid.New()
	cmd := PayableCommand{Kind: "confirm", Currency: "CNY", AmountMinor: "0", DueDate: "2030-01-01", Reference: "OPEN-01", ExpectedVersion: row.Version, IdempotencyKey: "payable-open-test"}
	audit := func(*gorm.DB, *PayableEntry) error { return nil }
	original, err := fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, audit)
	require.NoError(t, err)
	replayed, err := fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, audit)
	require.NoError(t, err)
	require.Equal(t, original.RequestHash, replayed.RequestHash)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	copyRow := *row
	require.False(t, copyRow.replay(cancelled, []PayableEntry{*original}, time.Now().Add(24*time.Hour)))
	require.Equal(t, original.Reference, replayed.Reference)
	_, err = fx.Service.RecordPayable(ctx, 1, fx.Order.ID, uuid.New(), cmd, audit)
	require.ErrorIs(t, err, ErrIdempotencyConflict)
	for _, bad := range []map[string]any{{"sequence": 3}, {"sequence": 1, "returned_minor": 1}, {"returned_minor": 0, "basis_hash": row.Version}, {"basis_hash": original.BasisHash, "supplier_id": uuid.New()}} {
		require.NoError(t, fx.Service.DB.Model(&PayableEntry{}).Where("id=?", original.ID).UpdateColumns(bad).Error)
		_, err = fx.Service.RecordPayable(ctx, 1, fx.Order.ID, actor, cmd, audit)
		require.ErrorIs(t, err, ErrIdempotencyConflict)
	}
}
