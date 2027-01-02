package tiktok

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
)

func loadTikTokPublishPlain(ctx context.Context) map[string]string {
	if bridges == nil {
		return map[string]string{}
	}
	m, err := bridges.TikTokPublishSettings(ctx)
	if err != nil || m == nil {
		return map[string]string{}
	}
	return m
}

func (tikTokProvider) SyncInventory(ctx context.Context, req platformp.SyncInventoryRequest) (*platformp.SyncInventoryResult, error) {
	if req.ShopID == uuid.Nil {
		return nil, platformp.InventoryNotSent(fmt.Errorf("shop id required"))
	}
	cfg, err := ResolveRuntime(req.Auth)
	if err != nil {
		return nil, platformp.InventoryNotSent(errIncompleteTiktokPlatformSettings)
	}
	if strings.TrimSpace(cfg.ShopCipher) == "" {
		return nil, platformp.InventoryNotSent(fmt.Errorf("shop is not authorized"))
	}

	extPID := strings.TrimSpace(req.ExternalProductID)
	extSKU := strings.TrimSpace(req.ExternalSKUID)
	if extPID == "" || extSKU == "" {
		return nil, platformp.InventoryNotSent(fmt.Errorf("product publication sku mapping incomplete"))
	}
	if req.Stock < 0 {
		return nil, platformp.InventoryNotSent(fmt.Errorf("invalid stock quantity"))
	}

	access, _, err := ensureFreshAccess(ctx, req.ShopID, req.Auth)
	if err != nil {
		return nil, platformp.InventoryNotSent(err)
	}
	if strings.TrimSpace(access) == "" {
		return nil, platformp.InventoryNotSent(fmt.Errorf("shop is not authorized"))
	}

	warehouse := resolveInventoryWarehouse(req.Options, loadTikTokPublishPlain(ctx))
	if warehouse == "" {
		return nil, platformp.InventoryNotSent(fmt.Errorf("platform inventory config incomplete: missing warehouse_id"))
	}

	body := map[string]interface{}{
		"skus": []interface{}{
			map[string]interface{}{
				"id": extSKU,
				"inventory": []interface{}{
					map[string]interface{}{
						"warehouse_id": warehouse,
						"quantity":     req.Stock,
					},
				},
			},
		},
	}
	client := http.Client{Timeout: cfg.HTTPTimeout}
	path := inventoryUpdateAPIPath(cfg.APIVersion, extPID)
	raw, httpStatus, err := signedPOSTJSONStatus(ctx, client, cfg, path, access, body)
	if errors.Is(err, errMissingSecret) {
		return nil, platformp.InventoryNotSent(err)
	}
	if err != nil {
		return nil, platformp.InventoryHTTPFailure(httpStatus, err)
	}

	root, err := decodeInventoryAPIResponse(raw, httpStatus)
	if err != nil {
		if httpStatus == 200 && root["data"] == nil && root["code"] != nil && errors.Is(err, platformp.ErrPlatformInventorySyncPermissionDenied) {
			return nil, platformp.InventoryRejected(err)
		}
		return nil, platformp.InventoryHTTPFailure(httpStatus, err)
	}
	if !confirmedInventory(root, httpStatus, extPID, extSKU, warehouse, req.Stock) {
		return nil, platformp.ErrInventoryUnconfirmed
	}

	sum := platformp.TrimRawMap(map[string]any{
		"provider": "tiktok",
		"bizCode":  bizCodeSummary(root),
	}, 12, 200)
	return &platformp.SyncInventoryResult{
		ExternalProductID: extPID,
		ExternalSKUID:     extSKU,
		Stock:             req.Stock,
		Status:            "success",
		RawSummary:        sum,
	}, nil
}

func confirmedInventory(root map[string]any, status int, product, sku, warehouse string, stock int) bool {
	data, ok := root["data"].(map[string]any)
	expected := map[string]string{"product_id": product, "sku_id": sku, "quantity": fmt.Sprint(stock), "warehouse_id": warehouse}
	if !ok || status != 200 || fmt.Sprint(root["code"]) != "0" || !platformp.InventoryEchoMatches(root, expected) || !platformp.InventoryEchoMatches(data, expected) {
		return false
	}
	// A single-SKU request must not acknowledge another SKU or warehouse.
	if raw, exists := data["skus"]; exists {
		lines, ok := raw.([]any)
		if !ok || len(lines) != 1 {
			return false
		}
		line, ok := lines[0].(map[string]any)
		if !ok || line["id"] == nil || !platformp.InventoryEchoMatches(line, map[string]string{"id": sku}) || !platformp.InventoryEchoMatches(line, expected) {
			return false
		}
		stocks, ok := line["inventory"].([]any)
		if !ok || len(stocks) != 1 {
			return false
		}
		item, ok := stocks[0].(map[string]any)
		return ok && item["warehouse_id"] != nil && item["quantity"] != nil && platformp.InventoryEchoMatches(item, expected)
	}
	return true
}
