package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

type stockSettingsFilter struct {
	allowedShops  []uuid.UUID
	TenantID      int64
	ProductID     *uuid.UUID
	ProductSKUIDs []uuid.UUID
	Platform      string
	ShopID        *uuid.UUID
	Keyword       string
	StockStatus   string
	AlertTypes    []string
	OnlyPublished bool
	IncludeNormal bool
}

func parseUUIDPtr(s string) (*uuid.UUID, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("invalid uuid")
	}
	if u == uuid.Nil {
		return nil, fmt.Errorf("invalid uuid")
	}
	return &u, nil
}

func parseStockSettingsFilter(body StockSettingsBatchPreviewBody) (stockSettingsFilter, error) {
	f := stockSettingsFilter{allowedShops: body.allowedShops}
	pid, err := parseUUIDPtr(body.ProductID)
	if err != nil {
		return f, fmt.Errorf("invalid productId")
	}
	f.ProductID = pid
	sid, err := parseUUIDPtr(body.ShopID)
	if err != nil {
		return f, fmt.Errorf("invalid shopId")
	}
	f.ShopID = sid
	f.Platform = strings.TrimSpace(strings.ToLower(body.Platform))
	f.Keyword = strings.TrimSpace(body.Keyword)
	f.StockStatus = strings.TrimSpace(body.StockStatus)
	switch f.StockStatus {
	case "", product.StockStatusNormal, product.StockStatusLowStock, product.StockStatusBelowSafetyStock, product.StockStatusOutOfStock:
	default:
		return f, fmt.Errorf("invalid stockStatus")
	}
	f.OnlyPublished = body.OnlyPublished
	f.IncludeNormal = body.IncludeNormal
	for _, raw := range body.AlertTypes {
		t := strings.TrimSpace(strings.ToLower(raw))
		if !explicitAlertFilter(t) {
			return f, fmt.Errorf("invalid alertType")
		}
		f.AlertTypes = append(f.AlertTypes, t)
	}
	seen := map[uuid.UUID]bool{}
	for _, raw := range body.ProductSKUIDs {
		u, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return f, fmt.Errorf("invalid productSkuIds entry")
		}
		if u == uuid.Nil {
			return f, fmt.Errorf("invalid productSkuIds entry")
		}
		if !seen[u] {
			f.ProductSKUIDs = append(f.ProductSKUIDs, u)
			seen[u] = true
		}
	}
	return f, nil
}

func stockSettingsNeedsConfirmAll(f stockSettingsFilter) bool {
	if len(f.ProductSKUIDs) > 0 {
		return false
	}
	if f.ProductID != nil && *f.ProductID != uuid.Nil {
		return false
	}
	if strings.TrimSpace(f.Platform) != "" {
		return false
	}
	if f.ShopID != nil && *f.ShopID != uuid.Nil {
		return false
	}
	if strings.TrimSpace(f.Keyword) != "" {
		return false
	}
	if strings.TrimSpace(f.StockStatus) != "" {
		return false
	}
	if f.OnlyPublished {
		return false
	}
	if len(f.AlertTypes) > 0 {
		return false
	}
	if !f.IncludeNormal {
		return false
	}
	return true
}

func (s *Service) stockSettingsBatchMax(ctx context.Context) int {
	max := 500
	if s == nil || s.Settings == nil {
		return max
	}
	m, err := s.Settings.PlainByGroup(ctx, 0, "inventory")
	if err != nil {
		return max
	}
	if v := strings.TrimSpace(m["inventory_stock_settings_batch_max_size"]); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 5000 {
			return n
		}
	}
	return max
}

func (s *Service) stockSettingsKeys(ctx context.Context, f stockSettingsFilter, pol inventoryAlertPolicy) (*gorm.DB, error) {
	q := AlertsListQuery{TenantID: f.TenantID, Keyword: f.Keyword, ProductID: f.ProductID, Platform: f.Platform, ShopID: f.ShopID, StockStatus: f.StockStatus, OnlyPublished: f.OnlyPublished, IncludeNormal: f.IncludeNormal, AllowedShopIDs: f.allowedShops}
	scope, err := listAlertScope(q)
	if err != nil {
		return nil, err
	}
	base := scope.match(ctx, s, q, pol, f.AlertTypes, true)
	if len(f.ProductSKUIDs) > 0 {
		base = base.Where("sk.id IN ?", repository.UUIDSet(base, f.ProductSKUIDs))
	}
	// These are global SKU settings. A listing outside the selected scope
	// cannot be updated indirectly. Shop overrides remain untouched.
	if scope.shops != nil || scope.platform != "" {
		other := (alertScope{tenant: f.TenantID}).publications(s.DB.WithContext(ctx)).Select("1").Where("ps.product_sku_id=sk.id AND pp.product_id=sk.product_id")
		var outside []string
		var args []any
		if scope.shops != nil {
			outside = append(outside, "pp.shop_id NOT IN ?")
			args = append(args, repository.UUIDSet(base, scope.shops))
			if len(f.ProductSKUIDs) > 0 {
				outside = append(outside, "pp.shop_id<>b.shop_id")
			}
		}
		if scope.platform != "" {
			outside = append(outside, "LOWER(pp.platform)<>?")
			args = append(args, scope.platform)
		}
		base = base.Where("NOT EXISTS (?)", other.Where("("+strings.Join(outside, " OR ")+")", args...))
	}
	return base.Select("DISTINCT sk.id"), nil
}

// PreviewStockSettingsBatch returns matched SKU count and a page of sample rows.
func (s *Service) PreviewStockSettingsBatch(ctx context.Context, tenantID int64, body StockSettingsBatchPreviewBody) (*StockSettingsBatchPreviewResult, error) {
	f, err := parseStockSettingsFilter(body)
	if err != nil {
		return nil, err
	}
	f.TenantID = tenantID
	pol, err := s.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return nil, err
	}
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (*StockSettingsBatchPreviewResult, error) {
		scoped := *s
		scoped.DB = tx
		base, err := scoped.stockSettingsKeys(ctx, f, pol)
		if err != nil {
			return nil, err
		}
		page, ps := body.Page, body.PageSize
		if page < 1 {
			page = 1
		}
		if ps < 1 || ps > 100 {
			ps = 20
		}
		var total int64
		if err := tx.Raw("SELECT COUNT(*) FROM (?) matched", base).Scan(&total).Error; err != nil {
			return nil, err
		}
		if total == 0 || int64(page-1) > (total-1)/int64(ps) {
			return &StockSettingsBatchPreviewResult{MatchedCount: total, SampleSKUs: []StockSettingsSampleSKU{}, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}, nil
		}
		offset := (page - 1) * ps
		var scans []alertSKUScan
		if err := base.Select("DISTINCT sk.id,sk.updated_at,sk.product_id,sk.sku_code,p.title AS product_title").Order("sk.updated_at DESC,sk.id").Offset(offset).Limit(ps).Scan(&scans).Error; err != nil {
			return nil, err
		}
		out := make([]StockSettingsSampleSKU, 0, len(scans))
		for _, r := range scans {
			out = append(out, StockSettingsSampleSKU{
				ProductID:    r.ProductID,
				ProductSKUID: r.ID,
				SKUCode:      r.SKUCode,
				ProductTitle: r.ProductTitle,
			})
		}
		return &StockSettingsBatchPreviewResult{
			MatchedCount: total,
			SampleSKUs:   out,
			Page:         page,
			PageSize:     ps,
			TotalPages:   pagesOf(total, ps),
		}, nil
	})
}

func truncateUUIDList(ids []uuid.UUID, max int) string {
	if max <= 0 {
		max = 5
	}
	if len(ids) == 0 {
		return ""
	}
	n := len(ids)
	if n > max {
		n = max
	}
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		s := ids[i].String()
		if len(s) > 12 {
			s = s[:8] + "…"
		}
		parts = append(parts, s)
	}
	out := strings.Join(parts, ",")
	if len(ids) > max {
		out += fmt.Sprintf("…+%d", len(ids)-max)
	}
	return out
}

func formatStockSettingsOpSummary(matched, updated int64, w, s int, f stockSettingsFilter, alertTypes []string) string {
	var pid string
	if f.ProductID != nil {
		pid = f.ProductID.String()
	}
	var shop string
	if f.ShopID != nil {
		shop = f.ShopID.String()
	}
	return fmt.Sprintf(
		"matchedCount=%d updatedCount=%d warningStock=%d safetyStock=%d productId=%s platform=%s shopId=%s stockStatus=%s alertTypes=%s",
		matched, updated, w, s, pid, f.Platform, shop, f.StockStatus, strings.Join(alertTypes, ","),
	)
}

// BatchUpdateStockSettings updates warning_stock / safety_stock / stock_status only for matched SKUs.
func (s *Service) BatchUpdateStockSettings(ctx context.Context, tenantID int64, body StockSettingsBatchUpdateBody, admin *uuid.UUID) (*StockSettingsBatchUpdateResult, error) {
	if err := product.ValidateSKUStockThresholds(body.WarningStock, body.SafetyStock); err != nil {
		return nil, err
	}
	if !body.Confirm {
		return nil, fmt.Errorf("需要确认：将 confirm 设为 true 后重试")
	}
	f, err := parseStockSettingsFilter(body.StockSettingsBatchPreviewBody)
	if err != nil {
		return nil, err
	}
	f.TenantID = tenantID
	if stockSettingsNeedsConfirmAll(f) && !body.ConfirmAll {
		return nil, fmt.Errorf("缺少筛选条件且包含全部 SKU：将 confirmAll=true 后方可执行")
	}
	pol, err := s.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return nil, err
	}
	maxN := s.stockSettingsBatchMax(ctx)
	var matched, updatedCnt int64
	var ids []uuid.UUID
	txErr := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scoped := *s
		scoped.DB = tx
		keys, err := scoped.stockSettingsKeys(ctx, f, pol)
		if err != nil {
			return err
		}
		if err := tx.Raw("SELECT COUNT(*) FROM (?) matched", keys).Scan(&matched).Error; err != nil {
			return err
		}
		if len(f.ProductSKUIDs) > 0 && matched != int64(len(f.ProductSKUIDs)) {
			return fmt.Errorf("inventory: selected SKU scope changed, refresh the preview")
		}
		if matched == 0 {
			return fmt.Errorf("没有匹配的 SKU，请调整筛选条件")
		}
		if int64(maxN) < matched && !body.ConfirmLarge {
			return fmt.Errorf("匹配 SKU 数（%d）超过单次上限（%d），请确认后设置 confirmLarge=true 后重试", matched, maxN)
		}
		var sample []struct{ ID uuid.UUID }
		if err := tx.Raw("SELECT id FROM (?) matched ORDER BY id LIMIT 5", keys).Scan(&sample).Error; err != nil {
			return err
		}
		for _, row := range sample {
			ids = append(ids, row.ID)
		}
		r := tx.Model(&product.ProductSKU{}).Where("id IN (?)", keys).
			Updates(product.StockThresholdUpdates(body.WarningStock, body.SafetyStock))
		if r.Error != nil {
			return r.Error
		}
		updatedCnt = r.RowsAffected
		if updatedCnt != matched {
			return fmt.Errorf("inventory: changed stock settings scope")
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if txErr != nil {
		return nil, txErr
	}

	summary := formatStockSettingsOpSummary(matched, updatedCnt, body.WarningStock, body.SafetyStock, f, f.AlertTypes)
	sample := truncateUUIDList(ids, 5)
	opMsg := summary + " sampleSkuIds=" + sample
	if s.OpLog != nil {
		s.syncAudit(ctx, operationlog.WriteOpts{TenantID: tenantID,
			AdminUserID: admin,
			Action:      "inventory.stock_alert.batch_update",
			Resource:    "product_sku",
			ResourceID:  "batch",
			Status:      "success",
			Message:     clampStr(opMsg, 2000),
		})
	}
	return &StockSettingsBatchUpdateResult{
		MatchedCount: matched,
		UpdatedCount: updatedCnt,
		Summary:      summary,
	}, nil
}
