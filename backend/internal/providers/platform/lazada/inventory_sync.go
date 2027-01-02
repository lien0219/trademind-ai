package lazada

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
)

func summarizeLazadaInventoryPlatformResponse(root map[string]any) map[string]any {
	out := map[string]any{}
	if root == nil {
		return out
	}
	if v, ok := root["request_id"]; ok && v != nil {
		s := strings.TrimSpace(fmt.Sprint(v))
		if s != "" {
			out["requestId"] = s
		}
	}
	return out
}

func (lazadaProvider) SyncInventory(ctx context.Context, req platformp.SyncInventoryRequest) (*platformp.SyncInventoryResult, error) {
	if req.ShopID == uuid.Nil {
		return nil, platformp.InventoryNotSent(fmt.Errorf("shop id required"))
	}

	if _, err := ResolveRuntime(req.Auth); err != nil {
		return nil, platformp.InventoryNotSent(fmt.Errorf("platform config incomplete: please configure settings.platform_lazada first"))
	}
	if strings.TrimSpace(req.Auth.AccessToken) == "" && strings.TrimSpace(req.Auth.RefreshToken) == "" {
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

	access, auth2, err := ensureFreshAccess(ctx, req.ShopID, req.Auth)
	if err != nil {
		return nil, platformp.InventoryNotSent(mapLazadaInventorySyncTransportErr(err))
	}
	if strings.TrimSpace(access) == "" {
		return nil, platformp.InventoryNotSent(fmt.Errorf("shop is not authorized"))
	}

	cfg, err := ResolveRuntime(auth2)
	if err != nil {
		return nil, platformp.InventoryNotSent(fmt.Errorf("platform config incomplete: please configure settings.platform_lazada first"))
	}

	sellerSKU, err := resolveSellerSKUForStockUpdate(ctx, cfg, access, extPID, extSKU, strings.TrimSpace(req.SKUCode))
	if err != nil {
		return nil, platformp.InventoryNotSent(err)
	}

	warehouse := resolveLazadaInventoryWarehouse(req.Options, loadLazadaPublishPlain(ctx))
	payload, err := buildLazadaPriceQuantityPayload(extPID, sellerSKU, req.Stock, warehouse)
	if err != nil {
		return nil, platformp.InventoryNotSent(err)
	}

	root, httpSt, err := postLazadaPriceQuantityUpdate(ctx, cfg, access, payload)
	if err != nil {
		if httpSt == 200 && root["code"] != nil && root["data"] == nil {
			mapped := mapLazadaInventoryPostErr(httpSt, root, err)
			if errors.Is(mapped, platformp.ErrPlatformInventorySyncPermissionDenied) {
				return nil, platformp.InventoryRejected(mapped)
			}
		}
		return nil, platformp.InventoryHTTPFailure(httpSt, err)
	}
	if !confirmedQuantity(root, httpSt, extPID, sellerSKU, warehouse, req.Stock) {
		return nil, platformp.ErrInventoryUnconfirmed
	}

	sum := platformp.TrimRawMap(map[string]any{
		"provider":      "lazada",
		"path":          PathProductPriceQuantityUpdate,
		"warehouseUsed": warehouse != "",
		"receivedAt":    time.Now().UTC().Format(time.RFC3339),
	}, 14, 220)
	for k, v := range summarizeLazadaInventoryPlatformResponse(root) {
		sum[k] = v
	}
	return &platformp.SyncInventoryResult{
		ExternalProductID: extPID,
		ExternalSKUID:     extSKU,
		Stock:             req.Stock,
		Status:            "success",
		RawSummary:        sum,
	}, nil
}

func confirmedQuantity(root map[string]any, status int, product, sku, warehouse string, stock int) bool {
	expected := map[string]string{"item_id": product, "seller_sku": sku, "quantity": fmt.Sprint(stock), "warehouse_id": warehouse}
	if status != 200 || fmt.Sprint(root["code"]) != "0" || !platformp.InventoryEchoMatches(root, expected) {
		return false
	}
	raw, exists := root["data"]
	if !exists {
		return true
	}
	data, ok := raw.(map[string]any)
	if !ok || !platformp.InventoryEchoMatches(data, expected) {
		return false
	}
	if raw, exists := data["skus"]; exists {
		lines, ok := raw.([]any)
		if !ok || len(lines) != 1 {
			return false
		}
		line, ok := lines[0].(map[string]any)
		return ok && line["seller_sku"] != nil && platformp.InventoryEchoMatches(line, expected)
	}
	return true
}
