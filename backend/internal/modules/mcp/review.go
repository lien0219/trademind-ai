package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func reviewResult(r Review) object {
	return object{"reviewId": r.ID, "status": r.Status, "tool": r.Tool, "resultId": r.ResultID}
}

func (s *Server) reviewStatus(db *gorm.DB, cl Client, id string) (object, error) {
	var r Review
	err := db.Where("tenant_id = ? AND owner = ? AND client_id = ? AND id = ?", cl.TenantID, cl.Owner, cl.ID, id).Take(&r).Error
	if err != nil {
		return nil, err
	}
	r, err = s.observed(db.Statement.Context, r)
	return reviewResult(r), err
}

func (s *Server) submit(ctx context.Context, cl Client, t tool, args object) (object, error) {
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, invalid
	}
	r := Review{ID: uuid.New(), TenantID: cl.TenantID, Owner: cl.Owner, ClientID: cl.ID, Tool: t.Name, Key: args["idempotencyKey"].(string), Payload: payload, Status: "pending"}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock policy before client, matching grant changes. Serialize the pending
		// cap across all clients of the same owner, not only this one credential.
		pol, err := policy(tx, cl.TenantID, true)
		if err != nil {
			return err
		}
		if !pol.Enabled || !available(t, pol) || !slices.Contains(pol.Tools, t.Name) {
			return denied
		}
		var locked Client
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked, "id = ? AND tenant_id = ? AND revoked_at IS NULL", cl.ID, cl.TenantID).Error; err != nil {
			return err
		}
		if active(tx, locked) != nil || locked.TokenHash != cl.TokenHash {
			return denied
		}
		var old Review
		err = tx.Where("client_id = ? AND key = ?", cl.ID, r.Key).Take(&old).Error
		if err == nil {
			var input object
			if old.Tool != t.Name || json.Unmarshal(old.Payload, &input) != nil || !reflect.DeepEqual(input, args) {
				return conflict
			}
			effectiveReview(&old, time.Now())
			r = old
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err = tx.Model(&Review{}).Where("tenant_id = ? AND owner = ? AND status = ? AND created_at <= ?", cl.TenantID, cl.Owner, "pending", time.Now().Add(-reviewTTL)).Update("status", "expired").Error; err != nil {
			return err
		}
		var count int64
		if err = tx.Model(&Review{}).Where("owner = ? AND tenant_id = ? AND status = ?", cl.Owner, cl.TenantID, "pending").Count(&count).Error; err != nil {
			return err
		}
		if count >= 50 {
			return errPending
		}
		if err = tx.Create(&r).Error; err != nil {
			return err
		}
		return event(tx, cl, t.Name, r.Status, &r.ID)
	})
	return reviewResult(r), err
}

// Decisions are admin-session-only. A client can neither approve a request nor
// replace its payload after the user has inspected it.
func (s *Server) decide(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	var in struct {
		Decision      string `json:"decision"`
		PolicyVersion *uint  `json:"policyVersion,omitempty"`
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || httpapi.BindStrictJSON(c, &in, 1024) != nil || (in.Decision != "approve" && in.Decision != "reject") {
		reply(c, nil, invalid)
		return
	}
	if security.BindGinShopScope(c, p.AllowedStoreIDs()) != nil {
		reply(c, nil, denied)
		return
	}
	db := s.DB.WithContext(c.Request.Context())
	var r Review
	var cl Client
	err = db.Transaction(func(tx *gorm.DB) error {
		pol, err := policy(tx, p.TenantID, true)
		if err != nil {
			return err
		}
		if err := tx.Where("id = ? AND tenant_id = ? AND owner = ?", id, p.TenantID, p.UserID).Take(&r).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cl, "id = ? AND tenant_id = ? AND owner = ?", r.ClientID, p.TenantID, p.UserID).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&r, "id = ?", id).Error; err != nil {
			return err
		}
		if r.Status != "pending" {
			return conflict
		}
		r.Status = "rejected"
		if in.Decision == "approve" {
			if s.EmergencyStop {
				return denied
			}
			t, ok := s.find(r.Tool)
			if !ok || t.Mode == "read" || !allowed(t, p, pol, cl) || active(tx, cl) != nil {
				return denied
			}
			if _, err = t.parse(r.Payload); err != nil || time.Since(r.CreatedAt) >= reviewTTL {
				return conflict
			}
			if t.Mode == "draft" {
				if s.Draft == nil {
					return denied
				}
				r.ResultID, err = s.Draft(c, tx, r)
				if err != nil || r.ResultID == "" {
					return conflict
				}
				r.Status = "draft_created"
			} else {
				// A budget change after preview requires fresh confirmation.
				if r.Tool != "create_collection_task" && (in.PolicyVersion == nil || *in.PolicyVersion != pol.Version) {
					return conflict
				}
				if err = reserveJob(tx, pol, &r); err != nil {
					return err
				}
				r.Status = "dispatching"
			}
		}
		if err := tx.Save(&r).Error; err != nil {
			return err
		}
		return event(tx, cl, r.Tool, r.Status, &r.ID)
	})
	if err != nil && cl.ID != uuid.Nil {
		if auditErr := event(db, cl, r.Tool, "failed", &r.ID); auditErr != nil {
			reply(c, nil, auditErr)
			return
		}
	}
	if err == nil && r.Status == "dispatching" {
		// Commit the one-shot claim before handing off to an existing async service.
		// An uncertain handoff must never be retried automatically.
		result, dispatchErr := s.Dispatch(c, r)
		r.Status = "submitted"
		r.ResultID = result
		if dispatchErr != nil || result == "" {
			r.Status = "unconfirmed"
			r.ResultID = ""
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
		defer cancel()
		err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			update := tx.Model(&Review{}).Where("id = ? AND status = ?", r.ID, "dispatching").Updates(map[string]any{"status": r.Status, "result_id": r.ResultID})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return conflict
			}
			return event(tx, cl, r.Tool, r.Status, &r.ID)
		})
	}
	reply(c, reviewResult(r), err)
}
