package procurement

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/supplier"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type StatementTotal struct {
	Currency    string `json:"currency"`
	Count       int    `json:"count"`
	Outstanding string `json:"outstandingMinor"`
	Overdue     string `json:"overdueMinor"`
	Credit      string `json:"creditMinor"`
}

type SupplierStatement struct {
	SupplierID  uuid.UUID        `json:"supplierId"`
	AsOf        time.Time        `json:"asOf"`
	Orders      []Payable        `json:"orders"`
	Currencies  []StatementTotal `json:"currencies"`
	Unconfirmed int              `json:"unconfirmed"`
	Blocked     int              `json:"blocked"`
}

func (out *SupplierStatement) summarize() {
	type total struct {
		count                  int
		debit, overdue, credit big.Int
	}
	totals := map[string]*total{}
	for i := range out.Orders {
		row := &out.Orders[i]
		// Detailed evidence is available only on the corresponding order.
		row.Entries, row.Returns, row.Receipts, row.active = nil, nil, nil, nil
		row.Version, row.ReversibleID = "", nil
		if row.Status == "blocked" {
			out.Blocked++
			continue
		}
		if row.Status == "unconfirmed" {
			out.Unconfirmed++
			continue
		}
		sum := totals[row.Currency]
		if sum == nil {
			sum = &total{}
			totals[row.Currency] = sum
		}
		sum.count++
		sum.debit.Add(&sum.debit, big.NewInt(*row.Outstanding))
		sum.credit.Add(&sum.credit, big.NewInt(*row.Credit))
		if row.OverdueDays > 0 {
			sum.overdue.Add(&sum.overdue, big.NewInt(*row.Outstanding))
		}
	}
	for currency, sum := range totals {
		out.Currencies = append(out.Currencies, StatementTotal{Currency: currency, Count: sum.count, Outstanding: sum.debit.String(), Overdue: sum.overdue.String(), Credit: sum.credit.String()})
	}
	sort.Slice(out.Currencies, func(i, j int) bool { return out.Currencies[i].Currency < out.Currencies[j].Currency })
	sort.SliceStable(out.Orders, func(i, j int) bool { return out.Orders[i].OverdueDays > out.Orders[j].OverdueDays })
}

// For a write the caller holds the order lock (also used for new returns).
// Lock existing returns, including drafts, before checking completion facts.
func readPayables(tx *gorm.DB, tenantID int64, orders []PurchaseOrder, writing bool, now time.Time) ([]Payable, error) {
	result := make([]Payable, 0, len(orders))
	if len(orders) == 0 {
		return result, nil
	}
	ids := make([]uuid.UUID, 0, len(orders))
	for _, o := range orders {
		ids = append(ids, o.ID)
	}
	base := func() *gorm.DB { return tx.Where("tenant_id = ? AND purchase_order_id IN ?", tenantID, ids) }
	var receipts []GoodsReceipt
	if err := base().Preload("Items", "tenant_id = ?", tenantID).Order("received_at, id").Find(&receipts).Error; err != nil {
		return nil, err
	}
	var returns []PurchaseReturn
	q := base()
	if writing {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	} else {
		q = q.Where("status = ?", ReturnStatusCompleted)
	}
	if err := q.Preload("Items", "tenant_id = ?", tenantID).Order("id").Find(&returns).Error; err != nil {
		return nil, err
	}
	var entries []PayableEntry
	entryQuery := base()
	if len(ids) > 1 {
		entryQuery = entryQuery.Order("purchase_order_id")
	}
	if err := entryQuery.Order("sequence").Find(&entries).Error; err != nil {
		return nil, err
	}
	goods := map[uuid.UUID][]GoodsReceipt{}
	credits := map[uuid.UUID][]PurchaseReturn{}
	ledger := groupPayableEntryRows(entries)
	for _, r := range receipts {
		goods[r.PurchaseOrderID] = append(goods[r.PurchaseOrderID], r)
	}
	for _, r := range returns {
		credits[r.PurchaseOrderID] = append(credits[r.PurchaseOrderID], r)
	}
	ctx := tx.Statement.Context
	for i := range orders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		po := &orders[i]
		sort.Slice(po.Items, func(i, j int) bool { return bytes.Compare(po.Items[i].ID[:], po.Items[j].ID[:]) < 0 })
		row, ok := payableSources(po, goods[po.ID], credits[po.ID], now)
		if !ok || !row.replay(ctx, ledger[po.ID], now) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			row = Payable{PurchaseOrderID: po.ID, PurchaseOrderNo: po.PurchaseOrderNo, SupplierID: po.SupplierID, Currency: po.Currency, Status: "blocked"}
		}
		result = append(result, row)
	}
	return result, nil
}

// Rows are ordered by purchase_order_id, sequence. Cap each slice at
// its own boundary so appending cannot overwrite the next ledger.
func groupPayableEntryRows(entries []PayableEntry) map[uuid.UUID][]PayableEntry {
	ledger := make(map[uuid.UUID][]PayableEntry)
	start := 0
	for i := range entries {
		e := &entries[i]
		e.CreatedAt, e.UpdatedAt = e.CreatedAt.UTC(), e.UpdatedAt.UTC()
		if i+1 == len(entries) || entries[i+1].PurchaseOrderID != e.PurchaseOrderID {
			ledger[e.PurchaseOrderID] = entries[start : i+1 : i+1]
			start = i + 1
		}
	}
	return ledger
}

func (s *Service) SupplierStatement(ctx context.Context, tenantID int64, id uuid.UUID) (*SupplierStatement, error) {
	if tenantID <= 0 || id == uuid.Nil {
		return nil, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out := &SupplierStatement{SupplierID: id, AsOf: time.Now().UTC(), Currencies: []StatementTotal{}}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&supplier.Supplier{}).Where("tenant_id = ? AND id = ?", tenantID, id).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return errSupplierAbsent
		}
		var orders []PurchaseOrder
		if err := tx.Where("tenant_id = ? AND supplier_id = ? AND status IN ?", tenantID, id, []string{StatusReceived, StatusClosed}).Order("created_at DESC, id DESC").Limit(statementLimit+1).Preload("Items", "tenant_id = ?", tenantID).Find(&orders).Error; err != nil {
			return err
		}
		if len(orders) > statementLimit {
			return errStatementLimit
		}
		var err error
		out.Orders, err = readPayables(tx, tenantID, orders, false, out.AsOf)
		if err != nil {
			return err
		}
		out.summarize()
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func payableOrder(tx *gorm.DB, tenantID int64, id uuid.UUID, lock bool) (*PurchaseOrder, error) {
	q := tx.Where("tenant_id = ? AND id = ?", tenantID, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var po PurchaseOrder
	err := q.Preload("Items", "tenant_id = ?", tenantID).First(&po).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPurchaseOrderAbsent
	}
	if err != nil {
		return nil, err
	}
	// Inactive vendors remain part of history, but a missing tenant binding
	// cannot authorize a new financial record.
	var count int64
	if err := tx.Model(&supplier.Supplier{}).Where("tenant_id = ? AND id = ?", tenantID, po.SupplierID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, ErrPurchaseOrderAbsent
	}
	return &po, nil
}

func (s *Service) Payable(ctx context.Context, tenantID int64, id uuid.UUID) (*Payable, error) {
	if tenantID <= 0 || id == uuid.Nil {
		return nil, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out *Payable
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		po, err := payableOrder(tx, tenantID, id, false)
		if err != nil {
			return err
		}
		rows, err := readPayables(tx, tenantID, []PurchaseOrder{*po}, false, time.Now().UTC())
		if err != nil {
			return err
		}
		out = &rows[0]
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type PayableAudit func(*gorm.DB, *PayableEntry) error

func (s *Service) RecordPayable(ctx context.Context, tenantID int64, id, actor uuid.UUID, in PayableCommand, audit PayableAudit) (*PayableEntry, error) {
	if tenantID <= 0 || id == uuid.Nil || actor == uuid.Nil || audit == nil {
		return nil, ErrInvalidInput
	}
	if !cashplan.ValidOccurrence(in.OccurredOn, in.Kind == "payment", time.Now().UTC()) {
		return nil, ErrInvalidInput
	}
	amount, err := in.amount()
	if err != nil {
		return nil, err
	}
	in.Reference = strings.ToUpper(in.Reference)
	hash := payableHash(tenantID, id, actor, in)
	if hash == "" {
		return nil, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out PayableEntry
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		po, err := payableOrder(tx, tenantID, id, true)
		if err != nil {
			return err
		}
		var prior PayableEntry
		result := tx.Select("id", "purchase_order_id", "sequence").Where("tenant_id = ? AND idempotency_key = ?", tenantID, in.IdempotencyKey).Limit(1).Find(&prior)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected > 0 {
			if prior.ID == uuid.Nil || prior.Sequence < 1 || prior.PurchaseOrderID != id {
				return ErrIdempotencyConflict
			}
			// Reuse the balance reader's historical validation, including
			// the immutable receipt basis, sequence and cumulative returns.
			rows, err := readPayables(tx, tenantID, []PurchaseOrder{*po}, true, time.Now().UTC())
			if err != nil {
				return err
			}
			if len(rows) != 1 || prior.Sequence > len(rows[0].Entries) || rows[0].Entries[prior.Sequence-1].ID != prior.ID {
				return ErrIdempotencyConflict
			}
			// Return only the immutable entry verified by full ledger replay.
			out = rows[0].Entries[prior.Sequence-1]
			if out.ActorID != actor || out.IdempotencyKey != in.IdempotencyKey || out.RequestHash != hash {
				return ErrIdempotencyConflict
			}
			return nil
		}
		now := time.Now().UTC()
		rows, err := readPayables(tx, tenantID, []PurchaseOrder{*po}, true, now)
		if err != nil {
			return err
		}
		row := rows[0]
		if row.Status == "blocked" || row.Version != in.ExpectedVersion || row.Currency != in.Currency {
			return ErrPayableConflict
		}
		out = PayableEntry{
			TenantID: tenantID, PurchaseOrderID: id, SupplierID: po.SupplierID, Currency: row.Currency,
			Sequence: len(row.Entries) + 1, Kind: in.Kind, AmountMinor: amount, OccurredOn: in.OccurredOn, DueDate: in.DueDate,
			Reference: in.Reference, Reverses: in.Reverses, ActorID: actor, IdempotencyKey: in.IdempotencyKey,
			RequestHash: hash, ExpectedVersion: in.ExpectedVersion, BasisHash: row.basis, ReturnedMinor: *row.Returned,
		}
		out.ID = uuid.New()
		out.CreatedAt = now
		if !row.replay(ctx, append(row.Entries, out), now) {
			if err := ctx.Err(); err != nil {
				return err
			}
			return ErrPayableConflict
		}
		created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&out)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected != 1 {
			return ErrPayableConflict
		}
		return audit(tx, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
