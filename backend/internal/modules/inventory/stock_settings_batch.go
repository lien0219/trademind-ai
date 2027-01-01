package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/admin"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"github.com/trademind-ai/trademind/backend/internal/pkg/logging"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	f.Keyword = strings.ToLower(strings.TrimSpace(body.Keyword))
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
	slices.Sort(f.AlertTypes)
	f.AlertTypes = slices.Compact(f.AlertTypes)
	slices.SortFunc(f.ProductSKUIDs, compareStockID)
	return f, nil
}

func compareStockID(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }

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

var errStockScopeChanged = errors.New("inventory: selected SKU scope changed, refresh the preview")

// Use the caller transaction for both configuration and SKU selection.
func (s *Service) stockSettingsScope(ctx context.Context, tx *gorm.DB, f stockSettingsFilter, write bool) (*gorm.DB, int, error) {
	scoped := *s
	scoped.DB = tx
	if s.Settings != nil {
		config := *s.Settings
		config.DB = tx
		if write {
			if err := settings.LockInventoryPolicyForRead(tx); err != nil {
				return nil, 0, err
			}
			config.DB = tx.Clauses(clause.Locking{Strength: "SHARE"})
		}
		scoped.Settings = &config
	}
	pol, err := scoped.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return nil, 0, err
	}
	keys, err := scoped.stockSettingsKeys(ctx, f, pol)
	return keys, pol.StockSettingsBatchMax, err
}

func (s *Service) stockSettingsKeys(ctx context.Context, f stockSettingsFilter, pol inventoryAlertPolicy) (*gorm.DB, error) {
	q := AlertsListQuery{TenantID: f.TenantID, Keyword: f.Keyword, ProductID: f.ProductID, Platform: f.Platform, ShopID: f.ShopID, StockStatus: f.StockStatus, OnlyPublished: f.OnlyPublished, IncludeNormal: f.IncludeNormal, AllowedShopIDs: f.allowedShops}
	scope, err := listAlertScope(q)
	if err != nil {
		return nil, err
	}
	base := scope.match(ctx, s, q, pol, f.AlertTypes, true).Where("p.status <> ?", product.StatusArchived)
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
	// A global local-stock selection joins only the SKU and its parent.
	// The outer query still includes every binding in the digest.
	if f.singleRowPerSKU() {
		return base.Select("sk.id"), nil
	}
	return base.Select("DISTINCT sk.id"), nil
}

func (f stockSettingsFilter) singleRowPerSKU() bool {
	return f.allowedShops == nil && f.ShopID == nil && f.Platform == "" && !f.OnlyPublished && f.IncludeNormal && len(f.AlertTypes) == 0
}

func stockScopeQuery(tx, keys *gorm.DB, f stockSettingsFilter) *gorm.DB {
	// Preserve the unmodified ID query for UPDATE. The unscoped SKU/parent
	// join already has the complete row, including the row we need to lock.
	var skus *gorm.DB
	if f.singleRowPerSKU() {
		skus = keys.Session(&gorm.Session{})
	} else {
		skus = tx.Table("product_skus AS sk").Joins("JOIN (?) matched ON matched.id=sk.id", keys)
	}
	return stockScopeImages(tx, skus, f.TenantID)
}

func stockScopeImages(tx, skus *gorm.DB, tenantID int64) *gorm.DB {
	bindings := (alertScope{tenant: tenantID}).publications(tx).
		Joins("LEFT JOIN tenant_shop_inventory_overrides ov ON ov.tenant_id=pp.tenant_id AND ov.shop_id=pp.shop_id").
		Select("ps.id,ps.product_sku_id,pp.product_id,pp.shop_id,pp.id AS publication_id,ps.updated_at,pp.updated_at AS published_at,pp.platform,sh.status,sh.auth_status,ps.bind_status,ov.version,ov.warning_stock")
	return skus.Joins("LEFT JOIN (?) live ON live.product_sku_id=sk.id AND live.product_id=sk.product_id", bindings).
		Select("sk.id,sk.product_id,sk.warning_stock,sk.safety_stock,sk.updated_at,live.id,live.shop_id,live.publication_id,live.updated_at,live.published_at,live.platform,live.status,live.auth_status,live.bind_status,live.version,live.warning_stock").
		Order("sk.updated_at DESC,sk.id,live.id")
}

// Stream narrow, ordered keys. Only the requested page survives in memory.
// A SKU may have multiple live bindings. Include every binding in the digest
// but count the SKU once. The digest is a freshness check, never authorization.
func stockScopeDigest(query *gorm.DB, f stockSettingsFilter, actor *uuid.UUID, limit, page, size int) (string, int64, []uuid.UUID, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	shops := slices.Clone(f.allowedShops)
	slices.SortFunc(shops, compareStockID)
	shops = slices.Compact(shops)
	if err := enc.Encode([]any{f, shops, actor, limit}); err != nil {
		return "", 0, nil, err
	}
	rows, err := query.Rows()
	if err != nil {
		return "", 0, nil, err
	}
	defer rows.Close()
	var count int64
	var previous uuid.UUID
	ids := make([]uuid.UUID, 0, size)
	// Scan overwrites all fields, including NULLs. Encode synchronously before
	// the next row, keeping the original JSON arrays and binding order.
	var id, productID uuid.UUID
	var warning, safety, overrideVersion, override sql.NullInt64
	var state, auth, bindStatus sql.NullString
	var changed, binding, shop, publication, bound, published, platform sql.NullString
	fields := []any{&id, &productID, &warning, &safety, &changed, &binding, &shop, &publication, &bound, &published, &platform, &state, &auth, &bindStatus, &overrideVersion, &override}
	skuFields, bindingFields := fields[:5], fields[5:]
	ctx := query.Statement.Context
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return "", 0, nil, err
		}
		if err := rows.Scan(fields...); err != nil {
			return "", 0, nil, err
		}
		if count == 0 || id != previous {
			if count/int64(size) == int64(page-1) {
				ids = append(ids, id)
			}
			count++
			previous = id
			if err := enc.Encode(skuFields); err != nil {
				return "", 0, nil, err
			}
		}
		if binding.Valid {
			if err := enc.Encode(bindingFields); err != nil {
				return "", 0, nil, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", 0, nil, err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), count, ids, nil
}

func (s *Service) PreviewStockSettingsBatch(ctx context.Context, tenantID int64, body StockSettingsBatchPreviewBody) (*StockSettingsBatchPreviewResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	f, err := parseStockSettingsFilter(body)
	if err != nil {
		return nil, err
	}
	f.TenantID = tenantID
	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (*StockSettingsBatchPreviewResult, error) {
		keys, limit, err := s.stockSettingsScope(ctx, tx, f, false)
		if err != nil {
			return nil, err
		}
		page, ps := max(1, body.Page), body.PageSize
		if ps < 1 || ps > 100 {
			ps = 20
		}
		digest, total, ids, err := stockScopeDigest(stockScopeQuery(tx, keys, f), f, body.actor, limit, page, ps)
		if err != nil {
			return nil, err
		}
		result := &StockSettingsBatchPreviewResult{BatchMaxSize: limit, ScopeDigest: digest, MatchedCount: total, SampleSKUs: []StockSettingsSampleSKU{}, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}
		if len(ids) > 0 {
			var scans []alertSKUScan
			if err := tx.Table("product_skus sk").Joins("JOIN products p ON p.id=sk.product_id AND p.tenant_id=?", tenantID).
				Where("sk.id IN ?", repository.UUIDSet(tx, ids)).Select("sk.id,sk.product_id,sk.sku_code,p.title AS product_title").Order("sk.updated_at DESC,sk.id").Scan(&scans).Error; err != nil {
				return nil, err
			}
			for _, r := range scans {
				result.SampleSKUs = append(result.SampleSKUs, StockSettingsSampleSKU{ProductID: r.ProductID, ProductSKUID: r.ID, SKUCode: r.SKUCode, ProductTitle: r.ProductTitle})
			}
		}
		return result, nil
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
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	f, err := parseStockSettingsFilter(body.StockSettingsBatchPreviewBody)
	if err != nil {
		return nil, err
	}
	f.TenantID = tenantID
	if stockSettingsNeedsConfirmAll(f) && !body.ConfirmAll {
		return nil, fmt.Errorf("缺少筛选条件且包含全部 SKU：将 confirmAll=true 后方可执行")
	}
	var matched, updatedCnt int64
	var summary string
	txErr := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if body.tokenVersion != nil {
			if err := lockStockOperator(tx, admin, *body.tokenVersion); err != nil {
				return err
			}
		}
		keys, maxN, err := s.stockSettingsScope(ctx, tx, f, true)
		if err != nil {
			return err
		}
		locked := stockScopeQuery(tx, keys, f).Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "sk"}})
		digest, total, ids, err := stockScopeDigest(locked, f, admin, maxN, 1, 5)
		if err != nil {
			return err
		}
		matched = total
		if (len(f.ProductSKUIDs) > 0 && matched != int64(len(f.ProductSKUIDs))) || (body.ScopeDigest != "" && body.ScopeDigest != digest) {
			return errStockScopeChanged
		}
		if matched == 0 {
			return fmt.Errorf("没有匹配的 SKU，请调整筛选条件")
		}
		if int64(maxN) < matched && !body.ConfirmLarge {
			return fmt.Errorf("匹配 SKU 数（%d）超过单次上限（%d），请确认后设置 confirmLarge=true 后重试", matched, maxN)
		}
		updates := product.StockThresholdUpdates(body.WarningStock, body.SafetyStock)
		if tx.Dialector.Name() == "postgres" {
			// READ COMMITTED lets the audit writer see the latest predecessor
			// after waiting for its partition lock. The UPDATE can therefore
			// see a different set of bindings than the locked scan. Verify its
			// actual IDs against the pre-update images in the same statement.
			images := stockScopeImages(tx, tx.Table("product_skus AS sk").Joins("JOIN changed ON changed.id=sk.id"), tenantID)
			query := tx.Raw("WITH changed AS (UPDATE product_skus ? WHERE id IN (?) RETURNING id) ?",
				clause.Assignments(updates), keys, images)
			actual, n, _, err := stockScopeDigest(query, f, admin, maxN, 1, 1)
			if err != nil {
				return err
			}
			if actual != digest {
				return errStockScopeChanged
			}
			updatedCnt = n
		} else {
			r := tx.Model(&product.ProductSKU{}).Where("id IN (?)", keys).Updates(updates)
			if r.Error != nil {
				return r.Error
			}
			updatedCnt = r.RowsAffected
		}
		if updatedCnt != matched {
			return errStockScopeChanged
		}
		summary = formatStockSettingsOpSummary(matched, updatedCnt, body.WarningStock, body.SafetyStock, f, f.AlertTypes)
		if s.OpLog != nil {
			return s.OpLog.WriteTxContext(ctx, tx, operationlog.WriteOpts{TenantID: tenantID, AdminUserID: admin,
				RequestID: logging.RequestIDFromContext(ctx), Action: "inventory.stock_alert.batch_update", Resource: "product_sku", ResourceID: "batch", Status: "success",
				Message: clampStr(fmt.Sprintf("%s batchMaxSize=%d sampleSkuIds=%s", summary, maxN, truncateUUIDList(ids, 5)), 2000)})
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if txErr != nil {
		return nil, txErr
	}
	return &StockSettingsBatchUpdateResult{
		MatchedCount: matched,
		UpdatedCount: updatedCnt,
		Summary:      summary,
	}, nil
}

// Role and store grant mutations bump the authenticated user's version. Do
// not use a request-cached principal after a concurrent revocation commits.
func lockStockOperator(tx *gorm.DB, actor *uuid.UUID, version int) error {
	if actor == nil || version <= 0 {
		return errStockScopeChanged
	}
	var user admin.AdminUser
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("id").
		Where("id=? AND token_version=? AND status=?", *actor, version, admin.StatusActive).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errStockScopeChanged
	}
	return err
}
