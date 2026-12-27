package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/response"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

func TestMoneyScaleAndUnknowns(t *testing.T) {
	for _, c := range []struct {
		value, currency string
		scale           int
		major           bool
		amount, minor   string
	}{
		{"100.50", "USD", 2, true, "100.50", "10050"}, {"10050", "USD", 2, false, "100.50", "10050"},
		{"250", "JPY", 0, true, "250", "250"}, {"250", "JPY", 2, false, "2.50", "250"},
		{"-12", "KWD", 3, false, "-0.012", "-12"}, {"0", "CNY", 2, false, "0.00", "0"},
		{"12345678901234567890", "USD", 2, false, "123456789012345678.90", "12345678901234567890"},
	} {
		m := moneyValue(json.Number(c.value), c.currency, c.scale, c.major)
		require.Equal(t, c.amount, m["amount"])
		require.Equal(t, c.minor, m["amountMinor"])
	}
	require.Nil(t, moneyValue(nil, "USD", 2, false)["amount"])
	require.Equal(t, "precision", moneyValue("0.001", "USD", 2, true)["gap"])
	row := object{"currency": "JPY", "scale": json.Number("2"), "current": object{"net": "1200"}}
	annotateMoney(row, "", -1, "")
	require.Equal(t, "12.00", row["current"].(object)["money"].(object)["net"].(object)["amount"])
}

func TestEveryContractHasValidExamples(t *testing.T) {
	for _, tool := range catalog(true) {
		t.Run(tool.Name, func(t *testing.T) {
			raw, err := json.Marshal(tool.Example)
			require.NoError(t, err)
			_, err = tool.parse(raw)
			require.NoError(t, err)
			for _, body := range []any{tool.OutputExample, failure(invalid, "example").StructuredContent} {
				b, err := json.Marshal(body)
				require.NoError(t, err)
				var wire object
				require.NoError(t, json.Unmarshal(b, &wire))
				require.NoError(t, tool.outValidator.Validate(wire))
			}
		})
	}
}

func TestExpiredProposalsDoNotBlockNewWork(t *testing.T) {
	f := setup(t)
	cl, _ := f.grant(t, "")
	require.NoError(t, f.db.Take(&cl, "id = ?", cl.ID).Error)
	s := Server{Options: Options{DB: f.db}, tools: catalog(false)}
	tool, ok := s.find("create_product_draft")
	require.True(t, ok)
	for i := range 50 {
		old := Review{ID: uuid.New(), TenantID: cl.TenantID, ClientID: cl.ID, Owner: cl.Owner, Tool: tool.Name, Key: fmt.Sprintf("key-%d", i), Status: "pending", CreatedAt: time.Now().Add(-25 * time.Hour)}
		require.NoError(t, f.db.Create(&old).Error)
	}
	args := object{"idempotencyKey": "another-key", "title": "new"}
	row, err := s.submit(t.Context(), cl, tool, args)
	require.NoError(t, err)
	require.Equal(t, "pending", row["status"])
	var count int64
	require.NoError(t, f.db.Model(&Review{}).Where("status = ?", "expired").Count(&count).Error)
	require.EqualValues(t, 50, count)
}

func TestReconciliationDoesNotDispatch(t *testing.T) {
	s := Server{Options: Options{InspectJob: func(context.Context, Review) (string, string, error) { return "job", "success", nil }}}
	r, err := s.observed(t.Context(), Review{Status: "dispatching", UpdatedAt: time.Now().Add(-time.Hour)})
	require.NoError(t, err)
	require.Equal(t, "completed", r.Status)
	require.Equal(t, "job", r.ResultID)
	s.InspectJob = func(context.Context, Review) (string, string, error) { return "", "", gorm.ErrRecordNotFound }
	r, err = s.observed(t.Context(), Review{Status: "submitted"})
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", r.Status)
}

func TestGrantChangesAndQuotas(t *testing.T) {
	f := setup(t)
	cl, token := f.grant(t, "")
	path := adminPath + "/clients/" + cl.ID.String() + "/manage"
	f.request(t, "POST", path, `{"revision":1,"action":"pause"}`, "", 200)
	f.request(t, "POST", Endpoint, `{}`, token, 401)
	f.request(t, "POST", path, `{"revision":1,"action":"resume"}`, "", 409)
	f.request(t, "POST", path, `{"revision":2,"action":"resume"}`, "", 200)
	rotated := f.request(t, "POST", path, `{"revision":3,"action":"rotate"}`, "", 200)
	var result struct{ Data struct{ Token string } }
	require.NoError(t, json.Unmarshal(rotated, &result))
	require.True(t, result.Data.Token != "" && result.Data.Token != token)
	f.request(t, "POST", Endpoint, `{}`, token, 401)
	require.NoError(t, f.db.Model(&cl).Update("daily_limit", 1).Error)
	token = result.Data.Token
	rpc := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_products","arguments":{"keyword":"sample-input"}}}`
	require.Contains(t, string(f.request(t, "POST", Endpoint, rpc, token, 200)), "schemaVersion")
	require.Contains(t, string(f.request(t, "POST", Endpoint, rpc, token, 200)), "QUOTA_EXCEEDED")
	events := string(f.request(t, "GET", adminPath+"/events?action=search_products&pageSize=2", "", "", 200))
	require.NotContains(t, events, "sample-input")
	require.Contains(t, events, "keyword")
	require.Contains(t, string(f.request(t, "GET", adminPath+"/stats", "", "", 200)), `"calls":1`)
	var r Review
	require.True(t, errors.Is(reserveJob(f.db, Policy{}, &r), limited))
}

func TestOfficialClientAgainstStreamableHTTP(t *testing.T) {
	f := setup(t)
	_, token := f.grant(t, "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		f.router.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "contract-client", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: server.URL + Endpoint, HTTPClient: server.Client(), MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	require.NoError(t, err)
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, tools.Tools, 2)
	resources, err := session.ListResources(ctx, nil)
	require.NoError(t, err)
	require.NotEmpty(t, resources.Resources)
	rules, err := session.ReadResource(ctx, &sdk.ReadResourceParams{URI: "trademind://guide/rules"})
	require.NoError(t, err)
	require.True(t, strings.Contains(rules.Contents[0].Text, "amountMinor"))
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "search_products", Arguments: object{}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.NotNil(t, result.StructuredContent)
}

func TestDailyReportDoesNotReuseUnfilteredExceptionSummary(t *testing.T) {
	s := Server{tools: catalog(false), reader: readRouter(Readers{
		"get_profit_analysis": func(c *gin.Context) {
			response.OK(c, object{"overview": []object{{"currency": "USD", "verifiedProfitMinor": nil, "pendingCount": 3}}})
		},
		"list_order_exceptions": func(c *gin.Context) {
			require.Equal(t, "2026-12-27T00:00:00Z", c.Query("start"))
			response.OK(c, object{"total": 2, "summary": object{"totalOpen": 500}})
		},
	})}
	ctx := security.WithTenantContext(t.Context(), &security.TenantContext{TenantID: 7, UserID: uuid.New()})
	tool, ok := s.find("get_daily_business_report")
	require.True(t, ok)
	report, err := s.scenario(ctx, tool, object{"date": "2026-12-27"})
	require.NoError(t, err)
	require.Equal(t, json.Number("2"), report["exceptions"].(object)["total"])
	require.NotContains(t, report["exceptions"], "summary")
}

func TestDiagnosticsUsesOnlyTheCurrentGrant(t *testing.T) {
	f := setup(t)
	cl, _ := f.grant(t, "")
	raw := f.request(t, "GET", adminPath+"/diagnostics?clientId="+cl.ID.String(), "", "", 200)
	var result struct {
		Data struct {
			Tools   []string
			Enabled bool
		}
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	require.True(t, result.Data.Enabled)
	require.ElementsMatch(t, cl.Tools, result.Data.Tools)
	require.Zero(t, f.writes)
	var calls int64
	require.NoError(t, f.db.Model(&Event{}).Where("kind = ?", "call").Count(&calls).Error)
	require.Zero(t, calls)
}

func TestReservationsUseOnlyTheTenantDay(t *testing.T) {
	f := setup(t)
	cl, _ := f.grant(t, "")
	now := time.Now().UTC()
	p := Policy{TenantID: cl.TenantID, AIBudget: 100, AIReserve: 60}
	row := Review{ID: uuid.New(), ClientID: cl.ID, TenantID: cl.TenantID, Owner: cl.Owner, Key: "first-job", Tool: "generate_product_title", Status: "unconfirmed"}
	require.NoError(t, reserveJob(f.db, p, &row))
	require.EqualValues(t, 60, row.Reservation)
	require.NoError(t, f.db.Create(&row).Error)
	require.ErrorIs(t, reserveJob(f.db, p, &Review{Tool: "generate_product_title"}), limited)
	used, err := reserved(f.db, p.TenantID+1, now)
	require.NoError(t, err)
	require.Zero(t, used)
	next, err := reserved(f.db, p.TenantID, now.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Zero(t, next)
}
