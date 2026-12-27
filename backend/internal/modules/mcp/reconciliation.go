package mcp

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const reviewTTL = 24 * time.Hour

func effectiveReview(r *Review, now time.Time) {
	if r.Status == "pending" && !r.CreatedAt.Add(reviewTTL).After(now) {
		r.Status = "expired"
		r.Payload = nil
	}
	if r.Status == "dispatching" && r.UpdatedAt.Add(2*time.Minute).Before(now) {
		r.Status = "unconfirmed"
	}
}

func checkable(status string) bool {
	return slices.Contains([]string{"dispatching", "unconfirmed", "submitted", "executing"}, status)
}

func (s *Server) observed(ctx context.Context, r Review) (Review, error) {
	effectiveReview(&r, time.Now())
	if !checkable(r.Status) || s.InspectJob == nil || r.Status == "dispatching" {
		return r, nil
	}
	id, state, err := s.InspectJob(ctx, r)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Status = "unconfirmed"
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if id == "" || r.ResultID != "" && r.ResultID != id {
		return r, conflict
	}
	r.ResultID = id
	switch state {
	case "success":
		r.Status = "completed"
	case "partial_success":
		r.Status = "partial"
	case "failed", "dead_letter":
		r.Status = "job_failed"
	case "cancelled":
		r.Status = "cancelled"
	case "running", "retrying", "processing":
		r.Status = "executing"
	case "pending":
		r.Status = "submitted"
	default:
		r.Status = "unconfirmed"
	}
	return r, nil
}

func (s *Server) preview(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		reply(c, nil, invalid)
		return
	}
	db := s.DB.WithContext(c.Request.Context())
	var r Review
	if err = db.Where("tenant_id = ? AND owner = ? AND id = ?", p.TenantID, p.UserID, id).Take(&r).Error; err != nil {
		reply(c, nil, err)
		return
	}
	effectiveReview(&r, time.Now())
	t, ok := s.find(r.Tool)
	pol, err := policy(db, p.TenantID, false)
	var cl Client
	if err != nil || !ok || s.EmergencyStop || r.Status != "pending" || s.Preview == nil || db.Where("tenant_id = ? AND owner = ? AND id = ?", p.TenantID, p.UserID, r.ClientID).Take(&cl).Error != nil || active(db, cl) != nil || !allowed(t, p, pol, cl) || security.BindGinShopScope(c, p.AllowedStoreIDs()) != nil {
		reply(c, nil, denied)
		return
	}
	out, err := s.Preview(c, r)
	if err != nil {
		reply(c, nil, conflict)
		return
	}
	if t.Mode == "job" && r.Tool != "create_collection_task" {
		out["policyVersion"] = pol.Version
		out["reserveCents"] = pol.AIReserve
		out["budgetCents"] = pol.AIBudget
	}
	reply(c, out, nil)
}

func (s *Server) reconcile(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		reply(c, nil, invalid)
		return
	}
	db := s.DB.WithContext(c.Request.Context())
	var old Review
	if err = db.Where("tenant_id = ? AND owner = ? AND id = ?", p.TenantID, p.UserID, id).Take(&old).Error; err != nil {
		reply(c, nil, err)
		return
	}
	if !checkable(old.Status) {
		reply(c, reviewResult(old), nil)
		return
	}
	observed, err := s.observed(c.Request.Context(), old)
	if err != nil {
		reply(c, nil, err)
		return
	}
	if observed.Status != old.Status || observed.ResultID != old.ResultID {
		err = db.Transaction(func(tx *gorm.DB) error {
			var locked Review
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND owner = ?", id, p.TenantID, p.UserID).Take(&locked).Error; err != nil {
				return err
			}
			if locked.Status != old.Status || locked.ResultID != old.ResultID {
				return conflict
			}
			if err := tx.Model(&locked).Updates(object{"status": observed.Status, "result_id": observed.ResultID}).Error; err != nil {
				return err
			}
			return event(tx, Client{ID: locked.ClientID, Owner: p.UserID, TenantID: p.TenantID}, locked.Tool, observed.Status, &locked.ID)
		})
	}
	reply(c, reviewResult(observed), err)
}
