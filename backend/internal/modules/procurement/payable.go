package procurement

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
)

const (
	payableConfirm = "confirm"
	payablePayment = "payment"
	payableReverse = "reverse"
	statementLimit = 500
)

var (
	ErrPayableConflict = errors.New("purchase payable facts changed or entry not allowed")
	errStatementLimit  = errors.New("supplier statement exceeds review limit")
	referencePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,63}$`)
	keyPattern         = regexp.MustCompile(`^[a-zA-Z0-9:_-]{8,128}$`)
	versionPattern     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// PayableEntry attests to an external fact; it never initiates a transfer.
// Every correction is a new event. Money travels as canonical minor-unit strings.
type PayableEntry struct {
	model.HardDeleteBase
	TenantID        int64      `gorm:"not null;uniqueIndex:ux_payable_sequence;uniqueIndex:ux_payable_key;uniqueIndex:ux_payable_reference" json:"-"`
	PurchaseOrderID uuid.UUID  `gorm:"type:char(36);not null;uniqueIndex:ux_payable_sequence" json:"purchaseOrderId"`
	Sequence        int        `gorm:"not null;uniqueIndex:ux_payable_sequence" json:"sequence"`
	SupplierID      uuid.UUID  `gorm:"type:char(36);not null" json:"-"`
	Currency        string     `gorm:"size:3;not null" json:"currency"`
	Kind            string     `gorm:"size:12;not null" json:"kind"`
	AmountMinor     int64      `gorm:"not null" json:"amountMinor,string"`
	DueDate         string     `gorm:"size:10" json:"dueDate,omitempty"`
	Reference       string     `gorm:"size:64;not null;uniqueIndex:ux_payable_reference" json:"reference"`
	Reverses        *uuid.UUID `gorm:"type:char(36)" json:"reverses,omitempty"`
	ActorID         uuid.UUID  `gorm:"type:char(36);not null" json:"actorId"`
	IdempotencyKey  string     `gorm:"size:128;not null;uniqueIndex:ux_payable_key" json:"-"`
	RequestHash     string     `gorm:"size:64;not null" json:"-"`
	ExpectedVersion string     `gorm:"size:64;not null" json:"-"`
	BasisHash       string     `gorm:"size:64;not null" json:"-"`
	ReturnedMinor   int64      `gorm:"not null" json:"returnedMinor,string"`
	OccurredOn      string     `gorm:"size:10" json:"occurredOn,omitempty"`
}

func (PayableEntry) TableName() string { return "purchase_payable_entries" }

type PayableCommand struct {
	Kind            string     `json:"kind"`
	AmountMinor     string     `json:"amountMinor"`
	Currency        string     `json:"currency"`
	DueDate         string     `json:"dueDate"`
	Reference       string     `json:"reference"`
	Reverses        *uuid.UUID `json:"reverses"`
	ExpectedVersion string     `json:"expectedVersion"`
	IdempotencyKey  string     `json:"idempotencyKey"`
	OccurredOn      string     `json:"occurredOn,omitempty"`
}

type PayableSource struct {
	ID     uuid.UUID `json:"id"`
	Number string    `json:"number"`
	Amount int64     `json:"amountMinor,string"`
	At     time.Time `json:"at"`
}

type Payable struct {
	PurchaseOrderID uuid.UUID       `json:"purchaseOrderId"`
	PurchaseOrderNo string          `json:"purchaseOrderNo"`
	SupplierID      uuid.UUID       `json:"supplierId"`
	Currency        string          `json:"currency"`
	Status          string          `json:"status"`
	Version         string          `json:"version,omitempty"`
	Received        *int64          `json:"receivedMinor,string"`
	Returned        *int64          `json:"returnedMinor,string"`
	Paid            *int64          `json:"paidMinor,string"`
	Outstanding     *int64          `json:"outstandingMinor,string"`
	Credit          *int64          `json:"creditMinor,string"`
	DueDate         string          `json:"dueDate,omitempty"`
	AgeDays         int             `json:"ageDays"`
	OverdueDays     int             `json:"overdueDays"`
	Receipts        []PayableSource `json:"receipts,omitempty"`
	Returns         []PayableSource `json:"returns,omitempty"`
	Entries         []PayableEntry  `json:"entries,omitempty"`
	ReversibleID    *uuid.UUID      `json:"reversibleId,omitempty"`
	basis           string
	active          []*PayableEntry // References into the validated immutable ledger.
}

func payableHash(values ...any) string {
	data, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// Recount physical receipts and completed returns by immutable receipt line.
// No catalog prices, ordered-but-unreceived units, or draft reservations.
func payableSources(po *PurchaseOrder, receipts []GoodsReceipt, returns []PurchaseReturn, now time.Time) (Payable, bool) {
	row := Payable{PurchaseOrderID: po.ID, PurchaseOrderNo: po.PurchaseOrderNo, SupplierID: po.SupplierID, Currency: po.Currency, Status: "unconfirmed"}
	progress := receiptProgress(po, now)
	if progress == nil || progress.Received == 0 || (po.Status != StatusReceived && po.Status != StatusClosed) || po.SupplierID == uuid.Nil || po.WarehouseID == uuid.Nil {
		return row, false
	}
	facts := orderFacts{received: map[uuid.UUID]int{}}
	lines := map[uuid.UUID]PurchaseOrderItem{}
	for _, line := range po.Items {
		if _, duplicate := lines[line.ID]; duplicate {
			return row, false
		}
		if line.ID == uuid.Nil || line.ProductSKUID == uuid.Nil || line.TenantID != po.TenantID || line.PurchaseOrderID != po.ID {
			return row, false
		}
		lines[line.ID] = line
	}
	type receiptLine struct {
		item GoodsReceiptItem
		at   time.Time
		left int
	}
	available := map[uuid.UUID]*receiptLine{}
	seenReceipts := map[uuid.UUID]bool{}
	seenReturns := map[uuid.UUID]bool{}
	seenReturnItems := map[uuid.UUID]bool{}
	for _, r := range receipts {
		if seenReceipts[r.ID] || r.ID == uuid.Nil || r.TenantID != po.TenantID || r.PurchaseOrderID != po.ID || r.WarehouseID != po.WarehouseID || len(r.Items) == 0 || r.ReceivedAt.IsZero() {
			return row, false
		}
		seenReceipts[r.ID] = true
		if facts.firstReceipt.IsZero() || r.ReceivedAt.Before(facts.firstReceipt) {
			facts.firstReceipt = r.ReceivedAt
		}
		if facts.lastReceipt.Before(r.ReceivedAt) {
			facts.lastReceipt = r.ReceivedAt
		}
		for _, i := range r.Items {
			line, ok := lines[i.PurchaseOrderItemID]
			if !ok || i.ID == uuid.Nil || i.TenantID != po.TenantID || i.GoodsReceiptID != r.ID || i.ProductSKUID != line.ProductSKUID || i.Quantity <= 0 || i.Quantity > line.Quantity-facts.received[line.ID] || available[i.ID] != nil {
				return row, false
			}
			facts.received[line.ID] += i.Quantity
			available[i.ID] = &receiptLine{i, r.ReceivedAt, i.Quantity}
		}
	}
	// Validates line extensions and total without overflowing int64. Subsequent
	// non-negative receipt and return sums are bounded by that original total.
	if facts.issue(po, po.Currency, progress, now) != "" {
		return row, false
	}
	var received, returned int64
	for _, r := range receipts {
		src := PayableSource{ID: r.ID, Number: r.ReceiptNo, At: r.ReceivedAt.UTC()}
		for _, i := range r.Items {
			src.Amount += int64(i.Quantity) * lines[i.PurchaseOrderItemID].UnitCostMinor
		}
		received += src.Amount
		row.Receipts = append(row.Receipts, src)
	}
	for _, r := range returns {
		if r.Status != ReturnStatusCompleted {
			continue
		}
		if seenReturns[r.ID] || r.ID == uuid.Nil || r.TenantID != po.TenantID || r.PurchaseOrderID != po.ID || r.SupplierID != po.SupplierID || r.WarehouseID != po.WarehouseID || r.CompletedAt == nil || r.CompletedAt.After(now) || len(r.Items) == 0 {
			return row, false
		}
		seenReturns[r.ID] = true
		src := PayableSource{ID: r.ID, Number: r.ReturnNo, At: r.CompletedAt.UTC()}
		for _, i := range r.Items {
			orig := available[i.GoodsReceiptItemID]
			if i.ID == uuid.Nil || seenReturnItems[i.ID] || orig == nil || i.TenantID != po.TenantID || i.PurchaseReturnID != r.ID || orig.item.PurchaseOrderItemID != i.PurchaseOrderItemID || orig.item.ProductSKUID != i.ProductSKUID || r.CompletedAt.Before(orig.at) || i.Quantity <= 0 || i.Quantity > orig.left {
				return row, false
			}
			seenReturnItems[i.ID] = true
			orig.left -= i.Quantity
			src.Amount += int64(i.Quantity) * lines[i.PurchaseOrderItemID].UnitCostMinor
		}
		returned += src.Amount
		row.Returns = append(row.Returns, src)
	}
	row.Received, row.Returned = &received, &returned
	// Use only immutable, normalized facts; presentation fields and host timezones
	// must not change the identity of an existing payable.
	type lineBasis struct {
		ID, SKU           uuid.UUID
		Ordered, Received int
		Price             int64
	}
	basis := make([]lineBasis, 0, len(po.Items))
	for _, l := range po.Items {
		basis = append(basis, lineBasis{l.ID, l.ProductSKUID, l.Quantity, l.ReceivedQuantity, l.UnitCostMinor})
	}
	row.basis = payableHash("purchase_receipt_v1", po.TenantID, po.ID, po.PurchaseOrderNo, po.SupplierID, po.WarehouseID, po.Currency, po.Revision, basis, row.Receipts)
	return row, row.basis != ""
}

// The stored command remains checkable even after a later supplier return.
func (e PayableEntry) validCommand() bool {
	cmd := PayableCommand{Kind: e.Kind, Currency: e.Currency, AmountMinor: strconv.FormatInt(e.AmountMinor, 10),
		OccurredOn: e.OccurredOn, DueDate: e.DueDate, Reference: e.Reference, Reverses: e.Reverses, IdempotencyKey: e.IdempotencyKey, ExpectedVersion: e.ExpectedVersion}
	if _, err := cmd.amount(); err != nil || !cashplan.ValidOccurrence(e.OccurredOn, e.Kind == payablePayment, e.CreatedAt) {
		return false
	}
	return e.RequestHash != "" && e.RequestHash == payableHash(e.TenantID, e.PurchaseOrderID, e.ActorID, cmd)
}

func validDate(value string) bool {
	d, err := time.Parse(time.DateOnly, value)
	return err == nil && d.Year() >= 1900
}

// An opening carries the explicitly confirmed amount already paid, including
// a possible zero. Undo in reverse order so an opening can never orphan payments.
func (row *Payable) replay(ctx context.Context, entries []PayableEntry, now time.Time) bool {
	var active []*PayableEntry
	var paid, previousReturns int64
	seenIDs := make(map[uuid.UUID]bool, len(entries))
	seenRefs := make(map[string]bool, len(entries))
	seenKeys := make(map[string]bool, len(entries))
	for i := range entries {
		if ctx.Err() != nil {
			return false
		}
		e := &entries[i]
		if e.CreatedAt.IsZero() || e.CreatedAt.After(now) || e.ID == uuid.Nil || e.ActorID == uuid.Nil || e.Sequence != i+1 || !e.validCommand() ||
			e.PurchaseOrderID != row.PurchaseOrderID || e.SupplierID != row.SupplierID || e.Currency != row.Currency ||
			e.BasisHash != row.basis || e.ReturnedMinor < previousReturns || e.ReturnedMinor > *row.Returned {
			return false
		}
		previousReturns = e.ReturnedMinor
		if seenIDs[e.ID] || seenRefs[e.Reference] || seenKeys[e.IdempotencyKey] {
			return false
		}
		seenIDs[e.ID], seenRefs[e.Reference], seenKeys[e.IdempotencyKey] = true, true, true
		switch e.Kind {
		case payableConfirm:
			if len(active) != 0 || e.AmountMinor > *row.Received || e.Reverses != nil || !validDate(e.DueDate) {
				return false
			}
			active = append(active, e)
			paid = e.AmountMinor
		case payablePayment:
			if len(active) == 0 || e.AmountMinor == 0 || e.AmountMinor > *row.Received-e.ReturnedMinor-paid || e.Reverses != nil || e.DueDate != "" {
				return false
			}
			active = append(active, e)
			paid += e.AmountMinor
		case payableReverse:
			if len(active) == 0 || e.Reverses == nil || *e.Reverses != active[len(active)-1].ID || e.AmountMinor != active[len(active)-1].AmountMinor || e.DueDate != "" {
				return false
			}
			active = active[:len(active)-1]
			paid -= e.AmountMinor
		default:
			return false
		}
	}
	row.active = active
	row.Entries = entries
	row.Version = payableHash(row.basis, row.Returns, entries)
	if row.Version == "" {
		return false
	}
	if len(active) == 0 {
		row.Status = "unconfirmed"
		row.Paid, row.Outstanding, row.Credit, row.ReversibleID = nil, nil, nil, nil
		row.DueDate, row.AgeDays, row.OverdueDays = "", 0, 0
		return true
	}
	row.DueDate = active[0].DueDate
	row.ReversibleID = &active[len(active)-1].ID
	balance := *row.Received - *row.Returned - paid
	debit, credit := max(balance, int64(0)), max(-balance, int64(0))
	row.Paid, row.Outstanding, row.Credit = &paid, &debit, &credit
	row.AgeDays, row.OverdueDays = 0, 0
	row.Status = "settled"
	if credit > 0 {
		row.Status = "credit"
	}
	if debit > 0 {
		row.Status = "open"
		due, _ := time.Parse(time.DateOnly, row.DueDate)
		today := now.UTC().Truncate(24 * time.Hour)
		row.OverdueDays = max(0, int(today.Sub(due)/(24*time.Hour)))
		row.AgeDays = int(today.Sub(row.Receipts[len(row.Receipts)-1].At.Truncate(24*time.Hour)) / (24 * time.Hour))
		if row.OverdueDays > 0 {
			row.Status = "overdue"
		} else if due.Equal(today) {
			row.Status = "due_today"
		}
	}
	return true
}

func (in PayableCommand) amount() (int64, error) {
	amount, err := strconv.ParseInt(in.AmountMinor, 10, 64)
	if err != nil || amount < 0 || strconv.FormatInt(amount, 10) != in.AmountMinor || !keyPattern.MatchString(in.IdempotencyKey) || !referencePattern.MatchString(in.Reference) || !versionPattern.MatchString(in.ExpectedVersion) || len(in.Currency) != 3 {
		return 0, ErrInvalidInput
	}
	switch in.Kind {
	case payableConfirm:
		if !validDate(in.DueDate) || in.Reverses != nil {
			return 0, ErrInvalidInput
		}
	case payablePayment:
		if amount == 0 || in.DueDate != "" || in.Reverses != nil {
			return 0, ErrInvalidInput
		}
	case payableReverse:
		if in.Reverses == nil || *in.Reverses == uuid.Nil || in.DueDate != "" {
			return 0, ErrInvalidInput
		}
	default:
		return 0, ErrInvalidInput
	}
	return amount, nil
}
