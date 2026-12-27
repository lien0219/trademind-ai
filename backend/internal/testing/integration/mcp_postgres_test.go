//go:build integration || inventorypostgres

package integration

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/middleware"
	"github.com/trademind-ai/trademind/backend/internal/modules/mcp"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"gorm.io/gorm"
)

func TestTenantMCPPostgresReviewAndScopedReads(t *testing.T) {
	f := newTenantPGFixture(t)
	db := f.db
	require.NoError(t, db.AutoMigrate(&mcp.Policy{}, &mcp.Client{}, &mcp.Review{}, &mcp.Event{}))
	owner, other := f.user(t, "mcp-a"), f.user(t, "mcp-b")
	a, b := f.tenant(t, owner, "mcp-a"), f.tenant(t, other, "mcp-b")
	token := f.login(t, owner).AccessToken
	different := f.login(t, other).AccessToken
	group := f.router.Group("/api/v1", middleware.BearerAuthWithDB(f.sessions.Cfg, db, f.sessions))
	handler := &product.Handler{Svc: &product.Service{DB: db}}
	mcp.Register(f.router, group, mcp.Options{DB: db, Readers: mcp.Readers{"get_product": handler.Get}, Draft: func(c *gin.Context, tx *gorm.DB, r mcp.Review) (string, error) {
		var body product.CreateBody
		if err := json.Unmarshal(r.Payload, &body); err != nil {
			return "", err
		}
		svc := product.Service{DB: tx}
		row, err := svc.Create(c, body, &r.Owner)
		if err != nil {
			return "", err
		}
		return row.ID.String(), nil
	}})
	tools := []string{"get_product", "create_product_draft"}
	require.Equal(t, 200, f.request(t, token, "PUT", "/tenant/mcp/policy", gin.H{"version": 0, "rpm": 60, "tools": tools, "enabled": true}).Code)
	grant := f.request(t, token, "POST", "/tenant/mcp/clients", gin.H{"days": 1, "name": "integration", "tools": tools})
	require.Equal(t, 200, grant.Code)
	var auth struct{ Data struct{ Token string } }
	require.NoError(t, json.Unmarshal(grant.Body.Bytes(), &auth))
	require.NotEmpty(t, auth.Data.Token)
	call := func(name string, args gin.H) string {
		body, err := json.Marshal(gin.H{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": gin.H{"name": name, "arguments": args}})
		require.NoError(t, err)
		req := httptest.NewRequest("POST", "https://api.example.test/api/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+auth.Data.Token)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)
		return w.Body.String()
	}
	hidden := product.Product{TenantID: b.ID, Source: "manual", Title: "other-enterprise", Status: product.StatusDraft}
	require.NoError(t, db.Create(&hidden).Error)
	denied := call("get_product", gin.H{"id": hidden.ID})
	require.Contains(t, denied, "UNAVAILABLE")
	require.NotContains(t, denied, "other-enterprise")
	require.Contains(t, call("create_product_draft", gin.H{"title": "scoped-test", "idempotencyKey": uuid.NewString()}), "pending")
	var row mcp.Review
	require.NoError(t, db.Where("tenant_id = ?", a.ID).Take(&row).Error)
	path := "/tenant/mcp/reviews/" + row.ID.String() + "/decide"
	choice := gin.H{"decision": "approve"}
	require.Equal(t, 404, f.request(t, different, "POST", path, choice).Code)
	var groupWait sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		groupWait.Add(1)
		go func() { defer groupWait.Done(); codes[i] = f.request(t, token, "POST", path, choice).Code }()
	}
	groupWait.Wait()
	require.ElementsMatch(t, []int{200, 409}, codes)
	var drafts []product.Product
	require.NoError(t, db.Where("tenant_id = ? AND title = ?", a.ID, "scoped-test").Find(&drafts).Error)
	require.Len(t, drafts, 1)
	require.Contains(t, call("get_product", gin.H{"id": drafts[0].ID}), "scoped-test")
}
