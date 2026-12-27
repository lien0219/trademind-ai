package mcp

import (
	"errors"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httpapi"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"gorm.io/gorm"
)

func (s *Server) principal(c *gin.Context) *adminperm.Principal {
	c.Header("Cache-Control", "no-store")
	tid, err := adminperm.TenantIDFromGin(c)
	if s.DB != nil && err == nil && tid > 0 && c.GetString(ctxkey.AdminID) != "" {
		p, e := adminperm.LoadPrincipal(c, s.DB)
		if e == nil && p != nil && !p.Disabled && !p.SystemContext && p.UserID != uuid.Nil && p.TenantID == tid {
			return p
		}
	}
	adminperm.DenyPermission(c)
	return nil
}

func manage(p *adminperm.Principal) bool { return p.IsAdmin() && p.Can(adminperm.PermSettingsManage) }

func reply(c *gin.Context, out any, err error) {
	switch {
	case err == nil:
		response.OK(c, out)
	case errors.Is(err, limited):
		response.Fail(c, 429, response.CodeBadRequest, "MCP quota reached")
	case errors.Is(err, invalid):
		response.Fail(c, 400, response.CodeBadRequest, "Invalid MCP request")
	case errors.Is(err, denied):
		adminperm.DenyPermission(c)
	case errors.Is(err, conflict):
		response.Fail(c, 409, response.CodeConflict, "MCP request expired or changed; refresh before continuing")
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.Fail(c, 404, response.CodeNotFound, "MCP resource unavailable")
	default:
		response.Fail(c, 500, response.CodeInternalError, "MCP service unavailable")
	}
}

func (s *Server) find(name string) (tool, bool) {
	for _, t := range s.tools {
		if t.Name == name {
			return t, true
		}
	}
	return tool{}, false
}

func (s *Server) validTools(names []string, p *adminperm.Principal, pol *Policy) bool {
	if len(names) > len(s.tools) {
		return false
	}
	for i, name := range names {
		t, ok := s.find(name)
		if !ok || slices.Contains(names[:i], name) || !permitted(t, p) || (pol != nil && (!slices.Contains(pol.Tools, name) || !available(t, *pol))) {
			return false
		}
		for _, step := range t.steps {
			if !slices.Contains(names, step) {
				return false
			}
		}
	}
	return true
}

func (s *Server) overview(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	out, err := s.loadOverview(c.Request.Context(), p)
	reply(c, out, err)
}

func (s *Server) setPolicy(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	if !manage(p) {
		reply(c, nil, denied)
		return
	}
	var in Policy
	if httpapi.BindStrictJSON(c, &in, 8192) != nil || in.Tools == nil || !validPolicy(in) || !s.validTools(in.Tools, p, nil) || (in.Enabled && len(in.Tools) == 0) {
		reply(c, nil, invalid)
		return
	}
	if s.EmergencyStop && in.Enabled {
		reply(c, nil, denied)
		return
	}
	saved, err := s.updatePolicy(c.Request.Context(), p, in)
	reply(c, saved, err)
}

func (s *Server) createClient(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	if p.IsReadonly() {
		reply(c, nil, denied)
		return
	}
	var in clientInput
	if httpapi.BindStrictJSON(c, &in, 8192) != nil || !validGrant(in) || (in.Redirect != "" && (!s.oauthEnabled() || !validRedirect(in.Redirect))) {
		reply(c, nil, invalid)
		return
	}
	out, err := s.issue(c.Request.Context(), p, in)
	reply(c, out, err)
}

func (s *Server) revoke(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		reply(c, nil, invalid)
		return
	}
	err = s.revokeGrant(c.Request.Context(), p, id)
	reply(c, object{"revoked": true}, err)
}
