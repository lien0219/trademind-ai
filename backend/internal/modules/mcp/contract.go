package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

const contractVersion = "1.1.0"

var (
	errSize      = errors.New("result size")
	errContract  = errors.New("business data shape")
	errUpstream  = errors.New("business service")
	errAudit     = errors.New("audit unavailable")
	errWarehouse = errors.New("warehouse required")
	errPending   = errors.New("too many pending reviews")
)

type problem struct {
	Code            string `json:"code"`
	Message         string `json:"message"`
	Retryable       bool   `json:"retryable"`
	SuggestedAction string `json:"suggestedAction"`
}

func classify(err error) problem {
	switch {
	case errors.Is(err, errWarehouse):
		return problem{"WAREHOUSE_REQUIRED", "Select a warehouse.", false, "list_warehouses"}
	case errors.Is(err, invalid):
		return problem{"INVALID_ARGUMENTS", "Check required fields, IDs and date range.", false, "tools/list"}
	case errors.Is(err, conflict):
		return problem{"REQUEST_CONFLICT", "Idempotency key already used for different input or request changed.", false, "get_review_status"}
	case errors.Is(err, errPending):
		return problem{"PENDING_LIMIT", "Review outstanding proposals first.", false, "review_pending"}
	case errors.Is(err, errSize):
		return problem{"RESULT_LIMIT", "Reduce the page size or time interval.", false, "narrow_filters"}
	case errors.Is(err, errContract):
		return problem{"DATA_INCOMPLETE", "Source data does not match the contract.", false, "verify_in_admin"}
	case errors.Is(err, limited):
		return problem{"QUOTA_EXCEEDED", "Request or concurrency quota reached.", false, "check_quota"}
	case errors.Is(err, denied), errors.Is(err, gorm.ErrRecordNotFound):
		return problem{"UNAVAILABLE", "Resource not visible or unavailable.", false, "check_grant"}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return problem{"TIMEOUT", "Result uncertain; verify before retrying.", false, "verify_in_admin"}
	case errors.Is(err, errAudit):
		return problem{"AUDIT_UNAVAILABLE", "Verify the original request before resubmitting.", false, "verify_in_admin"}
	case errors.Is(err, errUpstream):
		return problem{"READ_FAILED", "Business service unavailable.", true, "retry_read_later"}
	default:
		return problem{"SERVICE_ERROR", "Request outcome unavailable.", false, "verify_in_admin"}
	}
}

func failure(err error, trace string) *sdk.CallToolResult {
	body := object{"success": false, "error": classify(err), "traceId": trace, "schemaVersion": contractVersion}
	raw, _ := json.Marshal(body)
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: string(raw)}}, StructuredContent: body}
}

func (t tool) MarshalJSON() ([]byte, error) {
	type public tool
	return json.Marshal(struct {
		public
		Input       *jsonschema.Schema `json:"inputSchema"`
		Steps       []string           `json:"steps"`
		Permissions []string           `json:"permissions"`
		AdminOnly   bool               `json:"adminOnly"`
	}{public(t), t.schema, t.steps, t.permissions, t.tenantWide})
}

func module(name string) string {
	switch {
	case name == "diagnose_product_listing":
		return "products"
	case strings.Contains(name, "profit") || strings.Contains(name, "performance") || name == "get_cash_flow":
		return "finance"
	case strings.Contains(name, "purchase") || strings.Contains(name, "replenishment") || strings.Contains(name, "supplier"):
		return "purchase"
	case strings.Contains(name, "inventory") || strings.Contains(name, "warehouse") || strings.Contains(name, "stock"):
		return "inventory"
	case strings.Contains(name, "order") || strings.Contains(name, "refund") || name == "list_after_sales":
		return "orders"
	case strings.Contains(name, "task") || strings.Contains(name, "review_status") || strings.HasPrefix(name, "generate_") || name == "process_product_image":
		return "tasks"
	case strings.Contains(name, "shop") || strings.Contains(name, "platform"):
		return "shops"
	case strings.Contains(name, "operation") || name == "get_daily_business_report":
		return "analytics"
	default:
		return "products"
	}
}

func (t tool) resultKeys() string {
	if t.Mode != "read" || t.Name == "get_review_status" {
		return "reviewId status tool resultId"
	}
	switch t.Name {
	case "get_product", "get_order", "get_purchase_order":
		return "id"
	case "get_task_status":
		return "id status"
	case "check_product_readiness":
		return "productId checks"
	case "get_profit_analysis":
		return "overview"
	case "analyze_inventory_health":
		return "list health"
	case "get_cash_flow":
		return "currencies"
	case "run_operations_review":
		return strings.Join(t.steps, " ")
	case "get_daily_business_report":
		return "date profit exceptions"
	case "get_operation_priorities":
		return "openExceptions leadShortfalls"
	case "analyze_order_profitability":
		return "orderId components"
	case "diagnose_product_listing":
		return "readiness publications"
	case "generate_purchase_plan":
		return "groups scope"
	case "analyze_refund_reasons":
		return "categories statuses scope"
	default:
		return "list"
	}
}

func describe(t *tool) {
	t.Module = module(t.Name)
	t.Risk = t.Mode
	if t.Mode == "read" && (t.Module == "finance" || t.Module == "orders" || t.Module == "purchase" || t.Module == "analytics") {
		t.Risk = "sensitive"
	}
	t.Heavy = t.Module == "finance" || len(t.steps) > 0 || t.Name == "get_inventory_turnover"
	t.Example = object{}
	for _, k := range t.schema.Required {
		switch k {
		case "date":
			t.Example[k] = "2026-01-01"
		case "updatedAt", "start", "end":
			day := "2026-01-01"
			if k == "end" {
				day = "2026-01-02"
			}
			if t.Name != "get_cash_flow" {
				day += "T00:00:00Z"
			}
			t.Example[k] = day
		case "analysisDays":
			t.Example[k] = 30
		case "title":
			t.Example[k] = "Example"
		case "idempotencyKey":
			t.Example[k] = "example-001"
		case "offerId":
			t.Example[k] = "12345678"
		case "operation":
			t.Example[k] = "quality_check"
		case "kind":
			t.Example[k] = "text"
		case "productIds":
			t.Example[k] = []string{exampleID}
		case "items":
			t.Example[k] = []object{{"productSkuId": exampleID, "quantity": 1, "suggestionHash": strings.Repeat("0", 64)}}
		default:
			t.Example[k] = exampleID
		}
	}
	if _, ok := t.schema.Properties["pageSize"]; ok {
		t.Example["pageSize"] = 5
	}
	props := object{"success": object{"type": "boolean"}, "schemaVersion": object{"const": contractVersion}, "traceId": object{"type": "string"}, "error": object{"type": "object", "required": []string{"code", "message", "retryable", "suggestedAction"}}, "money": object{"type": "object", "description": moneyGuide}, "pagination": object{"type": "object"}}
	keys := strings.Fields(t.resultKeys())
	t.OutputExample = object{"success": true, "schemaVersion": contractVersion, "traceId": "example"}
	for _, k := range keys {
		switch k {
		case "list", "overview", "currencies", "groups", "checks":
			props[k] = object{"type": "array", "items": object{"type": "object"}}
			t.OutputExample[k] = []object{}
		case "id", "reviewId", "productId", "orderId", "status", "tool", "resultId", "scope", "date":
			props[k] = object{"type": "string"}
			t.OutputExample[k] = exampleID
		default:
			props[k] = object{"type": "object"}
			t.OutputExample[k] = object{}
		}
	}
	if _, ok := props["status"]; ok {
		t.OutputExample["status"] = "pending"
	}
	if _, ok := props["tool"]; ok {
		t.OutputExample["tool"] = t.Name
		t.OutputExample["resultId"] = ""
	}
	if t.Name == "get_product" {
		t.OutputExample["title"] = "Example"
		t.OutputExample["updatedAt"] = "2026-01-01T00:00:00Z"
		t.OutputExample["status"] = "draft"
	}
	if t.Name == "get_order" {
		t.OutputExample["currency"] = "USD"
		t.OutputExample["totalAmount"] = 100.5
		t.OutputExample["money"] = object{"totalAmount": moneyValue("100.50", "USD", 2, true)}
	}
	if t.Name == "get_profit_analysis" {
		t.OutputExample["overview"] = []object{{"currency": "USD", "verifiedProfitMinor": nil, "pendingCount": 1, "gapCounts": object{"missing_cost": 1}}}
	}
	if _, ok := props["scope"]; ok {
		t.OutputExample["scope"] = "page"
	}
	if _, ok := props["date"]; ok {
		t.OutputExample["date"] = "2026-01-01"
	}
	t.Output = object{"type": "object", "properties": props, "required": []string{"success", "schemaVersion", "traceId"}, "oneOf": []object{
		{"properties": object{"success": object{"const": true}}, "required": keys},
		{"properties": object{"success": object{"const": false}}, "required": []string{"error"}},
	}}
	raw, err := json.Marshal(t.Output)
	if err != nil {
		panic(err)
	}
	var shape jsonschema.Schema
	if err = json.Unmarshal(raw, &shape); err != nil {
		panic(err)
	}
	t.outValidator, err = shape.Resolve(nil)
	if err != nil {
		panic(err)
	}
}

const exampleID = "11111111-1111-4111-8111-111111111111"
