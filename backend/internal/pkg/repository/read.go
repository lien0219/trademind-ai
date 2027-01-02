package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ReadSnapshot keeps a total, its page and enrichment on one snapshot.
// Existing transactions retain their own isolation and ownership.
func ReadSnapshot[T any](ctx context.Context, db *gorm.DB, read func(*gorm.DB) (T, error)) (T, error) {
	var result T
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if db == nil {
		return result, errors.New("missing read database")
	}
	if _, ok := db.Statement.ConnPool.(gorm.TxCommitter); ok {
		return read(db.WithContext(ctx))
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = read(tx)
		if err != nil {
			return err
		}
		return ctx.Err()
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// UUIDSet is a bound operand for IN ?. Keep small lookups simple and
// large ACLs at one parameter per occurrence, even in a UNION.
func UUIDSet(db *gorm.DB, ids []uuid.UUID) any {
	if len(ids) <= 512 {
		return ids
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		db.AddError(err)
		return []uuid.UUID{}
	}
	if db.Dialector.Name() == "postgres" {
		return gorm.Expr("(SELECT jsonb_array_elements_text(CAST(? AS jsonb)))", string(raw))
	}
	return gorm.Expr("(SELECT value FROM json_each(?))", string(raw))
}

// ReadTime handles SQL expressions such as MAX and COALESCE. PostgreSQL
// returns time.Time, SQLite may lose the declared datetime type.
type ReadTime time.Time

func (t *ReadTime) Scan(value any) error {
	switch v := value.(type) {
	case time.Time:
		*t = ReadTime(v)
		return nil
	case []byte:
		return t.Scan(string(v))
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999"} {
			if at, err := time.Parse(layout, v); err == nil {
				*t = ReadTime(at)
				return nil
			}
		}
	}
	return errors.New("invalid read timestamp")
}
func (ReadTime) GormDataType() string { return "time" }
