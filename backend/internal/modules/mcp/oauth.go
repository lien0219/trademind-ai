package mcp

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const metadataPath = "/.well-known/oauth-protected-resource" + Endpoint
const issuerPath = Endpoint + "/oauth"

func origin(raw string) string {
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(value)
	if err != nil || !validRedirect(value) || u.Path != "" {
		return ""
	}
	return value
}

func (s *Server) oauthEnabled() bool { return s.APIOrigin != "" && s.AdminOrigin != "" }

func (s *Server) registerOAuth(r gin.IRouter, g *gin.RouterGroup) {
	issuer := s.APIOrigin + issuerPath
	r.GET(metadataPath, func(c *gin.Context) {
		c.JSON(200, object{"resource": s.APIOrigin + Endpoint, "authorization_servers": []string{issuer}, "scopes_supported": []string{"mcp"}, "bearer_methods_supported": []string{"header"}})
	})
	r.GET("/.well-known/oauth-authorization-server"+issuerPath, func(c *gin.Context) {
		c.JSON(200, object{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{"mcp"}})
	})
	r.GET(issuerPath+"/authorize", s.authorize)
	r.POST(issuerPath+"/token", s.exchange)
	g.POST("/consent", s.consent)
}

// Public clients are manually registered for exactly one tenant, owner, tool
// set and redirect. Never infer the issuer or resource from forwarded headers.
type consentRequest struct {
	ClientID  string `json:"client_id"`
	Redirect  string `json:"redirect_uri"`
	Challenge string `json:"code_challenge"`
	Resource  string `json:"resource"`
	State     string `json:"state"`
}

func (s *Server) validRequest(in consentRequest) bool {
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(in.Challenge)
	_, idErr := uuid.Parse(in.ClientID)
	return err == nil && idErr == nil && len(challenge) == 32 && len(in.Challenge) == 43 && in.Resource == s.APIOrigin+Endpoint && validRedirect(in.Redirect) && len(in.State) > 0 && len(in.State) <= 512
}

func (s *Server) authorize(c *gin.Context) {
	q := c.Request.URL.Query()
	in := consentRequest{q.Get("client_id"), q.Get("redirect_uri"), q.Get("code_challenge"), q.Get("resource"), q.Get("state")}
	if s.EmergencyStop || !s.validRequest(in) || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || (q.Get("scope") != "" && q.Get("scope") != "mcp") {
		c.JSON(400, object{"error": "invalid_request"})
		return
	}
	params := url.Values{"client_id": {in.ClientID}, "redirect_uri": {in.Redirect}, "code_challenge": {in.Challenge}, "state": {in.State}, "resource": {in.Resource}}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Redirect(302, s.AdminOrigin+"/tenant/mcp?"+params.Encode())
}

func (s *Server) consent(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	var in consentRequest
	if s.EmergencyStop || httpapi.BindStrictJSON(c, &in, 4096) != nil || !s.validRequest(in) {
		reply(c, nil, invalid)
		return
	}
	code := secret()
	err := s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var cl Client
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cl, "id = ? AND owner = ? AND tenant_id = ?", in.ClientID, p.UserID, p.TenantID).Error; err != nil {
			return denied
		}
		pol, err := policy(tx, cl.TenantID, false)
		if err != nil || !pol.Enabled || active(tx, cl) != nil || cl.Redirect != in.Redirect || !s.validTools(cl.Tools, p, &pol) {
			return denied
		}
		if err := tx.Model(&cl).Updates(map[string]any{"code_hash": digest(code), "code_until": time.Now().Add(90 * time.Second), "challenge": in.Challenge}).Error; err != nil {
			return err
		}
		return event(tx, cl, "oauth.consent", "success", nil)
	})
	values := url.Values{"code": {code}, "state": {in.State}, "iss": {s.APIOrigin + issuerPath}}
	reply(c, object{"location": in.Redirect + "?" + values.Encode()}, err)
}

var verifierPattern = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

func (s *Server) exchange(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if s.EmergencyStop {
		c.JSON(503, object{"error": "temporarily_unavailable"})
		return
	}
	if s.DB == nil || c.ContentType() != "application/x-www-form-urlencoded" || c.Request.ParseForm() != nil {
		c.JSON(400, object{"error": "invalid_request"})
		return
	}
	form := c.Request.PostForm
	id, err := uuid.Parse(form.Get("client_id"))
	for _, values := range form {
		if len(values) != 1 {
			c.JSON(400, object{"error": "invalid_request"})
			return
		}
	}
	if err == nil && form.Get("grant_type") == "refresh_token" && form.Get("resource") == s.APIOrigin+Endpoint && (form.Get("scope") == "" || form.Get("scope") == "mcp") {
		s.refresh(c, id, form.Get("refresh_token"))
		return
	}
	if err != nil || form.Get("grant_type") != "authorization_code" || form.Get("resource") != s.APIOrigin+Endpoint || !verifierPattern.MatchString(form.Get("code_verifier")) || len(form.Get("code")) != 43 {
		c.JSON(400, object{"error": "invalid_request"})
		return
	}
	token := "tm1_" + secret()
	refresh := "tmr_" + secret()
	var until time.Time
	err = s.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var cl Client
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&cl, "id = ? AND code_hash = ?", id, digest(form.Get("code"))).Error; err != nil {
			return denied
		}
		if cl.Redirect == "" || cl.Redirect != form.Get("redirect_uri") || !cl.CodeUntil.After(time.Now()) || digest(form.Get("code_verifier")) != cl.Challenge || active(tx, cl) != nil {
			return denied
		}
		pol, err := policy(tx, cl.TenantID, false)
		if err != nil || !pol.Enabled {
			return denied
		}
		until = time.Now().Add(time.Hour)
		if cl.ExpiresAt.Before(until) {
			until = cl.ExpiresAt
		}
		if err := tx.Model(&cl).Updates(map[string]any{"code_hash": "", "challenge": "", "token_hash": digest(token), "token_until": until, "refresh_hash": digest(refresh), "previous_refresh_hash": "", "refresh_until": cl.ExpiresAt}).Error; err != nil {
			return err
		}
		return event(tx, cl, "oauth.token", "success", nil)
	})
	if err != nil {
		c.JSON(400, object{"error": "invalid_grant"})
		return
	}
	tokenReply(c, token, refresh, until)
}
