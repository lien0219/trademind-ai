package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
)

// Only a fixed set of local, read-only handlers is wired at composition time.
// No inbound headers, credentials, arbitrary URLs or query parameters are forwarded.
type Readers map[string]gin.HandlerFunc

func readRouter(handlers Readers) http.Handler {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		tc, err := security.RequireTenantContext(c.Request.Context())
		if err != nil || tc.TenantID <= 0 {
			c.AbortWithStatus(403)
			return
		}
		c.Set(ctxkey.AdminID, tc.UserID.String())
		c.Set(ctxkey.TenantID, tc.TenantID)
		c.Set(ctxkey.TraceID, tc.RequestID)
		security.SetGin(c, tc)
		c.Next()
	})
	for name, fn := range handlers {
		r.GET("/"+name, fn)
		key := ":id"
		if name == "analyze_order_profitability" {
			key = ":orderId"
		}
		r.GET("/"+name+"/"+key, fn)
	}
	return r
}

type resultWriter struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (w *resultWriter) Header() http.Header { return w.header }

func (w *resultWriter) WriteHeader(status int) { w.status = status }

func (w *resultWriter) Write(b []byte) (int, error) {
	if w.body.Len()+len(b) > 4<<20 {
		w.overflow = true
		return 0, errors.New("result too large")
	}
	return w.body.Write(b)
}

func (s *Server) read(ctx context.Context, name string, args object) (object, error) {
	path := "/" + name
	if name == "analyze_refund_reasons" {
		path = "/list_after_sales"
	}
	if name == "get_task_status" {
		path += "_" + args["kind"].(string)
	}
	q := url.Values{}
	for k, v := range args {
		switch k {
		case "id":
			path += "/" + v.(string)
		case "kind":
		default:
			q.Set(k, fmt.Sprint(v))
		}
	}
	switch name {
	case "get_profit_analysis":
		q.Set("mode", "overview")
	case "get_cash_flow":
		q.Set("view", "summary")
	case "check_product_readiness":
		q.Set("mode", "publish")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, invalid
	}
	w := &resultWriter{header: make(http.Header), status: 200}
	s.reader.ServeHTTP(w, req)
	var env struct {
		Code *int   `json:"code"`
		Data object `json:"data"`
	}
	dec := json.NewDecoder(&w.body)
	dec.UseNumber()
	if w.overflow || w.status == 413 {
		return nil, errSize
	}
	switch w.status {
	case 401, 403, 404:
		return nil, denied
	case 400:
		return nil, invalid
	case 429:
		return nil, limited
	}
	if w.status != 200 {
		return nil, errUpstream
	}
	if dec.Decode(&env) != nil || env.Code == nil || *env.Code != 0 || env.Data == nil {
		return nil, errContract
	}
	if name == "list_warehouses" || name == "search_suppliers" {
		rows, ok := env.Data["list"].([]any)
		if !ok && env.Data["list"] != nil {
			return nil, errContract
		}
		env.Data = pageRows(rows, args)
	}
	if name == "compare_shop_performance" || name == "analyze_product_performance" {
		env.Data, err = dimensionPage(name, env.Data, args)
		if err != nil {
			return nil, err
		}
	}
	// The workbench summary is computed before its date/severity filters.
	// Do not present it as the count for this period or this particular shop.
	if name == "list_order_exceptions" && (q.Has("start") || q.Has("end") || q.Has("shopId") || q.Has("severity") || q.Has("exceptionType")) {
		delete(env.Data, "summary")
	}
	if name == "analyze_refund_reasons" {
		rows, _ := env.Data["list"].([]any)
		for _, raw := range rows {
			if row, ok := raw.(object); ok {
				reason, _ := row["reason"].(string)
				row["reasonCategory"] = refundCategory(reason)
			}
		}
	}
	if name == "list_shops" || name == "list_platform_capabilities" {
		rows, _ := env.Data["list"].([]any)
		for i, raw := range rows {
			row, _ := raw.(object)
			if name == "list_shops" {
				rows[i] = copyFields(row, "id platform shopName status currency")
			} else {
				rows[i] = copyFields(row, "name platform status capabilities")
			}
		}
	}
	if _, listed := env.Data["list"]; listed {
		delete(env.Data, "items")
	}
	// Task tools expose a status summary, never item prompts, results or copies of inputs.
	if name == "get_task_status" {
		summary := object{}
		for _, key := range strings.Fields("id status source successCount failedCount itemCount productCount imageCount resultProductId createdAt updatedAt") {
			if v, ok := env.Data[key]; ok {
				summary[key] = v
			}
		}
		return project(summary, 0), nil
	}
	safe := project(env.Data, 0)
	if len(safe) == 0 {
		return nil, errContract
	}
	annotateMoney(safe, "", -1, "")
	return safe, nil
}

// Project known DTO fields only. Never forward raw payloads, arbitrary metadata,
// contact/address fields, image URLs, free-form errors, internal notes or headers.
var scalarFields = func() map[string]bool {
	out := map[string]bool{}
	for _, k := range strings.Fields(`shopName key label reasonCategory unattributedCount verifiedUnits excessUnits unpriced knownContributionMinor estimatedProfitMinor estimatedMarginBps reasonCode amountMinor knownAmountMinor lineAmountMinor id name code title description source status result statusLabel resultLabel severity level enabled score canPublish warningCount errorCount group suggestion currency createdAt updatedAt
 page pageSize total totalPages productId productTitle productSkuId skuCode skuName price stock imageType publishStatus shopId platform publicationId
 warehouseId warehouseName warehouseCode supplierId supplierName supplierSkuId orderId orderNo purchaseOrderId purchaseOrderNo quantity receivedQuantity totalAmount totalAmountMinor totalCostMinor unitCostMinor
 paymentStatus fulfillmentStatus orderedAt paidAt shippedAt deliveredAt exceptionType sourceType sourceId type refundAmountMinor returnNo
 totalOpen skuUnmatched skuAmbiguous insufficientStock inventoryDeductFailed inventoryRestoreFailed inventorySyncFailed orderSyncPartialFailed
 availableStock warningStock safetyStock onHandStock reservedStock inTransitStock damagedStock sellableStock stockStatus reconciliationStatus inventoryScope
 changeType beforeStock afterStock delta inTransitTransfer pendingPurchase deficit suggestedQuantity minOrderQty leadTimeDays suggestionHash blockReasonCode
 analysisAsOf days risk outbound salesReturns refundRestores dailyOutbound averageOnHand turnover coverageDays projectedCoverageDays leadDemand leadGap referenceQuantity
 batchId resultProductId successCount failedCount itemCount pendingCount productCount imageCount
 mode calculatedAt formulaVersion verifiedRevenueMinor verifiedProfitMinor verifiedCount pendingCount marginBps grossMarginBps knownPendingRevenueMinor unknownRevenueCount completeBps
 productCost freight refund platformFee advertisingFee warehouseFee date asOf start end basis enterprise scale in out net confirmed paid open overdue unpaid dueCount lateCount dueAmount`) {
		out[k] = true
	}
	return out
}()

func project(in object, depth int) object {
	out := object{}
	if depth > 5 {
		return out
	}
	for k, v := range in {
		switch k {
		case "list", "issues", "checks", "items", "skus", "images", "supplierOptions", "overview", "currencies":
			if v == nil {
				out[k] = []object{}
				continue
			}
			if rows, ok := v.([]any); ok {
				safe := make([]object, 0, min(len(rows), 100))
				for _, r := range rows[:min(100, len(rows))] {
					if row, ok := r.(object); ok {
						safe = append(safe, project(row, depth+1))
					}
				}
				out[k] = safe
				if len(rows) > len(safe) {
					out[k+"Truncated"] = true
				}
			}
		case "health", "components", "revenue", "summary", "pagination", "analysis", "fees", "current", "previous", "incoming", "outgoing", "order", "product":
			if child, ok := v.(object); ok {
				out[k] = project(child, depth+1)
			}
		case "productCost", "freight", "refund", "platformFee", "advertisingFee", "warehouseFee":
			if child, ok := v.(object); ok {
				out[k] = project(child, depth+1)
			} else if _, ok := v.(json.Number); ok || v == nil {
				out[k] = v
			}
		case "alertTypes", "capabilities":
			if vs, ok := v.([]any); ok {
				values := []string{}
				for _, x := range vs {
					if item, ok := x.(string); ok {
						values = append(values, item)
					}
				}
				out[k] = values
			}
		case "gapCounts", "counts":
			if gaps, ok := v.(object); ok {
				safe := object{}
				for key, value := range gaps {
					if _, ok := value.(json.Number); ok {
						safe[key] = value
					}
				}
				out[k] = safe
			}
		default:
			if scalarFields[k] {
				switch v.(type) {
				case string, json.Number, int, bool, nil:
					out[k] = v
				}
			}
		}
	}
	return out
}
