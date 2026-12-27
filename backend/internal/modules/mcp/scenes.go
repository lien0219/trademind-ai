package mcp

import (
	"context"

	"fmt"
	"sort"
	"strings"
	"time"
)

func copyFields(src object, names string) object {
	dst := object{}
	for _, k := range strings.Fields(names) {
		if v, ok := src[k]; ok {
			dst[k] = v
		}
	}
	return dst
}

func paging(args object) (int, int) {
	page, size := 1, 20
	if v, ok := args["page"].(float64); ok {
		page = int(v)
	}
	if v, ok := args["pageSize"].(float64); ok {
		size = int(v)
	}
	return page, size
}

func pageRows(rows []any, args object) object {
	page, size := paging(args)
	start := min(len(rows), (page-1)*size)
	return object{"list": rows[start:min(start+size, len(rows))], "page": page, "pageSize": size, "total": len(rows), "totalPages": (len(rows) + size - 1) / size}
}

// Financial aggregates come directly from the existing verified analysis, not
// from summing a page of orders. Never expose constituent IDs or private notes.
func dimensionPage(name string, data, args object) (object, error) {
	dim := "shop"
	if name == "analyze_product_performance" {
		dim = "product"
	}
	groups, ok := data["groups"].(object)
	if !ok {
		return nil, errContract
	}
	rows, ok := groups[dim].([]any)
	if !ok {
		return nil, errContract
	}
	out := pageRows(rows, args)
	out["calculatedAt"] = data["calculatedAt"]
	out["formulaVersion"] = data["formulaVersion"]
	for _, raw := range out["list"].([]any) {
		row, ok := raw.(object)
		if !ok {
			return nil, errContract
		}
		ids, _ := row["unattributedOrderIds"].([]any)
		row["unattributedCount"] = len(ids)
	}
	return out, nil
}

func refundCategory(reason string) string {
	text := strings.ToLower(reason)
	for _, item := range []struct {
		category string
		words    []string
	}{
		{"delivery", []string{"物流", "未收到", "丢件", "late delivery", "not received"}},
		{"quality", []string{"质量", "损坏", "破损", "damaged", "defective"}},
		{"mismatch", []string{"不符", "发错", "wrong item", "not as described"}},
		{"size", []string{"尺码", "尺寸", "size"}},
		{"changed_mind", []string{"不想要", "无理由", "changed mind"}},
	} {
		for _, word := range item.words {
			if strings.Contains(text, word) {
				return item.category
			}
		}
	}
	return "unclassified"
}

func (s *Server) scenario(ctx context.Context, t tool, args object) (object, error) {
	page := copyFields(args, "page pageSize")
	switch t.Name {
	case "get_daily_business_report":
		date, _ := time.Parse(time.DateOnly, args["date"].(string))
		period := object{"start": date.Format(time.RFC3339), "end": date.Add(24*time.Hour - time.Microsecond).Format(time.RFC3339Nano)}
		profit, err := s.read(ctx, "get_profit_analysis", period)
		if err != nil {
			return nil, err
		}
		period["pageSize"] = 1
		ex, err := s.read(ctx, "list_order_exceptions", period)
		if err != nil {
			return nil, err
		}
		return object{"date": args["date"], "timezone": "UTC", "profit": profit, "exceptions": copyFields(ex, "total")}, nil
	case "diagnose_product_listing":
		checks, err := s.read(ctx, t.steps[0], args)
		if err != nil {
			return nil, err
		}
		listings, err := s.read(ctx, t.steps[1], copyFields(args, "id"))
		if err != nil {
			return nil, err
		}
		return object{"readiness": checks, "publications": listings}, nil
	case "analyze_inventory_health", "analyze_slow_moving_stock", "get_operation_priorities":
		q := copyFields(args, "warehouseId page pageSize analysisDays")
		if t.Name == "analyze_slow_moving_stock" {
			q["analysisDays"] = 90
			q["risk"] = "slow_moving"
		}
		if t.Name == "analyze_inventory_health" {
			q["health"] = 1
		}
		if t.Name == "get_operation_priorities" {
			q["analysisDays"] = 30
			q["risk"] = "lead_shortfall"
		}
		coverage, err := s.read(ctx, "get_inventory_turnover", q)
		if err != nil {
			return nil, err
		}
		if t.Name != "get_operation_priorities" {
			return coverage, nil
		}
		page["handled"] = false
		page["ignored"] = false
		ex, err := s.read(ctx, "list_order_exceptions", page)
		if err != nil {
			return nil, err
		}
		return object{"openExceptions": ex, "leadShortfalls": coverage, "scope": "page"}, nil
	case "generate_purchase_plan":
		q := copyFields(args, "warehouseId keyword page pageSize")
		q["status"] = "actionable"
		data, err := s.read(ctx, t.steps[0], q)
		if err != nil {
			return nil, err
		}
		buckets := map[string][]object{}
		rows, ok := data["list"].([]object)
		if !ok {
			return nil, errContract
		}
		for _, row := range rows {
			if row["status"] != "actionable" || row["supplierId"] == nil || row["currency"] == nil {
				return nil, errContract
			}
			k := fmt.Sprint(row["supplierId"], "/", row["currency"])
			buckets[k] = append(buckets[k], row)
		}
		keys := make([]string, 0, len(buckets))
		for k := range buckets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		groups := []object{}
		for _, k := range keys {
			items := buckets[k]
			groups = append(groups, object{"supplierId": items[0]["supplierId"], "currency": items[0]["currency"], "items": items})
		}
		delete(data, "list")
		data["groups"] = groups
		data["scope"] = "page"
		return data, nil
	case "analyze_refund_reasons":
		// Classify at the projection boundary, never return raw customer text.
		data, err := s.read(ctx, t.Name, args)
		if err != nil {
			return nil, err
		}
		counts, states := map[string]int{}, map[string]int{}
		rows, ok := data["list"].([]object)
		if !ok {
			return nil, errContract
		}
		for _, row := range rows {
			k, _ := row["reasonCategory"].(string)
			counts[k]++
			status, _ := row["status"].(string)
			states[status]++
		}
		delete(data, "list")
		data["categories"] = counts
		data["statuses"] = states
		data["scope"] = "page_heuristic"
		return data, nil
	}
	return nil, invalid
}
