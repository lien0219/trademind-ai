package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Server) addResources(server *sdk.Server, cl Client, names []string) {
	static := func(key, required string, value any) {
		if required != "" && !slices.Contains(names, required) {
			return
		}
		uri := "trademind://" + key
		server.AddResource(&sdk.Resource{URI: uri, Name: key, MIMEType: "application/json"}, func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return resourceJSON(uri, value)
		})
	}
	static("context/current", "", object{"tenantId": cl.TenantID, "clientId": cl.ID, "schemaVersion": contractVersion, "grantExpiresAt": cl.ExpiresAt, "timeBasis": "UTC", "externalWrites": false})
	static("permissions/current", "", object{"tools": names, "humanApprovalRequired": true, "batchLimit": cl.BatchLimit})
	static("inventory/rules", "get_inventory", object{"rule": "Use availableStock for the selected warehouse. Do not treat projectionStock, inTransitStock or damagedStock as available. Missing history is not zero."})
	static("procurement/rules", "get_replenishment_suggestions", object{"rule": "Order only actionable suggestions. Use the server quantity, supplier and suggestionHash. Unit costs are hundredths. Do not substitute defaults on inventory mismatch or stale input."})
	static("finance/rules", "get_profit_analysis", object{"rule": moneyGuide})
	static("orders/statuses", "search_orders", object{"rule": "Order, payment and fulfillment are independent states. Never infer payment from fulfillment or assume a submitted return has been refunded.", "status": []string{"pending", "paid", "processing", "shipped", "delivered", "cancelled", "refunded", "closed"}, "paymentStatus": []string{"unpaid", "paid", "partially_refunded", "refunded"}, "fulfillmentStatus": []string{"unfulfilled", "partial", "fulfilled", "returned"}})
	static("products/schema", "get_product", object{"id": "UUID", "updatedAt": "RFC3339 revision required for draft edit", "skus": "local variants; price uses product currency", "images": "image IDs only", "status": "Only draft is editable by MCP."})
	for key, name := range map[string]string{"shops": "list_shops", "warehouses": "list_warehouses", "platforms/capabilities": "list_platform_capabilities"} {
		if !slices.Contains(names, name) {
			continue
		}
		t, ok := s.find(name)
		if !ok {
			continue
		}
		uri := "trademind://" + key
		server.AddResource(&sdk.Resource{URI: uri, Name: key, MIMEType: "application/json", Description: "First page only. Use " + name + " for available filters."}, func(ctx context.Context, _ *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			result := s.call(ctx, cl, t, []byte(`{}`))
			if result.IsError {
				return nil, errors.New("resource unavailable")
			}
			return resourceJSON(uri, result.StructuredContent)
		})
	}
}

func resourceJSON(uri string, value any) (*sdk.ReadResourceResult, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(raw)}}}, nil
}
