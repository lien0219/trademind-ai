package cashflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const rule = "enterprise_due_v1"

type Snapshot struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID       int64     `gorm:"not null;uniqueIndex:ux_cash_snapshot_key;index:idx_cash_snapshot_time,priority:1" json:"-"`
	CreatedBy      uuid.UUID `gorm:"type:uuid;not null" json:"createdBy"`
	CreatedAt      time.Time `gorm:"not null;index:idx_cash_snapshot_time,priority:2" json:"createdAt"`
	Currency       string    `gorm:"size:3;not null" json:"currency"`
	Start          string    `gorm:"size:10;not null" json:"start"`
	End            string    `gorm:"size:10;not null" json:"end"`
	Rule           string    `gorm:"size:32;not null" json:"rule"`
	IdempotencyKey uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:ux_cash_snapshot_key" json:"-"`
	Content        []byte    `gorm:"not null" json:"-"`
	Digest         string    `gorm:"size:64;not null" json:"-"`
}

func (Snapshot) TableName() string            { return "cash_forecast_snapshots" }
func (*Snapshot) BeforeUpdate(*gorm.DB) error { return errConflict }
func (*Snapshot) BeforeDelete(*gorm.DB) error { return errConflict }

type SaveRequest struct {
	Currency       string    `json:"currency"`
	Days           int       `json:"days"`
	IdempotencyKey uuid.UUID `json:"idempotencyKey"`
}
type Source struct {
	Detail
	Expected   string `json:"expected,omitempty"`
	Actual     string `json:"actual,omitempty"`
	Changed    bool   `json:"changed,omitempty"`
	Added      bool   `json:"added,omitempty"`
	Adjustment bool   `json:"adjustment,omitempty"`
	Reversed   bool   `json:"reversed,omitempty"`
	StillOpen  string `json:"stillOpen,omitempty"`
	Early      int    `json:"early,omitempty"`
	Delayed    int    `json:"delayed,omitempty"`
}
type frozen struct {
	Sources                      []Source
	Versions                     []string
	Reversals                    []int
	Expected                     Amounts
	Gap                          string
	Blocked, Review, Unconfirmed int
}
type Comparison struct {
	Snapshot
	Expected    Amounts  `json:"expected"`
	Gap         string   `json:"gap"`
	Actual      *Amounts `json:"actual,omitempty"`
	ActualGap   string   `json:"actualGap,omitempty"`
	Delta       *Amounts `json:"delta,omitempty"`
	Status      string   `json:"status"`
	Blocked     int      `json:"blocked"`
	Review      int      `json:"review"`
	Unconfirmed int      `json:"unconfirmed"`
	Sources     []Source `json:"sources"`
	Total       int      `json:"total"`
}

func (a Scope) enterprise() bool {
	return a.Tenant > 0 && a.Incoming && a.Outgoing && a.Stores == nil && a.Suppliers && a.Warehouses
}
func gap(net string) string {
	if integer(net).Sign() < 0 {
		return sub("0", net)
	}
	return "0"
}
func (s Snapshot) digest() string {
	s.CreatedAt = s.CreatedAt.UTC()
	header, _ := json.Marshal([]any{s.TenantID, s, s.IdempotencyKey})
	sum := sha256.New()
	sum.Write(header)
	sum.Write(s.Content)
	return hex.EncodeToString(sum.Sum(nil))
}
func (s Snapshot) decode() (frozen, error) {
	var f frozen
	if s.Rule != rule || len(s.Content) > 8<<20 || s.digest() != s.Digest || json.Unmarshal(s.Content, &f) != nil || len(f.Sources) != len(f.Versions) || len(f.Sources) != len(f.Reversals) {
		return f, errConflict
	}
	return f, nil
}
func reverseCount(d cashplan.Document) int {
	n := 0
	for _, e := range d.Movements {
		if e.Reversal != "" {
			n++
		}
	}
	return n
}
func freeze(s *Snapshot, docs []cashplan.Document) error {
	f := frozen{Expected: Amounts{In: "0", Out: "0"}}
	for _, d := range docs {
		src := Source{Detail: describe(d)}
		switch d.State {
		case "review":
			f.Review++
		case "blocked":
			f.Blocked++
		case "unconfirmed":
			f.Unconfirmed++
		default:
			src.Expected = "0"
			if d.Due >= s.Start && d.Due <= s.End {
				src.Expected = src.Open
				if d.Direction == "in" {
					add(&f.Expected.In, src.Open)
				} else {
					add(&f.Expected.Out, src.Open)
				}
			}
		}
		f.Sources = append(f.Sources, src)
		f.Versions = append(f.Versions, d.Version)
		f.Reversals = append(f.Reversals, reverseCount(d))
	}
	if len(docs) == f.Review+f.Blocked+f.Unconfirmed {
		return errInvalid
	}
	f.Expected.Net = sub(f.Expected.In, f.Expected.Out)
	f.Gap = gap(f.Expected.Net)
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return cashplan.ErrLimit
	}
	s.Content = data
	s.Digest = s.digest()
	return nil
}

type Audit func(*gorm.DB, Snapshot) error

func (s *Service) Save(ctx context.Context, a Scope, in SaveRequest, audit Audit) (Snapshot, error) {
	var row Snapshot
	if !a.enterprise() || !a.Save || a.Actor == uuid.Nil || audit == nil {
		return row, errForbidden
	}
	if in.IdempotencyKey == uuid.Nil || !currencyPattern.MatchString(in.Currency) || (in.Days != 7 && in.Days != 30) {
		return row, errInvalid
	}
	err := s.transaction(ctx, true, func(ctx context.Context, tx *gorm.DB, now time.Time) error {
		found := tx.Where("tenant_id=? AND idempotency_key=?", a.Tenant, in.IdempotencyKey).Limit(1).Find(&row)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected > 0 {
			if row.CreatedBy != a.Actor || row.Currency != in.Currency || days(row.End, row.Start)+1 != in.Days {
				return errConflict
			}
			_, err := row.decode()
			return err
		}
		docs, err := s.read(ctx, tx, a, Query{Currency: in.Currency}, now)
		if err != nil {
			return err
		}
		row = Snapshot{ID: uuid.New(), TenantID: a.Tenant, CreatedAt: now, CreatedBy: a.Actor, IdempotencyKey: in.IdempotencyKey, Currency: in.Currency, Rule: rule, Start: now.AddDate(0, 0, 1).Format(time.DateOnly), End: now.AddDate(0, 0, in.Days).Format(time.DateOnly)}
		if err = freeze(&row, docs); err != nil {
			return err
		}
		saved := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if saved.Error != nil {
			return saved.Error
		}
		if saved.RowsAffected != 1 {
			return errConflict
		}
		return audit(tx, row)
	})
	return row, err
}

func (s *Service) History(ctx context.Context, a Scope, page int) ([]Snapshot, error) {
	if page < 1 || page > 1000000 {
		return nil, errInvalid
	}
	if !a.enterprise() {
		return nil, errForbidden
	}
	rows := []Snapshot{}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := s.DB.WithContext(ctx).Omit("Content", "Digest", "IdempotencyKey").Where("tenant_id=?", a.Tenant).Order("created_at DESC,id DESC").Offset((page - 1) * 20).Limit(20).Find(&rows).Error
	return rows, err
}

func (s *Service) Compare(ctx context.Context, a Scope, id uuid.UUID, page int) (*Comparison, error) {
	if page < 1 || page > 1000000 || id == uuid.Nil {
		return nil, errInvalid
	}
	if !a.enterprise() {
		return nil, errForbidden
	}
	var result *Comparison
	err := s.transaction(ctx, false, func(ctx context.Context, tx *gorm.DB, now time.Time) error {
		var row Snapshot
		if err := tx.Where("tenant_id=? AND id=?", a.Tenant, id).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errForbidden
			}
			return err
		}
		f, err := row.decode()
		if err != nil {
			return err
		}
		docs, err := s.read(ctx, tx, a, Query{Currency: row.Currency}, now)
		if err != nil {
			return err
		}
		result = compare(row, f, docs, now, page)
		return nil
	})
	return result, err
}
