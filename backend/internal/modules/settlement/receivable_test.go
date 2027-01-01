package settlement

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/salesreturn"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"gorm.io/gorm"
)

func newReceivable(t *testing.T) (*Service, Receivable) {
	t.Helper()
	db := openSettlementTestDB(t)
	require.NoError(t, db.AutoMigrate(&ReceiptEntry{}, &salesreturn.SalesReturn{}, &salesreturn.RefundExecution{}, &operationlog.OperationLog{}))
	store := shop.Shop{TenantID: 41, ShopName: "Store", Platform: "manual", Status: "active", AuthStatus: "active"}
	require.NoError(t, db.Create(&store).Error)
	local := order.Order{TenantID: 41, ShopID: &store.ID, OrderNo: "AR-1", Platform: "manual", Status: "paid", PaymentStatus: "paid", TotalAmount: 100, Currency: "CNY"}
	require.NoError(t, db.Create(&local).Error)
	svc := &Service{DB: db, Clock: func() time.Time { return time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC) }}
	data := settlementCSV("TX1,AR-1,CNY,10000,1000,9000,2026-12-01T12:00:00Z")
	_, err := svc.Confirm(t.Context(), 41, Scope{}, store.ID, "a.csv", data, fileHash(data), "ar-test-file-one", nil)
	require.NoError(t, err)
	res, err := svc.Receivables(t.Context(), 41, Scope{}, ReceivableQuery{})
	require.NoError(t, err)
	require.Len(t, res.Rows, 1)
	detail, err := svc.Receivables(t.Context(), 41, Scope{}, ReceivableQuery{ID: res.Rows[0].ID})
	require.NoError(t, err)
	return svc, detail.Rows[0]
}

func TestReceiptEntryGroupsDoNotShareAppendCapacity(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	entries := []ReceiptEntry{{ReconciliationID: a, Sequence: 1}, {ReconciliationID: a, Sequence: 2}, {ReconciliationID: b, Sequence: 1}}
	grouped := groupReceiptEntryRows(entries)
	require.Len(t, grouped[a], 2)
	require.Same(t, &entries[1], &grouped[a][1])
	grouped[a] = append(grouped[a], ReceiptEntry{ReconciliationID: a, Sequence: 3})
	require.Equal(t, b, grouped[b][0].ReconciliationID)
	require.Empty(t, groupReceiptEntryRows(nil))
}

func TestReceivableLedger(t *testing.T) {
	svc, row := newReceivable(t)
	ctx := t.Context()
	actor := uuid.New()
	read := func() Receivable {
		report, err := svc.Receivables(ctx, 41, Scope{}, ReceivableQuery{ID: row.ID})
		require.NoError(t, err)
		return report.Rows[0]
	}
	require.Equal(t, "unconfirmed", row.State)
	require.Nil(t, row.Outstanding)
	count := 0
	audit := func(*gorm.DB, *ReceiptEntry) error { count++; return nil }
	cmd := ReceiptCommand{Kind: "confirm", Currency: "CNY", ShopID: row.ShopID, AmountMinor: "1000", DueDate: "2026-12-25", RefundTreatment: "none", Reference: "OPEN-01", IdempotencyKey: "opening-01", ExpectedVersion: row.Version}
	write := func(in ReceiptCommand) (*ReceiptEntry, error) {
		return svc.RecordReceipt(ctx, 41, Scope{}, row.ID, actor, in, audit)
	}
	_, err := svc.RecordReceipt(ctx, 41, Scope{RestrictStoreScope: true}, row.ID, actor, cmd, audit)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	failed := errors.New("audit failed")
	_, err = svc.RecordReceipt(ctx, 41, Scope{}, row.ID, actor, cmd, func(*gorm.DB, *ReceiptEntry) error { return failed })
	require.ErrorIs(t, err, failed)
	require.Equal(t, row.Version, read().Version)
	opening, err := write(cmd)
	require.NoError(t, err)
	replayed, err := write(cmd)
	require.NoError(t, err)
	require.Equal(t, opening.ID, replayed.ID)
	require.Equal(t, 1, count)
	cmd.AmountMinor = "1001"
	_, err = write(cmd)
	require.ErrorIs(t, err, ErrConflict)
	row = read()
	require.Equal(t, "overdue", row.State)
	require.Equal(t, 1, row.OverdueDays)
	require.Equal(t, 25, row.AgeDays)
	require.Equal(t, int64(8000), *row.Outstanding)
	for _, status := range []string{"cancelled", "unknown"} {
		require.NoError(t, svc.DB.Model(&order.Order{}).Where("id=?", *row.OrderID).Update("status", status).Error)
		require.Equal(t, "blocked", read().State)
	}
	require.NoError(t, svc.DB.Model(&order.Order{}).Where("id=?", *row.OrderID).Update("status", "delivered").Error)
	require.Equal(t, row.Version, read().Version)
	payment := ReceiptCommand{Kind: "receipt", ShopID: row.ShopID, Currency: "CNY", AmountMinor: "8001", ExpectedVersion: row.Version, Reference: "REC-01", IdempotencyKey: "receipt-01"}
	_, err = write(payment)
	require.ErrorIs(t, err, ErrConflict)
	payment.AmountMinor = "5000"
	payment.OccurredOn = "2026-12-27"
	_, err = write(payment)
	require.ErrorIs(t, err, ErrInvalidInput)
	payment.OccurredOn = "2026-12-02"
	partial, err := write(payment)
	require.NoError(t, err)
	require.Equal(t, "2026-12-02", read().Entries[1].OccurredOn)
	same, err := write(payment)
	require.NoError(t, err)
	require.Equal(t, partial.ID, same.ID)
	payment.OccurredOn = "2026-12-03"
	_, err = write(payment)
	require.ErrorIs(t, err, ErrConflict)
	payment.Reference = "REC-02"
	payment.IdempotencyKey = "receipt-02"
	payment.AmountMinor = "3000"
	_, err = write(payment)
	require.ErrorIs(t, err, ErrConflict)
	row = read()
	require.Equal(t, int64(3000), *row.Outstanding)
	payment.ExpectedVersion = row.Version
	last, err := write(payment)
	require.NoError(t, err)
	row = read()
	require.Equal(t, "settled", row.State)
	reverse := ReceiptCommand{Kind: "reverse", Currency: "CNY", ShopID: row.ShopID, AmountMinor: "3000", ExpectedVersion: row.Version, Reference: "UNDO-01", IdempotencyKey: "reverse-01", Reverses: &partial.ID}
	_, err = write(reverse)
	require.ErrorIs(t, err, ErrConflict)
	reverse.Reverses = &last.ID
	_, err = write(reverse)
	require.NoError(t, err)
	row = read()
	require.Equal(t, int64(3000), *row.Outstanding)
	beforeReplay := count
	original, err := write(payment)
	require.NoError(t, err)
	require.Equal(t, last.ID, original.ID)
	require.Equal(t, beforeReplay, count)
	require.Equal(t, row.Version, read().Version)
	_, err = svc.RecordReceipt(ctx, 41, Scope{RestrictStoreScope: true}, row.ID, actor, payment, audit)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	adjustment := settlementCSV("ADJ1,AR-1,CNY,0,4000,-4000,2026-12-21T12:00:00Z")
	_, err = svc.Confirm(ctx, 41, Scope{}, row.ShopID, "adj.csv", adjustment, fileHash(adjustment), "ar-test-adjust", nil)
	require.NoError(t, err)
	row = read()
	require.Equal(t, "review", row.State)
	require.Nil(t, row.Outstanding)
	require.Equal(t, int64(5000), *row.Installments)
	cmd.Kind = "review"
	cmd.AmountMinor = "1000"
	cmd.Reference = "REVIEW-01"
	cmd.IdempotencyKey = "review-01"
	cmd.ExpectedVersion = row.Version
	_, err = write(cmd)
	require.NoError(t, err)
	row = read()
	require.Equal(t, "excess", row.State)
	require.Equal(t, int64(1000), *row.Excess)
	facts := receiptDocument(row)
	require.Len(t, facts.Movements, 2)
	require.Equal(t, "2026-12-02", facts.Movements[0].OccurredOn)
	require.Empty(t, facts.Movements[0].Reversal)
	require.Equal(t, "UNDO-01", facts.Movements[1].Reversal)
	report, err := svc.Receivables(ctx, 41, Scope{}, ReceivableQuery{Summary: true})
	require.NoError(t, err)
	require.Empty(t, report.Rows)
	require.Equal(t, 1, report.Counts.Excess)
	_, err = svc.Receivables(ctx, 42, Scope{}, ReceivableQuery{ID: row.ID})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.NoError(t, svc.DB.Model(&ReceiptEntry{}).Where("id=?", partial.ID).Update("amount_minor", 123).Error)
	require.Equal(t, "blocked", read().State)
	_, err = write(reverse)
	require.ErrorIs(t, err, ErrConflict)
}

func TestReceivableRefundCoverage(t *testing.T) {
	svc, row := newReceivable(t)
	ctx := t.Context()
	now := svc.now()
	read := func() Receivable {
		d, err := svc.Receivables(ctx, 41, Scope{}, ReceivableQuery{ID: row.ID})
		require.NoError(t, err)
		return d.Rows[0]
	}
	sale := salesreturn.SalesReturn{TenantID: 41, OrderID: *row.OrderID, Status: "completed", ReturnNo: "R1", Currency: "CNY", RefundAmountMinor: 500, CompletedAt: &now}
	require.NoError(t, svc.DB.Create(&sale).Error)
	require.Equal(t, "blocked", read().State)
	refund := salesreturn.RefundExecution{TenantID: 41, SalesReturnID: sale.ID, OrderID: *row.OrderID, InternalShopID: &row.ShopID, Status: "succeeded", RefundAmountMinor: 500, Currency: "CNY", ExecutedAt: &now}
	require.NoError(t, svc.DB.Create(&refund).Error)
	row = read()
	require.NotNil(t, row.Refund)
	require.Equal(t, int64(500), *row.Refund)
	require.NoError(t, svc.DB.Model(&sale).Update("completed_at", nil).Error)
	require.Equal(t, "blocked", read().State)
	require.NoError(t, svc.DB.Model(&sale).Update("completed_at", now).Error)
	cmd := ReceiptCommand{Kind: "confirm", Currency: "CNY", ShopID: row.ShopID, AmountMinor: "0", DueDate: "2026-12-30", RefundTreatment: "none", Reference: "OPEN-01", IdempotencyKey: "opening-01", ExpectedVersion: row.Version}
	write := func() error {
		_, err := svc.RecordReceipt(ctx, 41, Scope{}, row.ID, uuid.New(), cmd, func(*gorm.DB, *ReceiptEntry) error { return nil })
		return err
	}
	require.ErrorIs(t, write(), ErrConflict)
	cmd.RefundTreatment = "deduct"
	require.NoError(t, write())
	row = read()
	require.Equal(t, int64(8500), *row.Outstanding)
	cmd.Kind = "review"
	cmd.ExpectedVersion = row.Version
	cmd.RefundTreatment = "included"
	cmd.Reference = "review"
	cmd.IdempotencyKey = "review-01"
	require.NoError(t, write())
	report, err := svc.Receivables(ctx, 41, Scope{}, ReceivableQuery{Summary: true})
	require.NoError(t, err)
	require.Equal(t, "9000", report.Forecast["CNY"].NextSeven)
	require.NoError(t, svc.DB.Model(&refund).Update("currency", "USD").Error)
	require.Equal(t, "blocked", read().State)
}

func TestReceivableScopeAndRefundScale(t *testing.T) {
	svc, row := newReceivable(t)
	ctx := t.Context()
	for _, q := range []ReceivableQuery{{ShopID: &row.ShopID}, {ID: row.ID}} {
		d, err := svc.Receivables(ctx, 41, Scope{}, q)
		require.NoError(t, err)
		require.False(t, d.AllStores)
	}
	_, err := svc.Receivables(ctx, 42, Scope{}, ReceivableQuery{ID: row.ID})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.NoError(t, svc.DB.Model(&shop.Shop{}).Where("id=?", row.ShopID).Update("platform", "other").Error)
	d, err := svc.Receivables(ctx, 41, Scope{}, ReceivableQuery{})
	require.NoError(t, err)
	require.Equal(t, 1, d.Counts.Blocked)
	require.Empty(t, d.Forecast)
	now := svc.now()
	sale := uuid.New()
	for _, currency := range []string{"JPY", "KWD", "CLF"} {
		row.Currency = currency
		facts := cashFacts{paymentState: paymentState{Status: "paid", PaymentStatus: "paid"},
			Returns:    []returnEvidence{{ID: sale, Status: "completed", CompletedAt: &now, Currency: currency, RefundAmountMinor: 1}},
			Executions: []executionEvidence{{SalesReturnID: sale, Status: "succeeded", Currency: currency, RefundAmountMinor: 1, ExecutedAt: &now}}}
		_, ok := facts.verifiedRefund(row.ReconciliationRow, now)
		require.False(t, ok)
		facts.Returns = nil
		facts.Executions = nil
		_, ok = facts.verifiedRefund(row.ReconciliationRow, now)
		require.True(t, ok)
	}
}

func TestReceivableHTTP(t *testing.T) {
	svc, row := newReceivable(t)
	db := svc.DB
	require.NoError(t, db.AutoMigrate(&admin.AdminUser{}, &admin.UserStorePermission{}))
	router := func(role string) *gin.Engine {
		actor := admin.AdminUser{Username: admin.NewInternalUsername(), Role: role, PasswordHash: "test", Status: admin.StatusActive, TenantID: 41}
		require.NoError(t, db.Create(&actor).Error)
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set(ctxkey.AdminID, actor.ID.String())
			c.Set(ctxkey.TenantID, int64(41))
			c.Next()
		})
		Register(r.Group("/api/v1"), &Handler{Svc: svc, OpLog: &operationlog.Service{DB: db}})
		return r
	}
	path := "/api/v1/settlement-receivables"
	request := func(r *gin.Engine, method, url string, body []byte) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}
	write := path + "/" + row.ID.String() + "/entries"
	for _, role := range []string{"operator", "reviewer", "readonly"} {
		r := router(role)
		require.Equal(t, 403, request(r, "GET", path, nil).Code)
		require.Equal(t, 403, request(r, "POST", write, nil).Code)
	}
	r := router("admin")
	require.Equal(t, 400, request(r, "GET", path+"?mode=summary&id="+row.ID.String(), nil).Code)
	require.Equal(t, 400, request(r, "GET", path+"?shopId=bad", nil).Code)
	rec := request(r, "GET", path+"?id="+row.ID.String(), nil)
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"outstandingMinor":null`)
	require.Contains(t, rec.Body.String(), `"openingMinor":null`)
	cmd := ReceiptCommand{Kind: "confirm", Currency: "CNY", ShopID: row.ShopID, AmountMinor: "0", DueDate: "2026-12-26", RefundTreatment: "none", Reference: "OPEN-01", IdempotencyKey: "opening-01", ExpectedVersion: row.Version}
	data, err := json.Marshal(cmd)
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		rec = request(r, "POST", write, data)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "idempotencyKey")
	}
	var count int64
	require.NoError(t, db.Model(&operationlog.OperationLog{}).Where("tenant_id=? AND action=?", 41, "settlement.receivable.confirm").Count(&count).Error)
	require.Equal(t, int64(1), count)
}

func TestReceiptV1EncodingUnchanged(t *testing.T) {
	cmd := ReceiptCommand{Kind: "receipt", AmountMinor: "1"}
	raw, err := json.Marshal(cmd)
	require.NoError(t, err)
	require.Equal(t, `{"kind":"receipt","shopId":"00000000-0000-0000-0000-000000000000","amountMinor":"1","currency":"","reference":"","dueDate":"","refundTreatment":"","reverses":null,"expectedVersion":"","idempotencyKey":""}`, string(raw))
	old := ReceiptEntry{Kind: "receipt"}
	raw, err = json.Marshal(old)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "occurredOn")
	changed := old
	changed.OccurredOn = "2026-01-01"
	require.NotEqual(t, receiptDigest("basis", []ReceiptEntry{old}), receiptDigest("basis", []ReceiptEntry{changed}))
}

func TestReceiptReplayRejectsMissingOrderEvidence(t *testing.T) {
	svc, row := newReceivable(t)
	actor := uuid.New()
	cmd := ReceiptCommand{Kind: "confirm", ShopID: row.ShopID, Currency: "CNY", AmountMinor: "0", DueDate: "2030-01-01", RefundTreatment: "none", Reference: "OPEN-01", IdempotencyKey: "receipt-open-test", ExpectedVersion: row.Version}
	write := func() (*ReceiptEntry, error) {
		return svc.RecordReceipt(t.Context(), 41, Scope{}, row.ID, actor, cmd, func(*gorm.DB, *ReceiptEntry) error { return nil })
	}
	first, err := write()
	require.NoError(t, err)
	replayed, err := write()
	require.NoError(t, err)
	require.Equal(t, first.CommandHash, replayed.CommandHash)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	copyRow := row
	require.False(t, copyRow.replay(cancelled, []ReceiptEntry{*first}, time.Now().Add(24*time.Hour)))
	require.Equal(t, first.Reference, replayed.Reference)
	cmd.Reference = "OTHER-01"
	_, err = write()
	require.ErrorIs(t, err, ErrConflict)
	cmd.Reference = "OPEN-01"
	require.NoError(t, svc.DB.Model(first).UpdateColumn("sequence", 2).Error)
	_, err = write()
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, svc.DB.Model(first).UpdateColumns(map[string]any{"sequence": 1, "order_id": uuid.New()}).Error)
	_, err = write()
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, svc.DB.Model(first).UpdateColumn("order_id", uuid.Nil).Error)
	_, err = write()
	require.ErrorIs(t, err, ErrConflict)
}
