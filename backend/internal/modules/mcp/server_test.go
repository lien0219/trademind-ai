package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

func TestCatalogScopeAndBounds(t *testing.T) {
	s := Server{tools: catalog(false)}
	if _, ok := s.find("create_collection_task"); ok {
		t.Fatal("job gate off")
	}
	p := &adminperm.Principal{TenantID: 42, UserID: uuid.New(), Role: adminperm.RoleAdmin}
	names := []string{"run_operations_review", "get_profit_analysis", "list_order_exceptions", "get_inventory_turnover"}
	cl := Client{Owner: p.UserID, TenantID: p.TenantID, Tools: names}
	pol := Policy{Enabled: true, TenantID: p.TenantID, Tools: names}
	workflow, _ := s.find(names[0])
	if !allowed(workflow, p, pol, cl) {
		t.Fatal("expected scoped workflow")
	}
	cl.Tools = names[:3]
	if allowed(workflow, p, pol, cl) {
		t.Fatal("missing step must hide workflow")
	}
	cl.Tools = names
	cl.TenantID++
	if allowed(workflow, p, pol, cl) {
		t.Fatal("tenant mismatch")
	}
	for name, raw := range map[string]string{"get_replenishment_suggestions": `{}`, "list_warehouses": `{"pageSize":51}`, "get_order": `{"id":"abc"}`, "search_orders": `{"tenantId":1}`, "create_product_draft": `{"title":"a","status":"published","idempotencyKey":"example01"}`, "batch_check_product_readiness": `{"productIds":[]}`} {
		tool, ok := s.find(name)
		if !ok {
			t.Fatal(name)
		}
		if _, err := tool.parse([]byte(raw)); err == nil {
			t.Errorf("unexpected valid input: %s", name)
		}
	}
}

func TestProjectedFinancialGapsAndPrivacy(t *testing.T) {
	var input object
	dec := json.NewDecoder(strings.NewReader(`{"overview":[{"currency":"USD","verifiedProfitMinor":null,"gapCounts":{"missing_cost":2}}],"customerPhone":"private","rawData":{"title":"private"},"items":[{"id":"line","customerName":"private","remark":"private"}]}`))
	dec.UseNumber()
	if err := dec.Decode(&input); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(project(input, 0))
	if err != nil || bytes.Contains(got, []byte("private")) || !bytes.Contains(got, []byte(`"verifiedProfitMinor":null`)) || !bytes.Contains(got, []byte(`"missing_cost":2`)) {
		t.Fatalf("invalid projection %s", got)
	}
}

type fixture struct {
	db     *gorm.DB
	router *gin.Engine
	user   uuid.UUID
	writes int
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sql.Close() })
	if err = db.AutoMigrate(&admin.AdminUser{}, &admin.Tenant{}, &admin.TenantMembership{}, &Policy{}, &Client{}, &Review{}, &Event{}); err != nil {
		t.Fatal(err)
	}
	u := admin.AdminUser{Username: "fixture", TenantID: 7, Role: adminperm.RoleAdmin, Status: admin.StatusActive, TokenVersion: 1}
	if err = db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&admin.Tenant{ID: 7, Code: "example", Name: "Example", Status: admin.TenantActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&admin.TenantMembership{TenantID: 7, UserID: u.ID, Role: adminperm.RoleAdmin, Status: admin.MembershipActive}).Error; err != nil {
		t.Fatal(err)
	}
	f := &fixture{db: db, router: gin.New(), user: u.ID}
	group := f.router.Group("/api/v1", func(c *gin.Context) {
		c.Set(ctxkey.AdminID, f.user.String())
		c.Set(ctxkey.TenantID, int64(7))
		tc := security.BuildTenantContext(c, 7, f.user, uuid.Nil, "admin", nil, nil)
		security.SetGin(c, tc)
		c.Request = c.Request.WithContext(security.WithTenantContext(c.Request.Context(), tc))
		c.Next()
	})
	Register(f.router, group, Options{DB: db, APIOrigin: "https://api.example.test", AdminOrigin: "https://admin.example.test", Readers: Readers{"search_products": func(c *gin.Context) {
		tc := security.FromGin(c)
		if tc == nil || tc.TenantID != 7 || tc.UserID != f.user || c.GetHeader("Authorization") != "" {
			c.AbortWithStatus(403)
			return
		}
		response.OK(c, object{"list": []object{{"title": "sample", "rawData": "private"}}})
	}}, Draft: func(_ *gin.Context, _ *gorm.DB, _ Review) (string, error) { f.writes++; return uuid.NewString(), nil }})
	return f
}

func (f *fixture) request(t *testing.T, method, path, body, token string, want int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "https://api.example.test"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if path == issuerPath+"/token" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	f.router.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s status %d, want %d", path, w.Code, want)
	}
	return w.Body.Bytes()
}

const adminPath = "/api/v1/tenant/mcp"

func (f *fixture) grant(t *testing.T, redirect string) (Client, string) {
	t.Helper()
	f.request(t, http.MethodPut, adminPath+"/policy", `{"version":0,"enabled":true,"rpm":60,"tools":["search_products","create_product_draft"]}`, "", 200)
	body, _ := json.Marshal(object{"name": "sample", "tools": []string{"search_products", "create_product_draft"}, "days": 1, "redirect": redirect})
	raw := f.request(t, "POST", adminPath+"/clients", string(body), "", 200)
	var out struct {
		Data struct {
			Client Client
			Token  string
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Data.Client.ID == uuid.Nil {
		t.Fatal("missing client")
	}
	return out.Data.Client, out.Data.Token
}

func TestHTTPGrantReadReviewAndRevocation(t *testing.T) {
	f := setup(t)
	f.request(t, "POST", Endpoint, `{}`, "", 401)
	cl, token := f.grant(t, "")
	if len(token) != 47 {
		t.Fatal("missing credential")
	}
	if bytes.Contains(f.request(t, "GET", adminPath, "", "", 200), []byte(token)) {
		t.Fatal("token returned twice")
	}
	rpc := func(method, params string) []byte {
		return f.request(t, "POST", Endpoint, `{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`, token, 200)
	}
	init := rpc("initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	if !bytes.Contains(init, []byte("trademind")) {
		t.Fatal("missing server metadata")
	}
	list := rpc("tools/list", `{}`)
	if !bytes.Contains(list, []byte("search_products")) || bytes.Contains(list, []byte("search_orders")) {
		t.Fatal("grant discovery mismatch")
	}
	products := rpc("tools/call", `{"name":"search_products","arguments":{}}`)
	if !bytes.Contains(products, []byte("sample")) || bytes.Contains(products, []byte("private")) {
		t.Fatal("read projection failed")
	}
	request := `{"name":"create_product_draft","arguments":{"title":"sample","idempotencyKey":"example-01"}}`
	for range 2 {
		if !bytes.Contains(rpc("tools/call", request), []byte("pending")) {
			t.Fatal("expected pending review")
		}
	}
	if !bytes.Contains(rpc("tools/call", strings.Replace(request, "sample", "other", 1)), []byte("already used")) {
		t.Fatal("mismatched replay accepted")
	}
	var rows []Review
	if err := f.db.Find(&rows).Error; err != nil || len(rows) != 1 || f.writes != 0 {
		t.Fatal("not one pending review")
	}
	path := adminPath + "/reviews/" + rows[0].ID.String() + "/decide"
	f.request(t, "POST", path, `{"decision":"approve","title":"replacement"}`, "", 400)
	f.request(t, "POST", path, `{"decision":"approve"}`, "", 200)
	f.request(t, "POST", path, `{"decision":"approve"}`, "", 409)
	if f.writes != 1 {
		t.Fatal("expected one approved write")
	}
	f.request(t, "POST", adminPath+"/clients/"+cl.ID.String()+"/revoke", `{}`, "", 200)
	f.request(t, "POST", Endpoint, `{}`, token, 401)
}

func TestOAuthSingleUseAndVersionInvalidation(t *testing.T) {
	f := setup(t)
	cl, token := f.grant(t, "https://app.example.test/callback")
	if token != "" {
		t.Fatal("OAuth grant must not issue PAT")
	}
	verifier := secret()
	req := consentRequest{ClientID: cl.ID.String(), Redirect: cl.Redirect, Challenge: digest(verifier), Resource: "https://api.example.test/api/mcp", State: "state"}
	b, _ := json.Marshal(req)
	var data struct{ Data struct{ Location string } }
	if err := json.Unmarshal(f.request(t, "POST", adminPath+"/consent", string(b), "", 200), &data); err != nil {
		t.Fatal(err)
	}
	location, err := url.Parse(data.Data.Location)
	if err != nil || location.Query().Get("state") != "state" {
		t.Fatal("invalid redirect")
	}
	form := url.Values{"grant_type": {"authorization_code"}, "resource": {req.Resource}, "redirect_uri": {req.Redirect}, "client_id": {req.ClientID}, "code_verifier": {verifier}, "code": {location.Query().Get("code")}}
	exchange := func(status int) []byte { return f.request(t, "POST", issuerPath+"/token", form.Encode(), "", status) }
	form.Set("resource", "https://elsewhere.example.test")
	exchange(400)
	form.Set("resource", req.Resource)
	var out struct {
		Token   string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	if err = json.Unmarshal(exchange(200), &out); err != nil || out.Token == "" {
		t.Fatal("exchange failed")
	}
	exchange(400)
	if out.Refresh == "" {
		t.Fatal("missing refresh token")
	}
	previous := out.Token
	refresh := out.Refresh
	form = url.Values{"grant_type": {"refresh_token"}, "refresh_token": {out.Refresh}, "client_id": {req.ClientID}, "resource": {req.Resource}}
	if err = json.Unmarshal(exchange(200), &out); err != nil || out.Token == previous || out.Refresh == refresh {
		t.Fatal("pair not rotated")
	}
	f.request(t, "POST", Endpoint, `{}`, previous, 401)
	if _, _, err := authenticate(t.Context(), f.db, out.Token); err != nil {
		t.Fatal("rotated access rejected")
	}
	exchange(400)
	f.request(t, "POST", Endpoint, `{}`, out.Token, 401)
}

func TestChangingSecurityVersionInvalidatesGrant(t *testing.T) {
	f := setup(t)
	_, token := f.grant(t, "")
	if err := f.db.Model(&admin.AdminUser{}).Where("id = ?", f.user).Update("token_version", 2).Error; err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", Endpoint, `{}`, token, 401)
}

func TestBudgetAndTenantSuspension(t *testing.T) {
	f := setup(t)
	cl, token := f.grant(t, "")
	if err := f.db.Model(&cl).Updates(object{"window": 100, "requests": 60}).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := authenticateAt(t.Context(), f.db, token, 100); !errors.Is(err, limited) {
		t.Fatal("expected client budget limit")
	}
	if _, _, err := authenticateAt(t.Context(), f.db, token, 101); err != nil {
		t.Fatal("next minute did not restore budget")
	}

	if err := f.db.Model(&admin.Tenant{}).Where("id = ?", 7).Update("status", admin.TenantSuspended).Error; err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", Endpoint, `{}`, token, 401)
}
