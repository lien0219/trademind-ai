package settlement

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ReceivableQuery struct {
	ShopID  *uuid.UUID
	ID      uuid.UUID
	Summary bool
}

type paymentState struct {
	ID                    uuid.UUID
	Status, PaymentStatus string
}
type returnEvidence struct {
	CompletedAt       *time.Time
	ID, OrderID       uuid.UUID
	Status, Currency  string
	RefundAmountMinor int64
}
type executionEvidence struct {
	ID, OrderID, SalesReturnID uuid.UUID
	InternalShopID             *uuid.UUID
	Status, Currency           string
	RefundAmountMinor          int64
	ExecutedAt                 *time.Time
}
type cashFacts struct {
	paymentState
	Returns    []returnEvidence
	Executions []executionEvidence
}

// Restrict every lookup to the tenant and the exact orders already matched to
// visible shops. The mutation path locks the source records before replay.
func loadCashFacts(tx *gorm.DB, tenant int64, orders []orderFact, lock bool) (map[uuid.UUID]*cashFacts, error) {
	out := map[uuid.UUID]*cashFacts{}
	if len(orders) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(orders))
	for _, o := range orders {
		ids = append(ids, o.ID)
	}
	query := func(table string) *gorm.DB {
		q := tx.Table(table).Where("tenant_id=? AND deleted_at IS NULL", tenant).Order("id")
		if lock {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		return q
	}
	var states []paymentState
	if err := query("orders").Select("id,status,payment_status").Where("id IN ?", ids).Find(&states).Error; err != nil {
		return nil, err
	}
	for _, s := range states {
		out[s.ID] = &cashFacts{paymentState: s}
	}
	var returns []returnEvidence
	if err := query("sales_returns").Select("id,order_id,status,currency,refund_amount_minor,completed_at").Where("order_id IN ?", ids).Find(&returns).Error; err != nil {
		return nil, err
	}
	for _, r := range returns {
		if r.CompletedAt != nil {
			timestamp := r.CompletedAt.UTC()
			r.CompletedAt = &timestamp
		}
		if f := out[r.OrderID]; f != nil {
			f.Returns = append(f.Returns, r)
		}
	}
	var executions []executionEvidence
	if err := query("refund_executions").Select("id,order_id,sales_return_id,internal_shop_id,status,currency,refund_amount_minor,executed_at").Where("order_id IN ?", ids).Find(&executions).Error; err != nil {
		return nil, err
	}
	for _, e := range executions {
		if e.ExecutedAt != nil {
			timestamp := e.ExecutedAt.UTC()
			e.ExecutedAt = &timestamp
		}
		if f := out[e.OrderID]; f != nil {
			f.Executions = append(f.Executions, e)
		}
	}
	return out, nil
}

func (f *cashFacts) verifiedRefund(row ReconciliationRow, now time.Time) (int64, bool) {
	if f == nil || (f.PaymentStatus != "paid" && f.PaymentStatus != "refunded" && f.PaymentStatus != "partially_refunded") {
		return 0, false
	}
	switch f.Status {
	case "pending", "paid", "processing", "shipped", "delivered", "refunded", "closed":
		// Payment evidence is checked separately from the order's lifecycle.
	default:
		return 0, false
	}
	successful := map[uuid.UUID]executionEvidence{}
	for _, e := range f.Executions {
		if e.Status != "succeeded" || e.Currency != row.Currency || e.ExecutedAt == nil || e.ExecutedAt.After(now) || e.ExecutedAt.IsZero() || (e.InternalShopID != nil && *e.InternalShopID != row.ShopID) {
			return 0, false
		}
		if _, exists := successful[e.SalesReturnID]; exists {
			return 0, false
		}
		successful[e.SalesReturnID] = e
	}
	var total int64
	for _, r := range f.Returns {
		if r.Status == "cancelled" {
			continue
		}
		// Legacy sales returns are displayed in hundredths, whereas settlement
		// imports use currency minor units. Never infer the scale of an ambiguous refund.
		if r.RefundAmountMinor > 0 && currencyExponent(row.Currency) != 2 {
			return 0, false
		}
		if r.Status != "completed" || r.CompletedAt == nil || r.CompletedAt.IsZero() || r.CompletedAt.After(now) || r.Currency != row.Currency || r.RefundAmountMinor < 0 || r.RefundAmountMinor > *row.OrderGrossMinor-total {
			return 0, false
		}
		if r.RefundAmountMinor == 0 {
			continue
		}
		e, ok := successful[r.ID]
		if !ok || e.RefundAmountMinor != r.RefundAmountMinor {
			return 0, false
		}
		total += r.RefundAmountMinor
		delete(successful, r.ID)
	}
	if len(successful) > 0 || ((f.PaymentStatus == "refunded" || f.Status == "refunded") && total != *row.OrderGrossMinor) ||
		(f.PaymentStatus == "partially_refunded" && (total == 0 || total >= *row.OrderGrossMinor)) {
		return 0, false
	}
	return total, true
}

func receivableFor(ctx context.Context, row ReconciliationRow, facts []Transaction, cash *cashFacts, entries []ReceiptEntry, now time.Time) Receivable {
	blocked := Receivable{ReconciliationRow: row, State: "blocked"}
	if row.Status != StatusMatched || row.OrderID == nil || row.SettlementAmountMinor == nil || *row.SettlementAmountMinor < 0 ||
		row.OrderGrossMinor == nil || !validCurrency(row.Currency) || row.FirstSettledAt.IsZero() || row.LastSettledAt.After(now) {
		return blocked
	}
	refund, ok := cash.verifiedRefund(row, now)
	if !ok {
		return blocked
	}
	for _, t := range facts {
		if t.ID == uuid.Nil || t.OrderGrossMinor < 0 || !jsonSafeInteger(t.OrderGrossMinor) || !jsonSafeInteger(t.PlatformFeeMinor) || !jsonSafeInteger(t.SettlementAmountMinor) {
			return blocked
		}
	}
	// A routine fulfillment transition (e.g. shipped to delivered) is not
	// a new financial event. Validate status first, then bind only payment facts.
	basis := receiptDigest("receivable_v1", row.OrderID, row.Currency, row.OrderGrossMinor, row.PlatformFeeMinor, facts, cash.PaymentStatus, cash.Returns, cash.Executions)
	if basis == "" {
		return blocked
	}
	result := Receivable{ReconciliationRow: row, Refund: &refund, basis: basis}
	if !result.replay(ctx, entries, now) {
		return blocked
	}
	return result
}

func readReceivables(ctx context.Context, tx *gorm.DB, tenant int64, groups []groupFact, now time.Time, lock bool) ([]Receivable, error) {
	repo := repository{db: tx}
	ids := make([]uuid.UUID, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	facts, err := repo.listTransactions(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	orders, err := repo.listOrders(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	cash, err := loadCashFacts(tx, tenant, orders, lock)
	if err != nil {
		return nil, err
	}
	if lock {
		// Re-read the monetary fields after any wait for the local order lock.
		orders, err = repo.listOrders(ctx, tenant, ids)
		if err != nil {
			return nil, err
		}
	}
	var entries []ReceiptEntry
	entryQuery := tx.Where("tenant_id=? AND reconciliation_id IN ?", tenant, ids)
	if len(ids) > 1 {
		entryQuery = entryQuery.Order("reconciliation_id")
	}
	if err := entryQuery.Order("sequence").Find(&entries).Error; err != nil {
		return nil, err
	}
	ledger := groupReceiptEntryRows(entries)
	transactions := map[uuid.UUID][]Transaction{}
	local := map[uuid.UUID][]orderFact{}
	for _, t := range facts {
		t.CreatedAt, t.UpdatedAt, t.SettledAt = t.CreatedAt.UTC(), t.UpdatedAt.UTC(), t.SettledAt.UTC()
		transactions[t.ReconciliationID] = append(transactions[t.ReconciliationID], t)
	}
	for _, o := range orders {
		local[o.ReconciliationID] = append(local[o.ReconciliationID], o)
	}
	rows := make([]Receivable, 0, len(groups))
	for _, g := range groups {
		for _, t := range transactions[g.ID] {
			if t.ShopID != g.ShopID {
				return nil, ErrConflict
			}
		}
		row := calculateGroup(g, transactions[g.ID], local[g.ID])
		var evidence *cashFacts
		if row.OrderID != nil && g.ShopPlatform != "" && strings.EqualFold(g.ShopPlatform, row.Platform) {
			evidence = cash[*row.OrderID]
		}
		rows = append(rows, receivableFor(ctx, row, transactions[g.ID], evidence, ledger[g.ID], now))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// Rows are ordered by reconciliation_id, sequence. Appending to one
// ledger must never overwrite the next group's evidence.
func groupReceiptEntryRows(entries []ReceiptEntry) map[uuid.UUID][]ReceiptEntry {
	ledger := make(map[uuid.UUID][]ReceiptEntry)
	start := 0
	for i := range entries {
		e := &entries[i]
		e.CreatedAt, e.UpdatedAt = e.CreatedAt.UTC(), e.UpdatedAt.UTC()
		if i+1 == len(entries) || entries[i+1].ReconciliationID != e.ReconciliationID {
			ledger[e.ReconciliationID] = entries[start : i+1 : i+1]
			start = i + 1
		}
	}
	return ledger
}

func (s *Service) Receivables(ctx context.Context, tenant int64, scope Scope, q ReceivableQuery) (*ReceivableReport, error) {
	if tenant <= 0 || (q.ShopID != nil && *q.ShopID == uuid.Nil) {
		return nil, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out := &ReceivableReport{Rows: []Receivable{}, Forecast: cashplan.Plan{}, AllStores: !scope.RestrictStoreScope && q.ShopID == nil && q.ID == uuid.Nil}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Fix the UTC day before paging through the repeatable-read snapshot.
		if s.Clock == nil && tx.Dialector.Name() == "postgres" {
			if err := tx.Raw("SELECT statement_timestamp()").Scan(&out.AsOf).Error; err != nil {
				return err
			}
			out.AsOf = out.AsOf.UTC()
		} else {
			out.AsOf = s.now()
		}
		repo := repository{db: tx}
		var groups []groupFact
		if q.ID != uuid.Nil {
			group, err := repo.getGroup(ctx, tenant, scope, q.ID)
			if err != nil {
				return err
			}
			if q.ShopID != nil && group.ShopID != *q.ShopID {
				return gorm.ErrRecordNotFound
			}
			groups = []groupFact{*group}
		} else {
			var total int64
			var err error
			groups, total, err = repo.listGroups(ctx, tenant, scope, ListQuery{ShopID: q.ShopID}, 0, MaxExportRows+1)
			if err != nil {
				return err
			}
			if total > MaxExportRows {
				return ErrTooManyRows
			}
			if int64(len(groups)) != total {
				return ErrConflict
			}
		}
		out.Total = len(groups)
		for first := 0; first < len(groups); first += 200 {
			rows, err := readReceivables(ctx, tx, tenant, groups[first:min(first+200, len(groups))], out.AsOf, false)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if q.ID == uuid.Nil {
					row.Entries = nil
					row.LastReceipt = nil
					row.Version = ""
				}
				out.add(row, q.Summary)
			}
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type ReceiptAudit func(*gorm.DB, *ReceiptEntry) error

func (s *Service) RecordReceipt(ctx context.Context, tenant int64, scope Scope, id, actor uuid.UUID, in ReceiptCommand, audit ReceiptAudit) (*ReceiptEntry, error) {
	if tenant <= 0 || actor == uuid.Nil || id == uuid.Nil || audit == nil {
		return nil, ErrInvalidInput
	}
	if !cashplan.ValidOccurrence(in.OccurredOn, in.Kind == "receipt", s.now()) {
		return nil, ErrInvalidInput
	}
	amount, err := in.amount()
	if err != nil {
		return nil, err
	}
	if !scopeAllowsShop(scope, in.ShopID) {
		return nil, gorm.ErrRecordNotFound
	}
	in.Reference = strings.ToUpper(in.Reference)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var result ReceiptEntry
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := repository{db: tx}
		if err := repo.lockShop(ctx, tenant, in.ShopID); err != nil {
			return err
		}
		group, err := repo.getGroup(ctx, tenant, scope, id)
		if err != nil {
			return err
		}
		if group.ShopID != in.ShopID {
			return gorm.ErrRecordNotFound
		}
		var prior ReceiptEntry
		found := tx.Select("id", "reconciliation_id", "sequence").Where("tenant_id=? AND idempotency_key=?", tenant, in.IdempotencyKey).Limit(1).Find(&prior)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected != 0 {
			// The v1 command digest does not cover the stored order, sequence or time.
			if prior.ID == uuid.Nil || prior.Sequence < 1 || prior.ReconciliationID != id {
				return ErrConflict
			}
			// Check the stored order and sequence against the scoped chain.
			// A later review or reversal does not invalidate the original entry.
			rows, err := readReceivables(ctx, tx, tenant, []groupFact{*group}, s.now(), true)
			if err != nil {
				return err
			}
			if len(rows) != 1 || prior.Sequence > len(rows[0].Entries) || rows[0].Entries[prior.Sequence-1].ID != prior.ID {
				return ErrConflict
			}
			result = rows[0].Entries[prior.Sequence-1]
			if result.OrderID == uuid.Nil || result.ActorID != actor || result.IdempotencyKey != in.IdempotencyKey ||
				result.CommandHash != receiptDigest(tenant, id, actor, in, result.Basis, result.Net) {
				return ErrConflict
			}
			return nil
		}
		rows, err := readReceivables(ctx, tx, tenant, []groupFact{*group}, s.now(), true)
		if err != nil {
			return err
		}
		r := rows[0]
		if r.State == "blocked" || r.Version != in.ExpectedVersion || r.Currency != in.Currency {
			return ErrConflict
		}
		var net int64
		switch in.Kind {
		case "confirm", "review":
			if (r.State == "unconfirmed") != (in.Kind == "confirm") {
				return ErrConflict
			}
			var ok bool
			net, ok = r.net(in.RefundTreatment)
			if !ok || (amount > *r.SettlementAmountMinor && (in.Kind != "review" || r.Opening == nil || amount != *r.Opening)) {
				return ErrConflict
			}
		case "receipt", "reverse":
			if r.Net == nil {
				return ErrConflict
			}
			net = *r.Net
		}
		result = ReceiptEntry{TenantID: tenant, ShopID: r.ShopID, ReconciliationID: id, OrderID: *r.OrderID, Sequence: len(r.Entries) + 1,
			ActorID: actor, Kind: in.Kind, AmountMinor: amount, Currency: r.Currency, Reference: in.Reference, OccurredOn: in.OccurredOn, DueDate: in.DueDate,
			RefundTreatment: in.RefundTreatment, Reverses: in.Reverses, Net: net, Basis: r.basis, ExpectedVersion: in.ExpectedVersion, IdempotencyKey: in.IdempotencyKey,
			CommandHash: receiptDigest(tenant, id, actor, in, r.basis, net)}
		result.ID = uuid.New()
		result.CreatedAt = s.now()
		if !r.replay(ctx, append(r.Entries, result), result.CreatedAt) {
			if err := ctx.Err(); err != nil {
				return err
			}
			return ErrConflict
		}
		saved := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&result)
		if saved.Error != nil {
			return saved.Error
		}
		if saved.RowsAffected != 1 {
			return ErrConflict
		}
		return audit(tx, &result)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, gorm.ErrRecordNotFound
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}
