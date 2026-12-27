package mcp

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Server) loadOverview(ctx context.Context, p *adminperm.Principal) (object, error) {
	db := s.DB.WithContext(ctx)
	pol, err := policy(db, p.TenantID, false)
	if err != nil {
		return nil, err
	}
	tools := []tool{}
	for _, t := range s.tools {
		if permitted(t, p) && (manage(p) || (available(t, pol) && slices.Contains(pol.Tools, t.Name))) {
			tools = append(tools, t)
		}
	}
	clients := []Client{}
	logs := []Event{}
	reviews := []Review{}
	scoped := func() *gorm.DB {
		q := db.Where("tenant_id = ?", p.TenantID)
		if !manage(p) {
			q = q.Where("owner = ?", p.UserID)
		}
		return q
	}
	if err = scoped().Order("CASE WHEN revoked_at IS NULL AND expires_at > CURRENT_TIMESTAMP THEN 0 ELSE 1 END, created_at DESC").Limit(200).Find(&clients).Error; err == nil {
		err = scoped().Where("created_at >= ?", time.Now().AddDate(0, 0, -pol.RetentionDays)).Order("created_at desc").Limit(100).Find(&logs).Error
	}
	if err == nil {
		err = db.Where("tenant_id = ? AND owner = ?", p.TenantID, p.UserID).Order(clause.OrderBy{Expression: clause.Expr{SQL: "CASE WHEN status = 'pending' AND created_at > ? THEN 0 ELSE 1 END, created_at DESC", Vars: []any{time.Now().Add(-reviewTTL)}}}).Limit(100).Find(&reviews).Error
	}
	if err != nil {
		return nil, err
	}
	// Resolve each owner/version at most once, even with many integrations.
	states := map[identityKey]bool{}
	for i := range clients {
		clients[i].Mine = clients[i].Owner == p.UserID
		clients[i].State = s.grantState(db, clients[i], pol, states)
	}
	for i := range reviews {
		effectiveReview(&reviews[i], time.Now())
		t, found := s.find(reviews[i].Tool)
		if reviews[i].Status != "pending" || !found || !permitted(t, p) {
			reviews[i].Payload = nil
		}
	}
	pol.Tools = slices.DeleteFunc(pol.Tools, func(name string) bool { t, ok := s.find(name); return !ok || !permitted(t, p) })
	if pol.Tools == nil {
		pol.Tools = []string{}
	}
	return object{"stopped": s.EmergencyStop, "schemaVersion": contractVersion, "canManage": manage(p), "canCreate": !s.EmergencyStop && !p.IsReadonly(), "endpoint": s.APIOrigin + Endpoint, "oauth": s.oauthEnabled(), "policy": pol, "tools": tools, "clients": clients, "reviews": reviews, "events": logs}, err
}

func (s *Server) updatePolicy(ctx context.Context, p *adminperm.Principal, in Policy) (Policy, error) {
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Bootstrap concurrently without treating an absent row as an enabled policy.
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Policy{TenantID: p.TenantID, RPM: 60, Tools: []string{}}).Error; err != nil {
			return err
		}
		old, err := policy(tx, p.TenantID, true)
		if err != nil {
			return err
		}
		if old.Version != in.Version {
			return conflict
		}
		in = in.normalized()
		in.TenantID = p.TenantID
		in.Version++
		if err = tx.Save(&in).Error; err != nil {
			return err
		}
		// A disabled service or withdrawn grant must not spring back on re-enable.
		var clients []Client
		if err = tx.Where("tenant_id = ? AND revoked_at IS NULL AND expires_at > ?", p.TenantID, time.Now()).Find(&clients).Error; err != nil {
			return err
		}
		for _, cl := range clients {
			if !in.Enabled || slices.ContainsFunc(cl.Tools, func(k string) bool { return !slices.Contains(in.Tools, k) }) {
				if err = revokeClient(tx, cl, p.UserID); err != nil {
					return err
				}
			}
		}
		return event(tx, Client{TenantID: p.TenantID, Owner: p.UserID}, "policy.update", "success", nil)
	})
	return in, err
}

type clientInput struct {
	Name       string   `json:"name"`
	Note       string   `json:"note"`
	RPM        int      `json:"rpm"`
	DailyLimit int      `json:"dailyLimit"`
	Tools      []string `json:"tools"`
	Days       int      `json:"days"`
	Redirect   string   `json:"redirect"`
}

func (s *Server) issue(ctx context.Context, p *adminperm.Principal, in clientInput) (object, error) {
	cl := Client{ID: uuid.New(), TenantID: p.TenantID, Owner: p.UserID, RPM: in.RPM, DailyLimit: in.DailyLimit, Note: strings.TrimSpace(in.Note), Name: strings.TrimSpace(in.Name), Tools: in.Tools, Redirect: in.Redirect, ExpiresAt: time.Now().AddDate(0, 0, in.Days)}
	token := ""
	if in.Redirect == "" {
		token = "tm1_" + secret()
		cl.TokenHash = digest(token)
		cl.TokenUntil = cl.ExpiresAt
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		pol, err := policy(tx, p.TenantID, true)
		if err != nil {
			return err
		}
		if s.EmergencyStop || !pol.Enabled || !s.validTools(in.Tools, p, &pol) {
			return denied
		}
		var actor admin.AdminUser
		if err = tx.Select("token_version").First(&actor, "id = ?", p.UserID).Error; err != nil {
			return err
		}
		cl.Version = actor.TokenVersion
		if active(tx, cl) != nil {
			return denied
		}
		var count int64
		if err = tx.Model(&Client{}).Where("tenant_id = ? AND revoked_at IS NULL AND expires_at > ?", p.TenantID, time.Now()).Count(&count).Error; err != nil {
			return err
		}
		if count >= 100 {
			return conflict
		}
		if err = tx.Create(&cl).Error; err != nil {
			return err
		}
		return event(tx, cl, "client.create", "success", nil)
	})
	if err != nil {
		return nil, err
	}
	return object{"client": cl, "token": token}, nil
}

func revokeClient(tx *gorm.DB, cl Client, actor uuid.UUID) error {
	if err := tx.Model(&cl).Updates(map[string]any{"revoked_at": time.Now(), "refresh_hash": "", "previous_refresh_hash": "", "refresh_until": nil, "token_hash": "", "code_hash": "", "challenge": ""}).Error; err != nil {
		return err
	}
	if err := tx.Model(&Review{}).Where("tenant_id = ? AND client_id = ? AND status = ?", cl.TenantID, cl.ID, "pending").Update("status", "revoked").Error; err != nil {
		return err
	}
	cl.Owner = actor
	return event(tx, cl, "client.revoke", "success", nil)
}

func (s *Server) revokeGrant(ctx context.Context, p *adminperm.Principal, id uuid.UUID) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cl Client
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", p.TenantID, id)
		if !manage(p) {
			q = q.Where("owner = ?", p.UserID)
		}
		if err := q.Take(&cl).Error; err != nil {
			return err
		}
		if cl.RevokedAt != nil {
			return nil
		}
		return revokeClient(tx, cl, p.UserID)
	})
}
