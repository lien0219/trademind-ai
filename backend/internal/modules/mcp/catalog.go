package mcp

import (
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	perm "github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
)

type object = map[string]any
type tool struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	Mode          string `json:"mode"`
	permissions   []string
	schema        *jsonschema.Schema
	validator     *jsonschema.Resolved
	tenantWide    bool
	steps         []string
	Module        string `json:"module"`
	Risk          string `json:"risk"`
	Output        object `json:"outputSchema"`
	Example       object `json:"example"`
	OutputExample object `json:"outputExample"`
	Heavy         bool   `json:"heavy"`
	outValidator  *jsonschema.Resolved
}

// An explicit catalog, never a proxy for arbitrary methods, paths or query keys.
func catalog(jobs bool) []tool {
	var tools []tool
	add := func(name, desc, mode, params string, permissions ...string) {
		if mode == "job" && !jobs {
			return
		}
		if mode != "read" {
			params += " !idempotencyKey"
			desc = "Request human approval only. " + desc
		}
		schema, validator := inputSchema(params)
		tools = append(tools, tool{Name: name, Description: desc, Mode: mode, permissions: permissions, schema: schema, validator: validator})
	}
	const page = " page pageSize"
	const product = perm.PermProductView
	const inventory = perm.PermInventoryView
	const purchase = perm.PermProcurementView
	const orders = perm.PermOrderView
	const profit = perm.PermOrderProfitView
	add("search_products", "Find visible product drafts by keyword or status.", "read", "keyword status"+page, product)
	add("get_product", "Product text, image IDs, SKUs and revision for a visible product.", "read", "!id", product)
	add("search_skus", "Search tenant SKU codes and names, up to 50 rows.", "read", "keyword productId limit", product)
	add("check_product_readiness", "Return publication blockers and warnings; never publish.", "read", "!id platform shopId", product)
	add("batch_check_product_readiness", "Check up to 8 visible products. Local validation only; never publish.", "read", "!productIds platform shopId", product)
	tools[len(tools)-1].steps = []string{"check_product_readiness"}
	add("get_product_publications", "List publication states in authorized shops.", "read", "!id", product)
	add("list_warehouses", "Warehouse IDs, codes and names.", "read", page, perm.PermWarehouseView)
	add("get_inventory", "Local inventory and available stock. Filter by warehouse or product.", "read", "warehouseId productId keyword stockStatus"+page, inventory)
	add("list_inventory_alerts", "SKU stock alerts, without remote credentials.", "read", "productId keyword alertType"+page, inventory)
	add("get_inventory_movements", "Inventory changes, excluding notes and operators.", "read", "productId productSkuId changeType"+page, inventory)
	add("get_replenishment_suggestions", "Warehouse replenishment, including supplier options, blockers and suggestionHash.", "read", "!warehouseId keyword status"+page, purchase)
	add("get_inventory_turnover", "Warehouse coverage and demand projections. Missing history is not zero.", "read", "!warehouseId !analysisDays keyword risk"+page, purchase, inventory)
	add("search_suppliers", "List supplier IDs and names, excluding contact data.", "read", page, perm.PermSupplierView)
	add("search_purchase_orders", "Filter local purchase orders.", "read", "warehouseId supplierId status"+page, purchase)
	add("get_purchase_order", "Local purchase order and line quantities.", "read", "!id", purchase)
	add("search_orders", "Filter authorized orders. Optional time range in RFC3339.", "read", "start end status platform shopId"+page, orders)
	add("get_order", "Order status and line quantities, without customer details.", "read", "!id", orders)
	add("list_order_exceptions", "Order exceptions by type and severity. Optional RFC3339 dates.", "read", "start end shopId severity exceptionType"+page, orders)
	add("list_after_sales", "After-sales records without customer data or notes.", "read", "status orderId"+page, perm.PermSalesReturnView)
	add("get_task_status", "Check a collection task or AI batch by ID. Submission is not completion.", "read", "!kind !id", product)
	add("get_review_status", "Check your own client's request. Result ID is a draft or task, not proof of execution.", "read", "!id")
	add("get_profit_analysis", "Verified profit, fees, counts and gaps by currency. RFC3339 range. Never sum currencies.", "read", "!start !end currency platform", profit)
	add("get_cash_flow", "Cash flow by currency for YYYY-MM-DD dates. No payment initiation.", "read", "!start !end", perm.PermSettlementView, perm.PermReceivableView)
	add("run_operations_review", "Run profit, order exception and 30-day warehouse coverage checks. RFC3339 range applies to finance and orders only.", "read", "!start !end !warehouseId"+page, profit, orders, purchase, inventory)
	tools[len(tools)-1].steps = []string{"get_profit_analysis", "list_order_exceptions", "get_inventory_turnover"}
	add("create_product_draft", "Create one local product draft. No publishing.", "draft", "!title description currency", product, perm.PermProductWrite)
	add("update_product_draft", "Change draft text only. Pass the exact updatedAt from get_product.", "draft", "!id !updatedAt !title description", product, perm.PermProductWrite)
	add("create_purchase_draft", "Create a local purchase draft from current suggestions for one supplier. No order submission.", "draft", "!warehouseId !supplierId !items", purchase, perm.PermProcurementManage)
	add("create_collection_task", "Request one public 1688 product collection without a browser profile.", "job", "!offerId", product, perm.PermProductWrite)
	add("generate_product_title", "Request one AI title batch. Never auto-apply.", "job", "!productId", product, perm.PermAITextApply)
	add("generate_product_description", "Request one AI description batch. Never auto-apply.", "job", "!productId", product, perm.PermAITextApply)
	add("process_product_image", "Request one product image operation. Never auto-apply.", "job", "!productId !imageId !operation", product, perm.PermAIImageApply)
	add("list_shops", "Visible stores and platform IDs. No contact or credentials.", "read", "platform status"+page, perm.PermStoreView)
	add("list_platform_capabilities", "Local platform registry, not proof of shop authorization.", "read", "", perm.PermStoreView)
	add("analyze_order_profitability", "Single order profit components with evidence gaps, estimates and currency.", "read", "!id", profit)
	add("get_daily_business_report", "One UTC day (date YYYY-MM-DD), profit and order exceptions. Separate currencies.", "read", "!date", profit, orders)
	tools[len(tools)-1].steps = []string{"get_profit_analysis", "list_order_exceptions"}
	add("diagnose_product_listing", "Product readiness and visible publications for one product.", "read", "!id platform shopId", product)
	tools[len(tools)-1].steps = []string{"check_product_readiness", "get_product_publications"}
	add("analyze_inventory_health", "Warehouse risk distribution and paged coverage from posted stock history.", "read", "!warehouseId !analysisDays"+page, purchase, inventory)
	tools[len(tools)-1].steps = []string{"get_inventory_turnover"}
	add("analyze_slow_moving_stock", "90-day slow-moving SKUs for a warehouse.", "read", "!warehouseId"+page, purchase, inventory)
	tools[len(tools)-1].steps = []string{"get_inventory_turnover"}
	add("generate_purchase_plan", "Page of actionable suggestions grouped by supplier and currency. No purchase creation.", "read", "!warehouseId keyword"+page, purchase)
	tools[len(tools)-1].steps = []string{"get_replenishment_suggestions"}
	add("get_operation_priorities", "Open order exceptions and projected warehouse lead shortfalls. Page scope only.", "read", "!warehouseId"+page, purchase, inventory, orders)
	tools[len(tools)-1].steps = []string{"get_inventory_turnover", "list_order_exceptions"}
	add("analyze_product_performance", "Verified product groups and unattributed counts over an RFC3339 interval; no allocation guesses.", "read", "!start !end currency platform"+page, profit, product)
	add("compare_shop_performance", "Compare visible shops by verified currency groups for an RFC3339 interval.", "read", "!start !end currency platform"+page, profit, perm.PermStoreView)
	add("analyze_refund_reasons", "Categorized after-sales reasons and statuses for one page, not refunded cash.", "read", "status orderId"+page, perm.PermSalesReturnView)
	tools[len(tools)-1].steps = []string{"list_after_sales"}
	// Only administrators have all-shop scope. Do not approximate a shop filter
	// on endpoints whose underlying query is tenant-wide.
	for i, t := range tools {
		switch t.Name {
		case "analyze_inventory_health", "analyze_slow_moving_stock", "generate_purchase_plan", "get_operation_priorities", "analyze_refund_reasons", "create_product_draft", "search_skus", "get_inventory", "list_inventory_alerts", "get_inventory_movements", "get_inventory_turnover", "get_replenishment_suggestions", "create_purchase_draft", "run_operations_review", "list_after_sales", "get_task_status":
			tools[i].tenantWide = true
		}
	}
	for i := range tools {
		describe(&tools[i])
	}
	return tools
}

func field(name string) object {
	str := func(pattern string) object { return object{"type": "string", "pattern": pattern} }
	integer := func(max int) object { return object{"type": "integer", "minimum": 1, "maximum": max} }
	switch name {
	case "productIds":
		return object{"type": "array", "items": field("id"), "uniqueItems": true, "minItems": 1, "maxItems": 8}
	case "page":
		return integer(10000)
	case "pageSize", "limit":
		return integer(50)
	case "currency":
		return str(`^[A-Z]{3}$`)
	case "offerId":
		return str(`^[1-9][0-9]{4,19}$`)
	case "operation":
		return object{"type": "string", "enum": []string{"quality_check", "white_background", "translate_text"}}
	case "kind":
		return object{"type": "string", "enum": []string{"collect", "text", "image"}}
	case "analysisDays":
		return object{"type": "integer", "enum": []int{7, 30, 90}}
	case "quantity":
		return integer(1000000)
	case "suggestionHash":
		return str(`^[a-fA-F0-9]{64}$`)
	case "idempotencyKey":
		return str(`^[A-Za-z0-9_:-]{8,80}$`)
	case "items":
		return object{"type": "array", "minItems": 1, "maxItems": 30, "items": fields("!productSkuId supplierSkuId !quantity !suggestionHash")}
	case "description":
		return object{"type": "string", "maxLength": 4000}
	case "title":
		return object{"type": "string", "minLength": 1, "maxLength": 200}
	}
	if name == "id" || strings.HasSuffix(name, "Id") {
		return str(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	}
	return object{"type": "string", "minLength": 1, "maxLength": 100}
}

func fields(params string) object {
	props := object{}
	required := []string{}
	for _, key := range strings.Fields(params) {
		name := strings.TrimPrefix(key, "!")
		props[name] = field(name)
		if name != key {
			required = append(required, name)
		}
	}
	return object{"type": "object", "additionalProperties": false, "properties": props, "required": required}
}

func inputSchema(params string) (*jsonschema.Schema, *jsonschema.Resolved) {
	raw, err := json.Marshal(fields(params))
	if err != nil {
		panic(err)
	}
	var schema jsonschema.Schema
	if err = json.Unmarshal(raw, &schema); err != nil {
		panic(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(err)
	}
	return &schema, resolved
}

var invalid = errors.New("invalid arguments")

func (t tool) parse(raw json.RawMessage) (object, error) {
	args := object{}
	if len(raw) > 0 && json.Unmarshal(raw, &args) != nil || args == nil {
		return nil, invalid
	}
	if _, ok := args["warehouseId"]; !ok && slices.Contains(t.schema.Required, "warehouseId") {
		return nil, errWarehouse
	}
	if t.validator.Validate(args) != nil {
		return nil, invalid
	}
	layout := time.RFC3339Nano
	if t.Name == "get_cash_flow" {
		layout = time.DateOnly
	}
	for _, k := range []string{"updatedAt", "start", "end"} {
		if v, ok := args[k].(string); ok {
			if _, err := time.Parse(layout, v); err != nil {
				return nil, invalid
			}
		}
	}
	if a, ok := args["start"].(string); ok {
		if b, ok := args["end"].(string); ok {
			start, _ := time.Parse(layout, a)
			end, _ := time.Parse(layout, b)
			if end.Before(start) {
				return nil, invalid
			}
		}
	}
	if d, ok := args["date"].(string); ok {
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			return nil, invalid
		}
	}
	if title, ok := args["title"].(string); ok && strings.TrimSpace(title) == "" {
		return nil, invalid
	}
	return args, nil
}

func validRedirect(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.RawQuery != "" || len(value) > 512 || strings.ContainsAny(value, "?#\\") {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"))
}
