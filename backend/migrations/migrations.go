// Package migrations applies embedded PostgreSQL files on the caller's locked session.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

//go:embed *.sql
var files embed.FS

//go:embed bootstrap/schema_migrations.sql
var historyDDL string

var filenamePattern = regexp.MustCompile(`^[0-9]{4}_[a-z][a-z0-9]*(_[a-z0-9]+)*\.sql$`)

type record struct {
	Version  int
	Filename string
	Checksum string
}

type migration struct {
	record
	body string
}

// Apply prepares previously unversioned databases and applies only pending files.
// The caller supplies the original bootstrap so the runner has no business dependencies.
func Apply(db *gorm.DB, bootstrap func(*gorm.DB) error) error {
	if db == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" || bootstrap == nil {
		return fmt.Errorf("migrations require PostgreSQL and a bootstrap function")
	}
	plan, err := readMigrations(files)
	if err != nil {
		return err
	}
	if err := db.Exec(historyDDL).Error; err != nil {
		return fmt.Errorf("initialize schema_migrations: %w", err)
	}
	var history []record
	if err := db.Raw("SELECT version, filename, checksum FROM schema_migrations ORDER BY version").Scan(&history).Error; err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	if err := verifyHistory(plan, history); err != nil {
		return err
	}
	// The first committed file marks successful adoption. Keep the original
	// retryable bootstrap's transaction boundaries and legacy conflict checks.
	if len(history) == 0 {
		if err := bootstrap(db); err != nil {
			return fmt.Errorf("bootstrap unversioned database: %w", err)
		}
	}
	for _, m := range plan[len(history):] {
		if err := applyFile(db, m); err != nil {
			return fmt.Errorf("apply migration %s: %w", m.Filename, err)
		}
	}
	return nil
}

func readMigrations(source fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	// ReadDir sorts by name. A gap, duplicate or misplaced file must fail
	// before we make any schema changes, including on a fresh installation.
	var plan []migration
	for _, entry := range entries {
		name := entry.Name()
		version := len(plan) + 1
		if entry.IsDir() || !filenamePattern.MatchString(name) ||
			!strings.HasPrefix(name, fmt.Sprintf("%04d_", version)) || strings.HasSuffix(name, "_notx.sql") {
			return nil, fmt.Errorf("invalid migration %q: expected %04d_description.sql (transactional only)", name, version)
		}
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		body := strings.ReplaceAll(string(data), "\r\n", "\n")
		if !utf8.ValidString(body) || strings.HasPrefix(body, "\uFEFF") || strings.ContainsRune(body, 0) || strings.TrimSpace(body) == "" {
			return nil, fmt.Errorf("migration %s must be non-empty UTF-8 without BOM or NUL", name)
		}
		if strings.Contains(body, "$tm_run$") || strings.Contains(body, "$tm_file$") {
			return nil, fmt.Errorf("migration %s contains a reserved dollar quote", name)
		}
		plan = append(plan, migration{
			record: record{Version: version, Filename: name, Checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))},
			body:   body,
		})
	}
	if len(plan) == 0 {
		return nil, fmt.Errorf("no embedded SQL migrations")
	}
	return plan, nil
}

func verifyHistory(plan []migration, history []record) error {
	for i, applied := range history {
		if i >= len(plan) || applied.Version != plan[i].Version || applied.Filename != plan[i].Filename {
			return fmt.Errorf("schema_migrations version %d does not match embedded files: check missing or renamed migrations and image version", applied.Version)
		}
		if applied.Checksum != plan[i].Checksum {
			return fmt.Errorf("migration %s checksum mismatch: restore the original file and append a new migration", applied.Filename)
		}
	}
	return nil
}

func applyFile(db *gorm.DB, m migration) error {
	ctx, cancel := context.WithTimeout(db.Statement.Context, 10*time.Minute)
	defer cancel()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// PostgreSQL parses the entire embedded file, including dollar-quoted
		// functions. EXECUTE inside DO disallows transaction control by the
		// script. Both outer delimiters are reserved by readMigrations.
		script := "DO $tm_run$ BEGIN EXECUTE $tm_file$\n" + m.body + "\n$tm_file$; END; $tm_run$;"
		if _, err := tx.Statement.ConnPool.ExecContext(ctx, script); err != nil {
			// Conversion and constraint errors may quote values from business rows.
			var serverError interface{ SQLState() string }
			if errors.As(err, &serverError) {
				return fmt.Errorf("execute SQL (SQLSTATE %s)", serverError.SQLState())
			}
			return fmt.Errorf("execute SQL: %w", err)
		}
		return tx.Exec("INSERT INTO schema_migrations (version, filename, checksum) VALUES (?, ?, ?)",
			m.Version, m.Filename, m.Checksum).Error
	})
}
