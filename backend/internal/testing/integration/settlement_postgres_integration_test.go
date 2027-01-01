//go:build integration || inventorypostgres

package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/database"
	"github.com/trademind-ai/trademind/backend/internal/modules/cashflow"
	"github.com/trademind-ai/trademind/backend/internal/modules/order"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/settlement"
	"github.com/trademind-ai/trademind/backend/internal/modules/shop"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
	"github.com/trademind-ai/trademind/backend/internal/testing/safeenv"
	"gorm.io/gorm"
)

func TestSettlementPostgresConcurrentImportConstraints(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	_, ok, err := safeenv.TestDatabaseURLFromEnv()
	require.NoError(t, err)
	if !ok {
		t.Skip("TEST_DATABASE_URL is not set; skipping settlement PostgreSQL constraints")
	}

	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))
	require.NoError(t, database.AutoMigrate(db))
	require.True(t, db.Migrator().HasColumn(&settlement.ReceiptEntry{}, "OccurredOn"))
	require.True(t, db.Migrator().HasColumn(&procurement.PayableEntry{}, "OccurredOn"))
	require.True(t, db.Migrator().HasIndex(&cashflow.Snapshot{}, "ux_cash_snapshot_key"))
	require.True(t, db.Migrator().HasIndex(&settlement.Import{}, "ux_settlement_import_idempotency"))
	require.True(t, db.Migrator().HasIndex(&settlement.Import{}, "ux_settlement_import_file"))
	require.True(t, db.Migrator().HasIndex(&settlement.Transaction{}, "ux_settlement_external_transaction"))

	tenantID := time.Now().UnixNano()
	shopRow := shop.Shop{
		TenantID: tenantID, Platform: "manual", ShopName: "Settlement PostgreSQL",
		ExternalShopID: "settlement-postgres-test", Status: "active", AuthStatus: "mock",
	}
	require.NoError(t, db.Create(&shopRow).Error)

	header := "external_transaction_id,order_no,currency,order_gross_minor,platform_fee_minor,settlement_amount_minor,settled_at\n"
	dataA := []byte(header +
		"SETTLEMENT-PG-SHARED,SO-PG-1,CNY,10000,1000,9000,2026-09-07T01:00:00Z\n" +
		"SETTLEMENT-PG-A,SO-PG-1,CNY,0,-100,100,2026-09-07T02:00:00Z\n")
	dataB := []byte(header +
		"SETTLEMENT-PG-SHARED,SO-PG-1,CNY,10000,1000,9000,2026-09-07T01:00:00Z\n" +
		"SETTLEMENT-PG-B,SO-PG-1,CNY,0,-200,200,2026-09-07T03:00:00Z\n")
	previewA, err := (&settlement.Service{DB: db}).Preview(t.Context(), tenantID, settlement.Scope{}, shopRow.ID, "a.csv", dataA)
	require.NoError(t, err)
	require.True(t, previewA.Valid)
	previewB, err := (&settlement.Service{DB: db}).Preview(t.Context(), tenantID, settlement.Scope{}, shopRow.ID, "b.csv", dataB)
	require.NoError(t, err)
	require.True(t, previewB.Valid)

	type request struct {
		name string
		data []byte
		hash string
		key  string
	}
	requests := []request{
		{name: "a.csv", data: dataA, hash: previewA.FileHash, key: "settlement-postgres-import-a"},
		{name: "b.csv", data: dataB, hash: previewB.FileHash, key: "settlement-postgres-import-b"},
	}
	start := make(chan struct{})
	errs := make(chan error, len(requests))
	var wg sync.WaitGroup
	for _, input := range requests {
		input := input
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			svc := &settlement.Service{DB: db.Session(&gorm.Session{NewDB: true})}
			_, confirmErr := svc.Confirm(context.Background(), tenantID, settlement.Scope{}, shopRow.ID, input.name, input.data, input.hash, input.key, nil)
			errs <- confirmErr
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	var successes int
	for confirmErr := range errs {
		require.NoError(t, confirmErr)
		successes++
	}
	require.Equal(t, 2, successes)

	var importCount, transactionCount, sharedTransactionCount, duplicateRowCount int64
	require.NoError(t, db.Model(&settlement.Import{}).Where("tenant_id = ?", tenantID).Count(&importCount).Error)
	require.NoError(t, db.Model(&settlement.Import{}).
		Where("tenant_id = ?", tenantID).
		Select("COALESCE(SUM(duplicate_rows), 0)").
		Scan(&duplicateRowCount).Error)
	require.NoError(t, db.Model(&settlement.Transaction{}).Where("tenant_id = ?", tenantID).Count(&transactionCount).Error)
	require.NoError(t, db.Model(&settlement.Transaction{}).
		Where("tenant_id = ? AND external_transaction_id = ?", tenantID, "SETTLEMENT-PG-SHARED").
		Count(&sharedTransactionCount).Error)
	require.EqualValues(t, 2, importCount)
	require.EqualValues(t, 3, transactionCount)
	require.EqualValues(t, 1, sharedTransactionCount)
	require.EqualValues(t, 1, duplicateRowCount)

	list, err := (&settlement.Service{DB: db}).List(t.Context(), tenantID, settlement.Scope{}, settlement.ListQuery{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Total)
	require.Len(t, list.List, 1)

	t.Run("only one competing receipt can consume a revision", func(t *testing.T) {
		for _, idx := range []string{"ux_receipt_seq", "ux_receipt_command", "ux_receipt_reference"} {
			require.True(t, db.Migrator().HasIndex(&settlement.ReceiptEntry{}, idx))
		}
		local := order.Order{TenantID: tenantID, ShopID: &shopRow.ID, Platform: "manual", OrderNo: "SO-PG-1", Status: "paid", PaymentStatus: "paid", Currency: "CNY", TotalAmount: 100}
		require.NoError(t, db.Create(&local).Error)
		svc := &settlement.Service{DB: db}
		read := func() settlement.Receivable {
			result, err := svc.Receivables(t.Context(), tenantID, settlement.Scope{}, settlement.ReceivableQuery{ID: list.List[0].ID})
			require.NoError(t, err)
			return result.Rows[0]
		}
		row := read()
		require.Equal(t, "unconfirmed", row.State)
		actor := uuid.New()
		write := func(cmd settlement.ReceiptCommand) error {
			_, err := svc.RecordReceipt(t.Context(), tenantID, settlement.Scope{}, list.List[0].ID, actor, cmd, func(*gorm.DB, *settlement.ReceiptEntry) error { return nil })
			return err
		}
		require.NoError(t, write(settlement.ReceiptCommand{Kind: "confirm", Currency: "CNY", ShopID: shopRow.ID, Reference: "OPEN", AmountMinor: "0", DueDate: time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly), RefundTreatment: "none", ExpectedVersion: row.Version, IdempotencyKey: "opening-pg"}))
		row = read()
		require.Equal(t, int64(9300), *row.Outstanding)
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, ref := range []string{"PAYMENT-1", "PAYMENT-2"} {
			go func(ref string) {
				<-start
				results <- write(settlement.ReceiptCommand{Kind: "receipt", Currency: "CNY", ShopID: shopRow.ID, Reference: ref, OccurredOn: time.Now().UTC().Format(time.DateOnly), AmountMinor: "3000", ExpectedVersion: row.Version, IdempotencyKey: ref})
			}(ref)
		}
		close(start)
		first, second := <-results, <-results
		require.True(t, first == nil && errors.Is(second, settlement.ErrConflict) || second == nil && errors.Is(first, settlement.ErrConflict), "unexpected results: %v, %v", first, second)
		updated := read()
		require.Len(t, updated.Entries, 2)
		require.Equal(t, int64(6300), *updated.Outstanding)
		flow := cashflow.Service{DB: db, Receipts: settlement.ReceiptFacts, Payments: procurement.PaymentFacts}
		scope := cashflow.Scope{Tenant: tenantID, Actor: actor, Incoming: true, Outgoing: true, Save: true, Suppliers: true, Warehouses: true}
		day := updated.Entries[1].OccurredOn
		checkLedgerRead(t, db, settlement.ReceiptEntry{}.TableName(), 2, func() {
			report, err := flow.Overview(t.Context(), scope, cashflow.Query{Start: day, End: day, View: "entries", Basis: "actual", Interval: "day", Page: 1, Size: 20})
			require.NoError(t, err)
			require.Len(t, report.Rows, 1)
			require.Equal(t, "3000", report.Currencies[0].Current.Net)
			require.Len(t, report.Currencies[0].Trend, 1)
			require.Equal(t, report.Currencies[0].Current.Net, report.Currencies[0].Trend[0].Net)
		})
		in := cashflow.SaveRequest{Currency: "CNY", Days: 7, IdempotencyKey: uuid.New()}
		fail := errors.New("audit failed")
		_, err = flow.Save(t.Context(), scope, in, func(*gorm.DB, cashflow.Snapshot) error { return fail })
		require.ErrorIs(t, err, fail)
		history, err := flow.History(t.Context(), scope, 1)
		require.NoError(t, err)
		require.Empty(t, history)
		calls := 0
		audit := func(*gorm.DB, cashflow.Snapshot) error { calls++; return nil }
		saved, err := flow.Save(t.Context(), scope, in, audit)
		require.NoError(t, err)
		again, err := flow.Save(t.Context(), scope, in, audit)
		require.NoError(t, err)
		require.Equal(t, saved.ID, again.ID)
		require.Error(t, db.Exec(`UPDATE cash_forecast_snapshots SET currency='USD' WHERE id=?`, saved.ID).Error)
		require.Error(t, db.Exec(`DELETE FROM cash_forecast_snapshots WHERE id=?`, saved.ID).Error)
		require.Equal(t, 1, calls)
		review, err := flow.Compare(t.Context(), scope, saved.ID, 1)
		require.NoError(t, err)
		require.Equal(t, "6300", review.Expected.In)
		require.Nil(t, review.Delta)
		// A lost response and two distinct reversal requests must both
		// resolve to exactly one correcting entry, without changing the snapshot.
		commands := []settlement.ReceiptCommand{}
		for _, key := range []string{"reverse-pg-1", "reverse-pg-2"} {
			commands = append(commands, settlement.ReceiptCommand{Kind: "reverse", ShopID: shopRow.ID, Currency: "CNY", AmountMinor: "3000", Reference: key, Reverses: &updated.Entries[1].ID, ExpectedVersion: updated.Version, IdempotencyKey: key})
		}
		gate := make(chan struct{})
		for _, command := range commands {
			go func() { <-gate; results <- write(command) }()
		}
		close(gate)
		first, second = <-results, <-results
		require.True(t, first == nil && errors.Is(second, settlement.ErrConflict) || second == nil && errors.Is(first, settlement.ErrConflict))
		corrected := read()
		require.Len(t, corrected.Entries, 3)
		require.EqualValues(t, 9300, *corrected.Outstanding)
		for _, cmd := range commands {
			if cmd.IdempotencyKey == corrected.Entries[2].IdempotencyKey {
				require.NoError(t, write(cmd))
			}
		}
		require.Len(t, read().Entries, 3)
		after, err := flow.Compare(t.Context(), scope, saved.ID, 1)
		require.NoError(t, err)
		require.Equal(t, review.Expected, after.Expected)
		// Build a longer history with the real validator. Keep the reversed
		// receipt and ensure pagination never truncates the daily total.
		const installments = 32
		for i := range installments {
			ref := fmt.Sprintf("TAIL-IN-%03d", i)
			require.NoError(t, write(settlement.ReceiptCommand{Kind: "receipt", Currency: "CNY", ShopID: shopRow.ID,
				Reference: ref, OccurredOn: day, AmountMinor: "1", ExpectedVersion: corrected.Version, IdempotencyKey: ref}))
			corrected = read()
		}
		require.EqualValues(t, 9300-installments, *corrected.Outstanding)
		checkLedgerRead(t, db, settlement.ReceiptEntry{}.TableName(), 3+installments, func() {
			report, err := flow.Overview(t.Context(), scope, cashflow.Query{Start: day, End: day, View: "entries", Basis: "actual", Interval: "day", Page: 2, Size: 20})
			require.NoError(t, err)
			require.Len(t, report.Rows, installments-20)
			require.Len(t, report.Currencies, 1)
			require.Equal(t, "32", report.Currencies[0].Current.Net)
			require.Len(t, report.Currencies[0].Trend, 1)
			require.Equal(t, report.Currencies[0].Current.Net, report.Currencies[0].Trend[0].Net)
		})
		after, err = flow.Compare(t.Context(), scope, saved.ID, 1)
		require.NoError(t, err)
		require.Equal(t, review.Expected, after.Expected)
		scope.Tenant++
		_, err = flow.Compare(t.Context(), scope, saved.ID, 1)
		require.Error(t, err)
	})
}
