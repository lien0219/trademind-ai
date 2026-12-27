package mcp

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type changeClient struct {
	Action   string       `json:"action"`
	Revision int64        `json:"revision"`
	Grant    *clientInput `json:"grant,omitempty"`
}

// Editing access or extending its lifetime requires an explicit new credential.
// Owners never get to replace an OAuth redirect or change a client's identity.
func (s *Server) manageClient(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	id, e := uuid.Parse(c.Param("id"))
	var in changeClient
	if e != nil || httpapi.BindStrictJSON(c, &in, 8192) != nil || in.Revision < 1 || !slices.Contains([]string{"pause", "resume", "rotate", "edit"}, in.Action) || (in.Action == "edit") != (in.Grant != nil) {
		reply(c, nil, invalid)
		return
	}
	if p.IsReadonly() {
		reply(c, nil, denied)
		return
	}
	var cl Client
	var token string
	err := s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		policy, err := policy(tx, p.TenantID, true)
		if err != nil {
			return err
		}
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", p.TenantID, id).Take(&cl).Error; err != nil {
			return err
		}
		if cl.Owner != p.UserID && !(manage(p) && in.Action == "pause") {
			return denied
		}
		if in.Revision != cl.Revision || cl.RevokedAt != nil || !cl.ExpiresAt.After(time.Now()) {
			return conflict
		}
		if in.Action != "pause" {
			if s.EmergencyStop || !policy.Enabled {
				return denied
			}
			check := cl
			check.Paused = false
			if active(tx, check) != nil {
				return denied
			}
		}
		switch in.Action {
		case "pause", "resume":
			if cl.Paused == (in.Action == "pause") {
				return conflict
			}
			cl.Paused = in.Action == "pause"
		case "edit":
			g := in.Grant
			if !validGrant(*g) || g.Redirect != cl.Redirect || !s.validTools(g.Tools, p, &policy) {
				return invalid
			}
			cl.Name = strings.TrimSpace(g.Name)
			cl.Note = strings.TrimSpace(g.Note)
			cl.RPM = g.RPM
			cl.DailyLimit = g.DailyLimit
			cl.Tools = g.Tools
			cl.ExpiresAt = time.Now().AddDate(0, 0, g.Days)
		case "rotate":
			if cl.Redirect != "" {
				return invalid
			}
		}
		if in.Action != "pause" && !s.validTools(cl.Tools, p, &policy) {
			return denied
		}
		if in.Action == "rotate" || in.Action == "edit" {
			cl.TokenHash = ""
			cl.TokenUntil = time.Time{}
			cl.RefreshHash = ""
			cl.PreviousRefreshHash = ""
			cl.RefreshUntil = nil
			if cl.Redirect == "" {
				token = "tm1_" + secret()
				cl.TokenHash = digest(token)
				cl.TokenUntil = cl.ExpiresAt
			}
		}
		cl.Challenge = ""
		cl.CodeHash = ""
		cl.Revision++
		if err = tx.Save(&cl).Error; err != nil {
			return err
		}
		if in.Action != "resume" {
			if err = cancelPending(tx, cl); err != nil {
				return err
			}
		}
		actor := cl
		actor.Owner = p.UserID
		return event(tx, actor, "client."+in.Action, "success", nil)
	})
	if err != nil {
		reply(c, nil, err)
		return
	}
	reply(c, object{"client": cl, "token": token}, nil)
}

func cancelPending(tx *gorm.DB, cl Client) error {
	return tx.Model(&Review{}).Where("tenant_id = ? AND client_id = ? AND status = ?", cl.TenantID, cl.ID, "pending").Update("status", "revoked").Error
}

type identityKey struct {
	Owner   uuid.UUID
	Version int
}

func (s *Server) clientState(db *gorm.DB, cl Client, pol Policy) string {
	return s.grantState(db, cl, pol, map[identityKey]bool{})
}

func (s *Server) grantState(db *gorm.DB, cl Client, pol Policy, cache map[identityKey]bool) string {
	switch {
	case cl.RevokedAt != nil:
		return "revoked"
	case !cl.ExpiresAt.After(time.Now()):
		return "expired"
	case cl.Paused:
		return "paused"
	case s.EmergencyStop || !pol.Enabled:
		return "disabled"
	case cl.Redirect != "" && !s.oauthEnabled():
		return "disabled"
	case cl.TokenHash == "" || !cl.TokenUntil.After(time.Now()):
		return "reauthorize"
	}
	key := identityKey{cl.Owner, cl.Version}
	valid, known := cache[key]
	if !known {
		valid = active(db, cl) == nil
		cache[key] = valid
	}
	if !valid {
		return "invalidated"
	}
	for _, name := range cl.Tools {
		if t, ok := s.find(name); !ok || !available(t, pol) || !slices.Contains(pol.Tools, name) {
			return "restricted"
		}
	}
	return "active"
}

// Refresh tokens are only issued to pre-registered PKCE clients. Rotate on
// every exchange. A replay of the previous token invalidates the current pair.
func (s *Server) refresh(c *gin.Context, id uuid.UUID, raw string) {
	if !strings.HasPrefix(raw, "tmr_") || len(raw) != 47 {
		c.JSON(400, object{"error": "invalid_grant"})
		return
	}
	access, next := "tm1_"+secret(), "tmr_"+secret()
	hash := digest(raw)
	var until time.Time
	var replay bool
	err := s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var cl Client
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND (refresh_hash = ? OR previous_refresh_hash = ?)", id, hash, hash).Take(&cl).Error; err != nil {
			return err
		}
		if cl.Redirect == "" || cl.RefreshUntil == nil || !cl.RefreshUntil.After(time.Now()) || active(tx, cl) != nil {
			return denied
		}
		pol, err := policy(tx, cl.TenantID, false)
		if err != nil || !pol.Enabled {
			return denied
		}
		if cl.PreviousRefreshHash == hash {
			replay = true
			cl.RefreshHash = ""
			cl.PreviousRefreshHash = ""
			cl.RefreshUntil = nil
			cl.TokenHash = ""
			cl.TokenUntil = time.Time{}
			if err = tx.Save(&cl).Error; err != nil {
				return err
			}
			return event(tx, cl, "oauth.refresh", "failed", nil)
		}
		until = time.Now().Add(time.Hour)
		if until.After(cl.ExpiresAt) {
			until = cl.ExpiresAt
		}
		cl.TokenUntil = until
		cl.TokenHash = digest(access)
		cl.PreviousRefreshHash = hash
		cl.RefreshHash = digest(next)
		if err = tx.Save(&cl).Error; err != nil {
			return err
		}
		return event(tx, cl, "oauth.refresh", "success", nil)
	})
	if err != nil || replay {
		if err != nil && !errors.Is(err, denied) && !errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(503, object{"error": "temporarily_unavailable"})
			return
		}
		c.JSON(400, object{"error": "invalid_grant"})
		return
	}
	tokenReply(c, access, next, until)
}

func tokenReply(c *gin.Context, token, refresh string, until time.Time) {
	c.JSON(200, object{"access_token": token, "refresh_token": refresh, "token_type": "Bearer", "scope": "mcp", "expires_in": max(0, int(time.Until(until).Seconds()))})
}
