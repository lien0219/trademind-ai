package settlement

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
)

// ReceiptEntry records an operator's evidence, not a bank instruction.
// Review supersedes only the opening and terms; later receipts remain intact.
type ReceiptEntry struct {
	model.HardDeleteBase
	TenantID         int64      `gorm:"not null;uniqueIndex:ux_receipt_seq;uniqueIndex:ux_receipt_command;uniqueIndex:ux_receipt_reference" json:"-"`
	ShopID           uuid.UUID  `gorm:"type:char(36);not null;index" json:"-"`
	ReconciliationID uuid.UUID  `gorm:"type:char(36);not null;uniqueIndex:ux_receipt_seq" json:"reconciliationId"`
	OrderID          uuid.UUID  `gorm:"type:char(36);not null" json:"-"`
	Sequence         int        `gorm:"not null;uniqueIndex:ux_receipt_seq" json:"sequence"`
	ActorID          uuid.UUID  `gorm:"type:char(36);not null" json:"actorId"`
	Kind             string     `gorm:"size:12;not null" json:"kind"`
	AmountMinor      int64      `gorm:"not null" json:"amountMinor,string"`
	Currency         string     `gorm:"size:3;not null" json:"currency"`
	Reference        string     `gorm:"size:64;not null;uniqueIndex:ux_receipt_reference" json:"reference"`
	DueDate          string     `gorm:"size:10" json:"dueDate,omitempty"`
	RefundTreatment  string     `gorm:"size:12" json:"refundTreatment,omitempty"`
	Reverses         *uuid.UUID `gorm:"type:char(36)" json:"reverses,omitempty"`
	Net              int64      `gorm:"not null" json:"netMinor,string"`
	Basis            string     `gorm:"size:64;not null" json:"-"`
	ExpectedVersion  string     `gorm:"size:64;not null" json:"-"`
	IdempotencyKey   string     `gorm:"size:128;not null;uniqueIndex:ux_receipt_command" json:"-"`
	CommandHash      string     `gorm:"size:64;not null" json:"-"`
	OccurredOn       string     `gorm:"size:10" json:"occurredOn,omitempty"`
}

func (ReceiptEntry) TableName() string { return "settlement_receipt_entries" }

type ReceiptCommand struct {
	Kind            string     `json:"kind"`
	ShopID          uuid.UUID  `json:"shopId"`
	AmountMinor     string     `json:"amountMinor"`
	Currency        string     `json:"currency"`
	Reference       string     `json:"reference"`
	DueDate         string     `json:"dueDate"`
	RefundTreatment string     `json:"refundTreatment"`
	Reverses        *uuid.UUID `json:"reverses"`
	ExpectedVersion string     `json:"expectedVersion"`
	IdempotencyKey  string     `json:"idempotencyKey"`
	OccurredOn      string     `json:"occurredOn,omitempty"`
}

type Receivable struct {
	ReconciliationRow
	State        string         `json:"state"`
	Version      string         `json:"version,omitempty"`
	Refund       *int64         `json:"refundMinor,string"`
	Net          *int64         `json:"netMinor,string"`
	Received     *int64         `json:"receivedMinor,string"`
	Outstanding  *int64         `json:"outstandingMinor,string"`
	Excess       *int64         `json:"excessMinor,string"`
	DueDate      string         `json:"dueDate,omitempty"`
	AgeDays      int            `json:"ageDays"`
	OverdueDays  int            `json:"overdueDays"`
	Entries      []ReceiptEntry `json:"entries,omitempty"`
	LastReceipt  *uuid.UUID     `json:"lastReceipt,omitempty"`
	Opening      *int64         `json:"openingMinor,string"`
	Installments *int64         `json:"installmentsMinor,string"`
	CanRecord    bool           `json:"canRecord"`
	basis        string
}

type ReceivableCounts struct {
	Unconfirmed int `json:"unconfirmed"`
	Review      int `json:"review"`
	Blocked     int `json:"blocked"`
	Overdue     int `json:"overdue"`
	DueToday    int `json:"dueToday"`
	Excess      int `json:"excess"`
}

type ReceivableReport struct {
	AsOf      time.Time        `json:"asOf"`
	Total     int              `json:"total"`
	Counts    ReceivableCounts `json:"counts"`
	AllStores bool             `json:"allStores"`
	Forecast  cashplan.Plan    `json:"forecast"`
	Rows      []Receivable     `json:"rows"`
}

func (out *ReceivableReport) add(row Receivable, summary bool) {
	switch row.State {
	case "unconfirmed":
		out.Counts.Unconfirmed++
	case "review":
		out.Counts.Review++
	case "blocked":
		out.Counts.Blocked++
	case "excess":
		out.Counts.Excess++
	case "overdue":
		out.Counts.Overdue++
	case "due_today":
		out.Counts.DueToday++
	}
	if row.Outstanding != nil {
		out.Forecast.Add(out.AsOf, row.Currency, row.DueDate, *row.Outstanding)
	}
	if !summary {
		out.Rows = append(out.Rows, row)
	}
}

var receiptReference = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,63}$`)
var receiptKey = regexp.MustCompile(`^[A-Za-z0-9:_-]{8,128}$`)
var receiptVersion = regexp.MustCompile(`^[a-f0-9]{64}$`)

func receiptDigest(values ...any) string {
	data, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return fileHash(data)
}

func (c ReceiptCommand) amount() (int64, error) {
	amount, err := strconv.ParseInt(c.AmountMinor, 10, 64)
	if err != nil || amount < 0 || !jsonSafeInteger(amount) || strconv.FormatInt(amount, 10) != c.AmountMinor || c.ShopID == uuid.Nil || !validCurrency(c.Currency) ||
		!receiptReference.MatchString(c.Reference) || !receiptKey.MatchString(c.IdempotencyKey) || !receiptVersion.MatchString(c.ExpectedVersion) {
		return 0, ErrInvalidInput
	}
	switch c.Kind {
	case "confirm", "review":
		date, err := time.Parse(time.DateOnly, c.DueDate)
		if err != nil || date.Year() < 1900 || c.Reverses != nil || (c.RefundTreatment != "none" && c.RefundTreatment != "included" && c.RefundTreatment != "deduct") {
			return 0, ErrInvalidInput
		}
	case "receipt", "reverse":
		if amount == 0 || c.DueDate != "" || c.RefundTreatment != "" || (c.Kind == "reverse") != (c.Reverses != nil) || (c.Reverses != nil && *c.Reverses == uuid.Nil) {
			return 0, ErrInvalidInput
		}
	default:
		return 0, ErrInvalidInput
	}
	return amount, nil
}

func (e ReceiptEntry) valid() bool {
	cmd := ReceiptCommand{Kind: e.Kind, ShopID: e.ShopID, AmountMinor: strconv.FormatInt(e.AmountMinor, 10), Currency: e.Currency, Reference: e.Reference,
		OccurredOn: e.OccurredOn, DueDate: e.DueDate, RefundTreatment: e.RefundTreatment, Reverses: e.Reverses, ExpectedVersion: e.ExpectedVersion, IdempotencyKey: e.IdempotencyKey}
	_, err := cmd.amount()
	return err == nil && cashplan.ValidOccurrence(e.OccurredOn, e.Kind == "receipt", e.CreatedAt) && e.ID != uuid.Nil && e.ActorID != uuid.Nil && receiptVersion.MatchString(e.Basis) && e.Net >= 0 && jsonSafeInteger(e.Net) &&
		e.CommandHash == receiptDigest(e.TenantID, e.ReconciliationID, e.ActorID, cmd, e.Basis, e.Net)
}

func (r *Receivable) net(treatment string) (int64, bool) {
	if r.Refund == nil || r.SettlementAmountMinor == nil || (*r.Refund == 0) != (treatment == "none") {
		return 0, false
	}
	value := *r.SettlementAmountMinor
	if treatment == "deduct" {
		value -= *r.Refund
	}
	return value, value >= 0 && jsonSafeInteger(value)
}

// Reconciliation alone is not proof of an unpaid invoice. A changed settlement
// or refund invalidates the confirmation until a new human review is posted.
func (r *Receivable) replay(ctx context.Context, entries []ReceiptEntry, now time.Time) bool {
	var terms *ReceiptEntry
	var payments []*ReceiptEntry
	var installments int64
	seenIDs := make(map[uuid.UUID]bool, len(entries))
	seenRefs := make(map[string]bool, len(entries))
	seenKeys := make(map[string]bool, len(entries))
	for i := range entries {
		if ctx.Err() != nil {
			return false
		}
		e := &entries[i]
		if !e.valid() || e.CreatedAt.IsZero() || e.CreatedAt.After(now) || e.Sequence != i+1 || e.ShopID != r.ShopID || e.ReconciliationID != r.ID || e.OrderID != *r.OrderID || e.Currency != r.Currency {
			return false
		}
		if seenIDs[e.ID] || seenRefs[e.Reference] || seenKeys[e.IdempotencyKey] {
			return false
		}
		seenIDs[e.ID], seenRefs[e.Reference], seenKeys[e.IdempotencyKey] = true, true, true
		switch e.Kind {
		case "confirm", "review":
			if (terms == nil) != (e.Kind == "confirm") || !jsonSafeInteger(installments+e.AmountMinor) {
				return false
			}
			terms = e
		case "receipt":
			if terms == nil || terms.Basis != e.Basis || terms.Net != e.Net || e.AmountMinor > terms.Net-terms.AmountMinor-installments {
				return false
			}
			payments = append(payments, e)
			installments += e.AmountMinor
		case "reverse":
			if terms == nil || terms.Basis != e.Basis || terms.Net != e.Net || len(payments) == 0 || payments[len(payments)-1].ID != *e.Reverses || payments[len(payments)-1].AmountMinor != e.AmountMinor {
				return false
			}
			payments = payments[:len(payments)-1]
			installments -= e.AmountMinor
		}
	}
	r.Entries = entries
	r.Version = receiptDigest(r.basis, entries)
	if r.Version == "" {
		return false
	}
	r.State = "unconfirmed"
	if terms == nil {
		return true
	}
	r.Opening, r.Installments = &terms.AmountMinor, &installments
	if len(payments) > 0 {
		r.LastReceipt = &payments[len(payments)-1].ID
	}
	if terms.Basis != r.basis {
		r.State = "review"
		return true
	}
	net, ok := r.net(terms.RefundTreatment)
	if !ok || net != terms.Net {
		return false
	}
	paid := terms.AmountMinor + installments
	r.Net, r.Received = &net, &paid
	r.Outstanding = int64Ptr(max(net-paid, 0))
	r.Excess = int64Ptr(max(paid-net, 0))
	r.DueDate = terms.DueDate
	r.State = "settled"
	if paid > net {
		r.State = "excess"
	}
	if net > paid {
		r.State = "pending"
		if paid > 0 {
			r.State = "partial"
		}
		day := now.UTC().Truncate(24 * time.Hour)
		due, _ := time.Parse(time.DateOnly, r.DueDate)
		r.AgeDays = int(day.Sub(r.FirstSettledAt.UTC().Truncate(24*time.Hour)) / (24 * time.Hour))
		r.OverdueDays = max(0, int(day.Sub(due)/(24*time.Hour)))
		if r.OverdueDays > 0 {
			r.State = "overdue"
		} else if due.Equal(day) {
			r.State = "due_today"
		}
	}
	return true
}
