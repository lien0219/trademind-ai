// Package mcp exposes a bounded, tenant-scoped tool surface. MCP credentials
// are independent of browser sessions and never authorize the admin API.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const Endpoint = "/api/mcp"

var denied = errors.New("MCP access denied")
var limited = errors.New("MCP rate limit reached")
var conflict = errors.New("MCP request conflict")

type Policy struct {
	TenantID      int64    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Enabled       bool     `json:"enabled"`
	Tools         []string `gorm:"serializer:json;type:text" json:"tools"`
	RPM           int      `json:"rpm"`
	Version       uint     `json:"version"`
	DailyLimit    int      `json:"dailyLimit"`
	Concurrency   int      `json:"concurrency"`
	HeavyLimit    int      `json:"heavyLimit"`
	BatchLimit    int      `json:"batchLimit"`
	AIBudget      int64    `json:"aiBudget"`
	AIReserve     int64    `json:"aiReserve"`
	RetentionDays int      `json:"retentionDays"`
}

func (Policy) TableName() string { return "mcp_policies" }

type Client struct {
	ID                  uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID            int64      `gorm:"index:idx_mcp_owner" json:"-"`
	Owner               uuid.UUID  `gorm:"type:uuid;index:idx_mcp_owner" json:"owner"`
	Version             int        `json:"-"`
	Revision            int64      `gorm:"not null;default:1" json:"revision"`
	Paused              bool       `gorm:"not null;default:false" json:"paused"`
	Note                string     `gorm:"size:200" json:"note"`
	RPM                 int        `json:"rpm"`
	DailyLimit          int        `json:"dailyLimit"`
	LastUsedAt          *time.Time `json:"lastUsedAt,omitempty"`
	LastNetwork         string     `json:"lastNetwork,omitempty"`
	State               string     `gorm:"-" json:"state"`
	BatchLimit          int        `gorm:"-" json:"-"`
	Mine                bool       `gorm:"-" json:"mine"`
	RefreshHash         string     `json:"-"`
	PreviousRefreshHash string     `json:"-"`
	RefreshUntil        *time.Time `json:"refreshUntil,omitempty"`
	Name                string     `gorm:"size:80" json:"name"`
	Tools               []string   `gorm:"serializer:json;type:text" json:"tools"`
	Redirect            string     `json:"redirect,omitempty"`
	TokenHash           string     `gorm:"size:43;index" json:"-"`
	TokenUntil          time.Time  `json:"tokenUntil"`
	CodeHash            string     `json:"-"`
	CodeUntil           time.Time  `json:"-"`
	Challenge           string     `json:"-"`
	Window              int64      `json:"-"`
	Requests            int        `json:"-"`
	CreatedAt           time.Time  `json:"createdAt"`
	ExpiresAt           time.Time  `json:"expiresAt"`
	RevokedAt           *time.Time `json:"revokedAt,omitempty"`
}

func (Client) TableName() string { return "mcp_clients" }

type Review struct {
	ID          uuid.UUID       `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID    int64           `gorm:"index:idx_mcp_review_owner" json:"-"`
	Owner       uuid.UUID       `gorm:"type:uuid;index:idx_mcp_review_owner" json:"-"`
	ClientID    uuid.UUID       `gorm:"type:uuid;uniqueIndex:idx_mcp_request" json:"clientId"`
	Key         string          `gorm:"size:80;uniqueIndex:idx_mcp_request" json:"-"`
	Tool        string          `json:"tool"`
	Payload     json.RawMessage `gorm:"type:jsonb" json:"payload,omitempty"`
	Status      string          `json:"status"`
	Reservation int64           `json:"reservation"`
	ReservedAt  *time.Time      `json:"reservedAt,omitempty"`
	ResultID    string          `json:"resultId,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func (Review) TableName() string { return "mcp_reviews" }

type Event struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	TenantID   int64      `gorm:"index:idx_mcp_events;index:idx_mcp_usage" json:"-"`
	Owner      uuid.UUID  `gorm:"type:uuid" json:"owner"`
	ClientID   uuid.UUID  `gorm:"type:uuid" json:"clientId"`
	Action     string     `json:"action"`
	Kind       string     `gorm:"size:24;index:idx_mcp_usage" json:"kind,omitempty"`
	DurationMS int64      `json:"durationMs"`
	TraceID    string     `gorm:"size:80;index" json:"traceId,omitempty"`
	ErrorCode  string     `gorm:"size:64" json:"errorCode,omitempty"`
	Heavy      bool       `json:"heavy"`
	Summary    string     `gorm:"size:300" json:"summary,omitempty"`
	Status     string     `json:"status"`
	ReviewID   *uuid.UUID `gorm:"type:uuid" json:"reviewId,omitempty"`
	CreatedAt  time.Time  `gorm:"index:idx_mcp_events;index:idx_mcp_usage" json:"createdAt"`
}

func (Event) TableName() string { return "mcp_events" }

func event(tx *gorm.DB, cl Client, action, status string, review *uuid.UUID) error {
	return tx.Create(&Event{ID: uuid.New(), TenantID: cl.TenantID, Owner: cl.Owner, ClientID: cl.ID, Action: action, Status: status, ReviewID: review}).Error
}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func policy(db *gorm.DB, tenant int64, lock bool) (Policy, error) {
	var p Policy
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := db.Where("tenant_id = ?", tenant).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return (Policy{TenantID: tenant, RPM: 60, Tools: []string{}}).normalized(), nil
	}
	return p.normalized(), err
}

func active(db *gorm.DB, cl Client) error {
	if cl.Paused || cl.RevokedAt != nil || cl.TenantID <= 0 || cl.Owner == uuid.Nil || cl.Version <= 0 || !cl.ExpiresAt.After(time.Now()) {
		return denied
	}
	var actor admin.AdminUser
	if err := db.Select("id,status,token_version,must_change_password").First(&actor, "id = ?", cl.Owner).Error; err != nil || actor.Status != admin.StatusActive || actor.MustChangePassword || actor.TokenVersion != cl.Version {
		return denied
	}
	access, err := adminperm.ResolveTenantAccess(db.Statement.Context, db, cl.Owner, cl.TenantID)
	if err != nil || access == nil || !access.Allowed {
		return denied
	}
	return nil
}

// The SQL row lock makes the per-client minute budget shared by all replicas.
func authenticate(ctx context.Context, db *gorm.DB, token string) (Client, Policy, error) {
	return authenticateAt(ctx, db, token, time.Now().Unix()/60)
}

func authenticateAt(ctx context.Context, db *gorm.DB, token string, window int64) (Client, Policy, error) {
	var cl Client
	var p Policy
	if len(token) != 47 || token[:4] != "tm1_" {
		return cl, p, denied
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ? AND revoked_at IS NULL", digest(token)).Take(&cl).Error; err != nil || !cl.TokenUntil.After(time.Now()) {
			return denied
		}
		var err error
		p, err = policy(tx, cl.TenantID, false)
		if err != nil || !p.Enabled || active(tx, cl) != nil {
			return denied
		}
		cl.BatchLimit = p.BatchLimit
		if cl.Window < window {
			cl.Window = window
			cl.Requests = 0
		}
		if cl.Requests >= effectiveLimit(p.RPM, cl.RPM) {
			return limited
		}
		return tx.Model(&cl).Updates(map[string]any{"window": window, "requests": cl.Requests + 1, "last_used_at": time.Now(), "last_network": networkFrom(ctx)}).Error
	})
	if errors.Is(err, limited) {
		// Aggregate rejected HTTP requests once per grant/minute, not per flood request.
		hash := sha256.Sum256([]byte(fmt.Sprintf("mcp:rpm:%s:%d", cl.ID, window)))
		ev := Event{ID: uuid.UUID(hash[:16]), ClientID: cl.ID, TenantID: cl.TenantID, Owner: cl.Owner, Kind: "quota", Action: "client.rpm", Status: "limited", ErrorCode: "RPM_LIMIT"}
		if logErr := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&ev).Error; logErr != nil {
			return cl, p, errAudit
		}
	}
	return cl, p, err
}

func permitted(t tool, p *adminperm.Principal) bool {
	if p == nil || p.Disabled || p.TenantID <= 0 || p.SystemContext || p.UserID == uuid.Nil || (t.tenantWide && !p.IsAdmin()) || (t.Mode != "read" && p.IsReadonly()) {
		return false
	}
	for _, perm := range t.permissions {
		if !p.Can(perm) {
			return false
		}
	}
	return true
}

func available(t tool, p Policy) bool {
	return t.Mode != "job" || t.Name == "create_collection_task" || (p.AIBudget > 0 && p.AIReserve > 0)
}

func allowed(t tool, p *adminperm.Principal, policy Policy, cl Client) bool {
	for _, step := range t.steps {
		if !slices.Contains(policy.Tools, step) || !slices.Contains(cl.Tools, step) {
			return false
		}
	}
	return policy.Enabled && p != nil && p.TenantID == policy.TenantID && p.TenantID == cl.TenantID && p.UserID == cl.Owner && slices.Contains(policy.Tools, t.Name) && slices.Contains(cl.Tools, t.Name) && permitted(t, p)
}
