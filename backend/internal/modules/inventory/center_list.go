package inventory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/productpublish"
	"github.com/trademind-ai/trademind/backend/internal/pkg/pagination"
	"github.com/trademind-ai/trademind/backend/internal/pkg/repository"
	"gorm.io/gorm"
)

// Center bind / sync summary labels for admin UI (Chinese-facing keys).
const (
	CenterBindBound     = "bound"
	CenterBindUnbound   = "unbound"
	CenterBindAmbiguous = "ambiguous"
	CenterBindNone      = "none"
	CenterSyncSuccess   = "success"
	CenterSyncFailed    = "failed"
	CenterSyncPending   = "pending"
	CenterSyncRunning   = "running"
	CenterSyncBlocked   = "blocked"
	CenterSyncDisabled  = "disabled"
	CenterSyncNone      = "none"
	CenterSyncPartial   = "partial_success"
)

// CenterListQuery filters GET /inventory (inventory center hub).
type CenterListQuery struct {
	AllowedShopIDs []uuid.UUID
	TenantID       int64
	Keyword        string
	ProductID      *uuid.UUID
	ProductSKUID   *uuid.UUID
	Platform       string
	ShopID         *uuid.UUID
	StockStatus    string
	AlertStatus    string
	SKUBindStatus  string
	SyncStatus     string
	WarehouseID    *uuid.UUID
	HasException   bool
	Page           int
	PageSize       int
	Cursor         string
	Limit          int
	UseCursor      bool
}

// InventoryCenterEntry is one SKU row in the inventory center list.
type InventoryCenterEntry struct {
	InventoryAlertEntry
	ProjectionStock       int        `json:"projectionStock"`
	InventoryScope        string     `json:"inventoryScope"`
	WarehouseID           *uuid.UUID `json:"warehouseId,omitempty"`
	WarehouseCode         string     `json:"warehouseCode,omitempty"`
	WarehouseName         string     `json:"warehouseName,omitempty"`
	OnHandStock           int        `json:"onHandStock"`
	ReservedStock         int        `json:"reservedStock"`
	InTransitStock        int        `json:"inTransitStock"`
	DamagedStock          int        `json:"damagedStock"`
	SellableStock         int        `json:"sellableStock"`
	AvailableStock        int        `json:"availableStock"`
	WarehouseBalanceCount int        `json:"warehouseBalanceCount"`
	ReconciliationStatus  string     `json:"reconciliationStatus"`
	SKUBindStatus         string     `json:"skuBindStatus"`
	PlatformSyncStatus    string     `json:"platformSyncStatus"`
	LastDeductAt          *time.Time `json:"lastDeductAt,omitempty"`
	ExceptionCount        int        `json:"exceptionCount"`
	AffectedOrderCount    int        `json:"affectedOrderCount"`
}

// CenterListResult paginates center rows.
type CenterListResult struct {
	Items      []InventoryCenterEntry `json:"list"`
	Total      int64                  `json:"total"`
	Page       int                    `json:"page"`
	PageSize   int                    `json:"pageSize"`
	TotalPages int                    `json:"totalPages"`
	Limit      int                    `json:"limit"`
	NextCursor string                 `json:"nextCursor,omitempty"`
	HasMore    bool                   `json:"hasMore"`
}

func inventoryCenterCursorScope(q CenterListQuery) (string, string) {
	shopScope := ""
	if q.ShopID != nil && *q.ShopID != uuid.Nil {
		shopScope = q.ShopID.String()
	}
	filters := map[string]any{
		"tenantId":      q.TenantID,
		"shopId":        shopScope,
		"keyword":       q.Keyword,
		"productId":     q.ProductID,
		"productSkuId":  q.ProductSKUID,
		"platform":      q.Platform,
		"stockStatus":   q.StockStatus,
		"alertStatus":   q.AlertStatus,
		"skuBindStatus": q.SKUBindStatus,
		"syncStatus":    q.SyncStatus,
		"warehouseId":   q.WarehouseID,
		"hasException":  q.HasException,
		"sort":          "updated_at_desc_id_desc",
	}
	if q.AllowedShopIDs != nil {
		shops := make([]string, len(q.AllowedShopIDs))
		for i, id := range q.AllowedShopIDs {
			shops[i] = id.String()
		}
		sort.Strings(shops)
		filters["allowedShopIds"] = shops
	}
	return pagination.Fingerprint(filters), shopScope
}

const (
	centerInventoryScopeGlobal    = "global"
	centerInventoryScopeWarehouse = "warehouse"
)

type centerWarehouseFact struct {
	ProductSKUID  uuid.UUID `gorm:"column:product_sku_id"`
	WarehouseCode string    `gorm:"column:warehouse_code"`
	WarehouseName string    `gorm:"column:warehouse_name"`
	OnHand        int       `gorm:"column:on_hand"`
	Reserved      int       `gorm:"column:reserved"`
	InTransit     int       `gorm:"column:in_transit"`
	Damaged       int       `gorm:"column:damaged"`
	Sellable      int       `gorm:"column:sellable"`
	Available     int       `gorm:"column:available"`
	BalanceCount  int       `gorm:"column:balance_count"`
}

func centerAvailableStockSQL(warehouseID *uuid.UUID) (string, []any) {
	where := "wsb.tenant_id = ? AND wsb.product_sku_id = sk.id"
	args := []any{}
	if warehouseID != nil && *warehouseID != uuid.Nil {
		where += " AND wsb.warehouse_id = ?"
		args = append(args, *warehouseID)
	}
	return `COALESCE((
		SELECT SUM(CASE
			WHEN wsb.on_hand - wsb.reserved - wsb.damaged > 0
			THEN wsb.on_hand - wsb.reserved - wsb.damaged
			ELSE 0 END)
		FROM warehouse_stock_balances wsb
		WHERE ` + where + `
	), 0)`, args
}

func applyCenterStockStatusFilter(tx *gorm.DB, tenantID int64, warehouseID *uuid.UUID, status, warning string) *gorm.DB {
	expr, scopeArgs := centerAvailableStockSQL(warehouseID)
	args := append([]any{tenantID}, scopeArgs...)
	// Classify against a single warehouse SUM, even when checking two
	// thresholds. Use NUMERIC for the exclusive integer lower bound.
	const safety = "COALESCE(sk.safety_stock,0)"
	switch strings.TrimSpace(status) {
	case product.StockStatusOutOfStock:
		return tx.Where(expr+" <= 0", args...)
	case product.StockStatusBelowSafetyStock:
		return tx.Where(expr+" BETWEEN 1 AND "+safety, args...)
	case product.StockStatusLowStock:
		return tx.Where(expr+" BETWEEN (CASE WHEN "+safety+">0 THEN CAST(sk.safety_stock AS NUMERIC)+1 ELSE 1 END) AND "+warning, args...)
	case product.StockStatusNormal:
		return tx.Where(expr+" > CASE WHEN "+warning+">"+safety+" AND "+warning+">0 THEN "+warning+" WHEN "+safety+">0 THEN sk.safety_stock ELSE 0 END", args...)
	default:
		return tx
	}
}

func (s *Service) loadCenterWarehouseFacts(ctx context.Context, tenantID int64, skuIDs []uuid.UUID, warehouseID *uuid.UUID) (map[uuid.UUID]centerWarehouseFact, error) {
	out := map[uuid.UUID]centerWarehouseFact{}
	if len(skuIDs) == 0 {
		return out, nil
	}
	query := s.DB.WithContext(ctx).Table("warehouse_stock_balances AS wsb").
		Select(`wsb.product_sku_id,
			COALESCE(SUM(wsb.on_hand), 0) AS on_hand,
			COALESCE(SUM(wsb.reserved), 0) AS reserved,
			COALESCE(SUM(wsb.in_transit), 0) AS in_transit,
			COALESCE(SUM(wsb.damaged), 0) AS damaged,
			COALESCE(SUM(CASE WHEN wsb.on_hand > wsb.damaged THEN wsb.on_hand - wsb.damaged ELSE 0 END), 0) AS sellable,
			COALESCE(SUM(CASE WHEN wsb.on_hand - wsb.reserved - wsb.damaged > 0 THEN wsb.on_hand - wsb.reserved - wsb.damaged ELSE 0 END), 0) AS available,
			COUNT(*) AS balance_count`).
		Where("wsb.tenant_id = ? AND wsb.product_sku_id IN ?", tenantID, skuIDs)
	if warehouseID != nil && *warehouseID != uuid.Nil {
		query = query.Select(`wsb.product_sku_id, MAX(w.code) AS warehouse_code, MAX(w.name) AS warehouse_name,
			COALESCE(SUM(wsb.on_hand), 0) AS on_hand,
			COALESCE(SUM(wsb.reserved), 0) AS reserved,
			COALESCE(SUM(wsb.in_transit), 0) AS in_transit,
			COALESCE(SUM(wsb.damaged), 0) AS damaged,
			COALESCE(SUM(CASE WHEN wsb.on_hand > wsb.damaged THEN wsb.on_hand - wsb.damaged ELSE 0 END), 0) AS sellable,
			COALESCE(SUM(CASE WHEN wsb.on_hand - wsb.reserved - wsb.damaged > 0 THEN wsb.on_hand - wsb.reserved - wsb.damaged ELSE 0 END), 0) AS available,
			COUNT(*) AS balance_count`).
			Joins("JOIN warehouses w ON w.id = wsb.warehouse_id AND w.tenant_id = ?", tenantID).
			Where("wsb.warehouse_id = ?", *warehouseID)
	}
	var rows []centerWarehouseFact
	if err := query.Group("wsb.product_sku_id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load inventory center warehouse facts: %w", err)
	}
	for _, row := range rows {
		out[row.ProductSKUID] = row
	}
	return out, nil
}

func centerReconciliationStatus(projection int, fact centerWarehouseFact) string {
	if projection < 0 {
		return reconciliationMismatch
	}
	if fact.BalanceCount == 0 {
		return reconciliationUnmigrated
	}
	if projection == fact.Sellable {
		return reconciliationMatched
	}
	return reconciliationMismatch
}

func aggregateBindStatus(pubs []pubJoinScan) string {
	if len(pubs) == 0 {
		return CenterBindNone
	}
	hasBound := false
	hasAmbiguous := false
	hasUnbound := false
	for _, p := range pubs {
		bs := strings.TrimSpace(strings.ToLower(p.BindStatus))
		ext := strings.TrimSpace(p.ExternalSKUID)
		switch bs {
		case productpublish.BindStatusAmbiguous:
			hasAmbiguous = true
		case productpublish.BindStatusBound:
			if ext != "" {
				hasBound = true
			} else {
				hasUnbound = true
			}
		default:
			if ext == "" {
				hasUnbound = true
			}
		}
	}
	if hasAmbiguous {
		return CenterBindAmbiguous
	}
	if hasUnbound {
		return CenterBindUnbound
	}
	if hasBound {
		return CenterBindBound
	}
	return CenterBindUnbound
}

func aggregateSyncStatus(pubs []pubJoinScan, taskByPub map[uuid.UUID]latestTaskScan, bindSt string) string {
	if bindSt == CenterBindUnbound || bindSt == CenterBindAmbiguous {
		return CenterSyncBlocked
	}
	if len(pubs) == 0 {
		return CenterSyncNone
	}
	hasFailed := false
	hasPending := false
	hasRunning := false
	hasSuccess := false
	for _, p := range pubs {
		t, ok := taskByPub[p.PublicationSKUID]
		if !ok {
			continue
		}
		switch strings.TrimSpace(strings.ToLower(t.Status)) {
		case StatusFailed:
			hasFailed = true
		case StatusPending:
			hasPending = true
		case StatusRunning:
			hasRunning = true
		case StatusSuccess:
			hasSuccess = true
		}
	}
	if hasRunning {
		return CenterSyncRunning
	}
	if hasPending {
		return CenterSyncPending
	}
	if hasFailed && hasSuccess {
		return CenterSyncPartial
	}
	if hasFailed {
		return CenterSyncFailed
	}
	if hasSuccess {
		return CenterSyncSuccess
	}
	return CenterSyncNone
}

// All three enrichments share the same store-filtered order population.
type centerActivity struct {
	SKU              uuid.UUID
	Last             *repository.ReadTime
	Orders, Failures int
}

func (a alertScope) restrict(tx *gorm.DB, alias string) *gorm.DB {
	if a.shops != nil {
		tx = tx.Where(alias+".shop_id IN ?", repository.UUIDSet(tx, a.shops))
	}
	if a.platform != "" {
		tx = tx.Where("LOWER("+alias+".platform)=?", a.platform)
	}
	return tx
}

func (a alertScope) effects(db *gorm.DB) *gorm.DB {
	tx := db.Table("order_inventory_effects e").Where("e.tenant_id=?", a.tenant)
	if a.shops != nil || a.platform != "" {
		tx = a.restrict(tx.Joins("JOIN orders o ON o.id=e.order_id AND o.tenant_id=e.tenant_id AND o.deleted_at IS NULL"), "o")
	}
	return tx
}

func (a alertScope) activity(db *gorm.DB, ids []uuid.UUID) (map[uuid.UUID]centerActivity, error) {
	result := map[uuid.UUID]centerActivity{}
	if len(ids) == 0 {
		return result, nil
	}
	var rows []centerActivity
	if db.Dialector.Name() != "sqlite" || db.Migrator().HasTable(&OrderInventoryEffect{}) {
		err := a.effects(db).Select("e.product_sku_id AS sku,MAX(CASE WHEN e.effect_type='deduct' THEN e.created_at END) AS last,COUNT(DISTINCT e.order_id) AS orders,COUNT(CASE WHEN e.status='failed' THEN 1 END) AS failures").Where("e.product_sku_id IN ?", ids).Group("e.product_sku_id").Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			result[r.SKU] = r
		}
	}
	rows = nil
	err := a.restrict(db.Table("inventory_sync_tasks t"), "t").Select("t.product_sku_id AS sku,COUNT(*) AS failures").Where("t.tenant_id=? AND t.product_sku_id IN ? AND t.status=?", a.tenant, ids, StatusFailed).Group("t.product_sku_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		v := result[r.SKU]
		v.Failures += r.Failures
		result[r.SKU] = v
	}
	return result, nil
}

// Reduce the same active bindings as aggregateBindStatus and aggregateSyncStatus.
// Only request latest task status when a sync filter actually needs it.
func (a alertScope) centerBindings(db *gorm.DB, base *gorm.DB, q CenterListQuery) *gorm.DB {
	pubs := a.publications(db).Where("ps.product_sku_id=sk.id AND pp.product_id=sk.product_id")
	const bind = "CASE WHEN COUNT(*)=0 THEN ? WHEN COUNT(CASE WHEN LOWER(TRIM(ps.bind_status))=? THEN 1 END)>0 THEN ? WHEN COUNT(CASE WHEN TRIM(COALESCE(ps.external_sku_id,''))='' THEN 1 END)>0 THEN ? WHEN COUNT(CASE WHEN LOWER(TRIM(ps.bind_status))=? THEN 1 END)>0 THEN ? ELSE ? END"
	args := []any{CenterBindNone, productpublish.BindStatusAmbiguous, CenterBindAmbiguous, CenterBindUnbound, productpublish.BindStatusBound, CenterBindBound, CenterBindUnbound}
	if q.SKUBindStatus != "" {
		base = base.Where("(?)=?", pubs.Session(&gorm.Session{}).Select(bind, args...), q.SKUBindStatus)
	}
	if q.SyncStatus != "" {
		latest := pubs.Joins("LEFT JOIN inventory_sync_tasks t ON t.id=(SELECT tt.id FROM inventory_sync_tasks tt WHERE tt.tenant_id=pp.tenant_id AND tt.shop_id=pp.shop_id AND tt.publication_sku_id=ps.id ORDER BY tt.created_at DESC,CASE WHEN tt.status='failed' THEN 0 ELSE 1 END,tt.id DESC LIMIT 1)")
		status := "CASE WHEN (" + bind + ") IN (?,?) THEN ? WHEN COUNT(CASE WHEN t.status='running' THEN 1 END)>0 THEN ? WHEN COUNT(CASE WHEN t.status='pending' THEN 1 END)>0 THEN ? WHEN COUNT(CASE WHEN t.status='failed' THEN 1 END)>0 THEN CASE WHEN COUNT(CASE WHEN t.status='success' THEN 1 END)>0 THEN ? ELSE ? END WHEN COUNT(CASE WHEN t.status='success' THEN 1 END)>0 THEN ? ELSE ? END"
		args = append(args, CenterBindUnbound, CenterBindAmbiguous, CenterSyncBlocked, CenterSyncRunning, CenterSyncPending, CenterSyncPartial, CenterSyncFailed, CenterSyncSuccess, CenterSyncNone)
		base = base.Where("(?)=?", latest.Select(status, args...), q.SyncStatus)
	}
	return base
}

// ListInventoryCenter pages SKU rows for the inventory center hub.
func (s *Service) ListInventoryCenter(ctx context.Context, q CenterListQuery) (*CenterListResult, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("inventory: no db")
	}
	if q.UseCursor && q.Limit > 0 {
		q.PageSize = q.Limit
	}
	page, ps := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if ps < 1 || ps > 100 {
		ps = 20
	}
	pol, err := s.loadInventoryAlertPolicy(ctx)
	if err != nil {
		return nil, err
	}
	th := pol.PlatformStockMismatchThresh
	if th < 0 {
		th = 0
	}

	return repository.ReadSnapshot(ctx, s.DB, func(tx *gorm.DB) (*CenterListResult, error) {
		scoped := *s
		scoped.DB = tx
		return scoped.centerPage(ctx, q, pol, page, ps, th)
	})
}

func (s *Service) centerPage(ctx context.Context, q CenterListQuery, pol inventoryAlertPolicy, page, ps, th int) (*CenterListResult, error) {
	filter := AlertsListQuery{TenantID: q.TenantID, Platform: q.Platform, ShopID: q.ShopID, AllowedShopIDs: q.AllowedShopIDs, Keyword: q.Keyword, ProductID: q.ProductID, ProductSKUID: q.ProductSKUID, IncludeNormal: true}
	scope, err := listAlertScope(filter)
	if err != nil {
		return nil, err
	}
	var kinds []string
	switch q.AlertStatus {
	case AlertTypePlatformStockMismatch, AlertTypePlatformStockUnknown, AlertTypeInventorySyncFailed:
		kinds = []string{q.AlertStatus}
	}
	// Center rows remain one per SKU. Only an explicit shop chooses an override.
	warning := "sk.warning_stock"
	if q.ShopID != nil {
		warning = scope.warning()
	}
	base := scope.match(ctx, s, filter, pol, kinds, q.ShopID != nil)
	if q.WarehouseID != nil && *q.WarehouseID != uuid.Nil {
		base = base.Where(`EXISTS (
			SELECT 1 FROM warehouse_stock_balances center_balance
			WHERE center_balance.tenant_id = ? AND center_balance.warehouse_id = ? AND center_balance.product_sku_id = sk.id
		)`, q.TenantID, *q.WarehouseID)
	}
	base = applyCenterStockStatusFilter(base, q.TenantID, q.WarehouseID, q.StockStatus, warning)
	base = applyCenterStockStatusFilter(base, q.TenantID, q.WarehouseID, q.AlertStatus, warning)
	if q.SKUBindStatus != "" || q.SyncStatus != "" {
		base = scope.centerBindings(s.DB, base, q)
	}
	if q.HasException {
		syncs := scope.restrict(s.DB.Table("inventory_sync_tasks t"), "t").Select("1").Where("t.tenant_id=? AND t.product_sku_id=sk.id AND t.status=?", q.TenantID, StatusFailed)
		if s.DB.Dialector.Name() != "sqlite" || s.DB.Migrator().HasTable(&OrderInventoryEffect{}) {
			eff := scope.effects(s.DB).Select("1").Where("e.product_sku_id=sk.id AND e.status=?", StatusFailed)
			base = base.Where("(EXISTS (?) OR EXISTS (?))", eff, syncs)
		} else {
			base = base.Where("EXISTS (?)", syncs)
		}
	}
	scopeHash, cursorShopID := inventoryCenterCursorScope(q)
	if q.UseCursor && strings.TrimSpace(q.Cursor) != "" {
		cur, err := pagination.DecodeCursor(q.Cursor, q.TenantID, cursorShopID, scopeHash)
		if err != nil {
			return nil, err
		}
		next, err := pagination.ApplyDescKeyset(base, "sk.updated_at", "sk.id", cur)
		if err != nil {
			return nil, err
		}
		base = next
	}

	var total int64
	if err := countAlertKeys(ctx, s.DB, base, "sk.id", &total); err != nil {
		return nil, err
	}
	var scans []alertSKUScan
	query := base.Select("DISTINCT sk.id,sk.product_id,sk.sku_code,sk.sku_name,sk.stock," + warning + " AS warning_stock,sk.safety_stock,sk.updated_at,p.title AS product_title").Order("sk.updated_at DESC, sk.id DESC")
	limit := ps
	if q.UseCursor {
		limit = ps + 1
	} else {
		if total == 0 || int64(page-1) > (total-1)/int64(ps) {
			return &CenterListResult{Items: []InventoryCenterEntry{}, Total: total, Page: page, PageSize: ps, TotalPages: pagesOf(total, ps)}, nil
		}
		offset := (page - 1) * ps
		query = query.Offset(offset)
	}
	if err := query.Limit(limit).Scan(&scans).Error; err != nil {
		return nil, err
	}
	hasMore := q.UseCursor && len(scans) > ps
	if hasMore {
		scans = scans[:ps]
	}

	skuIDs := make([]uuid.UUID, 0, len(scans))
	for _, r := range scans {
		skuIDs = append(skuIDs, r.ID)
	}
	globalFacts, err := s.loadCenterWarehouseFacts(ctx, q.TenantID, skuIDs, nil)
	if err != nil {
		return nil, err
	}
	scopeFacts := globalFacts
	if q.WarehouseID != nil && *q.WarehouseID != uuid.Nil {
		scopeFacts, err = s.loadCenterWarehouseFacts(ctx, q.TenantID, skuIDs, q.WarehouseID)
		if err != nil {
			return nil, err
		}
	}

	pubBySKU := map[uuid.UUID][]pubJoinScan{}
	if len(skuIDs) > 0 {
		var pubs []pubJoinScan
		if err := scope.publications(s.DB.WithContext(ctx)).
			Select(`ps.id AS publication_sku_id, ps.product_sku_id, ps.stock AS platform_stock, ps.sku_code,
				ps.external_sku_id, ps.bind_status, pp.shop_id, sh.shop_name, pp.platform, pp.external_product_id, pp.last_synced_at`).
			Joins("JOIN product_skus sk ON sk.id=ps.product_sku_id AND sk.product_id=pp.product_id").
			Where("ps.product_sku_id IN ?", skuIDs).Order("pp.shop_id,ps.id").Scan(&pubs).Error; err != nil {
			return nil, err
		}
		for _, p := range pubs {
			if p.ProductSKUID == nil {
				continue
			}
			pubBySKU[*p.ProductSKUID] = append(pubBySKU[*p.ProductSKUID], p)
		}
	}

	pubIDs := make([]uuid.UUID, 0, 32)
	for _, r := range scans {
		for _, p := range pubBySKU[r.ID] {
			pubIDs = append(pubIDs, p.PublicationSKUID)
		}
	}
	taskByPub, err := s.latestAlertTasks(ctx, q.TenantID, pubIDs)
	if err != nil {
		return nil, err
	}
	lastLog, err := s.loadMaxLogTimeBySKU(ctx, q.TenantID, skuIDs)
	if err != nil {
		return nil, err
	}
	activity, err := scope.activity(s.DB, skuIDs)
	if err != nil {
		return nil, err
	}
	items := make([]InventoryCenterEntry, 0, len(scans))
	for _, row := range scans {
		scopeFact := scopeFacts[row.ID]
		globalFact := globalFacts[row.ID]
		st := product.CalculateSKUStockStatus(scopeFact.Available, row.WarningStock, row.SafetyStock)
		alerts := make([]string, 0, 6)
		if pol.EnableInventoryAlerts || explicitAlertFilter(q.AlertStatus) {
			switch st {
			case product.StockStatusOutOfStock:
				if pol.AlertOutOfStock || q.AlertStatus == AlertTypeOutOfStock {
					alerts = append(alerts, AlertTypeOutOfStock)
				}
			case product.StockStatusBelowSafetyStock:
				alerts = append(alerts, AlertTypeBelowSafetyStock)
			case product.StockStatusLowStock:
				alerts = append(alerts, AlertTypeLowStock)
			}
		}

		pubs := pubBySKU[row.ID]
		bindSt := aggregateBindStatus(pubs)
		stocks := make([]PlatformStockAlertEntry, 0, len(pubs))
		var worstFail *latestTaskScan
		for _, p := range pubs {
			pl := strings.TrimSpace(strings.ToLower(p.Platform))
			pst := platformLineStatus(derefStock(row.Stock), p.PlatformStock, th, pol.AlertPlatformStockMismatch || q.AlertStatus == AlertTypePlatformStockMismatch)
			switch pst {
			case PlatformStockUnknown:
				alerts = appendUnique(alerts, AlertTypePlatformStockUnknown)
			case PlatformStockMismatch:
				if pol.AlertPlatformStockMismatch || q.AlertStatus == AlertTypePlatformStockMismatch {
					alerts = appendUnique(alerts, AlertTypePlatformStockMismatch)
				}
			}
			ent := PlatformStockAlertEntry{
				PublicationSKUID:    p.PublicationSKUID,
				ShopID:              p.ShopID,
				ShopName:            p.ShopName,
				Platform:            pl,
				ExternalProductID:   p.ExternalProductID,
				ExternalSKUID:       p.ExternalSKUID,
				PlatformStock:       p.PlatformStock,
				PlatformStockStatus: pst,
				LastSyncedAt:        p.LastSyncedAt,
			}
			if t, ok := taskByPub[p.PublicationSKUID]; ok {
				tidVal := t.TaskID
				ent.LastSyncTaskID = &tidVal
				ent.LastSyncStatus = t.Status
				ent.LastSyncError = clipErr(t.ErrorMessage, 520)
				ca := t.CreatedAt
				ent.LastSyncAt = &ca
				if t.Status == StatusFailed {
					alerts = appendUnique(alerts, AlertTypeInventorySyncFailed)
					cp := t
					if worstFail == nil || cp.CreatedAt.After(worstFail.CreatedAt) {
						worstFail = &cp
					}
				}
			}
			stocks = append(stocks, ent)
		}

		localStock := derefStock(row.Stock)
		inventoryScope := centerInventoryScopeGlobal
		var warehouseID *uuid.UUID
		if q.WarehouseID != nil && *q.WarehouseID != uuid.Nil {
			inventoryScope = centerInventoryScopeWarehouse
			warehouseID = q.WarehouseID
		}
		alertEntry := InventoryAlertEntry{
			ProductID:             row.ProductID,
			ProductTitle:          row.ProductTitle,
			ProductSKUID:          row.ID,
			SKUCode:               row.SKUCode,
			SKUName:               row.SKUName,
			Stock:                 localStock,
			WarningStock:          row.WarningStock,
			SafetyStock:           row.SafetyStock,
			StockStatus:           st,
			AlertTypes:            alerts,
			PublicationCount:      len(stocks),
			PlatformStocks:        stocks,
			LastInventoryChangeAt: ptrTime(lastLog[row.ID]),
		}
		if worstFail != nil {
			tid := worstFail.TaskID
			alertEntry.LastSyncTaskID = &tid
			alertEntry.LastSyncStatus = worstFail.Status
			alertEntry.LastSyncError = clipErr(worstFail.ErrorMessage, 520)
			ca := worstFail.CreatedAt
			alertEntry.LastSyncAt = &ca
		}

		items = append(items, InventoryCenterEntry{
			InventoryAlertEntry:   alertEntry,
			ProjectionStock:       localStock,
			InventoryScope:        inventoryScope,
			WarehouseID:           warehouseID,
			WarehouseCode:         scopeFact.WarehouseCode,
			WarehouseName:         scopeFact.WarehouseName,
			OnHandStock:           scopeFact.OnHand,
			ReservedStock:         scopeFact.Reserved,
			InTransitStock:        scopeFact.InTransit,
			DamagedStock:          scopeFact.Damaged,
			SellableStock:         scopeFact.Sellable,
			AvailableStock:        scopeFact.Available,
			WarehouseBalanceCount: globalFact.BalanceCount,
			ReconciliationStatus:  centerReconciliationStatus(localStock, globalFact),
			SKUBindStatus:         bindSt,
			PlatformSyncStatus:    aggregateSyncStatus(pubs, taskByPub, bindSt),
			LastDeductAt:          (*time.Time)(activity[row.ID].Last),
			ExceptionCount:        activity[row.ID].Failures,
			AffectedOrderCount:    activity[row.ID].Orders,
		})
	}

	nextCursor := ""
	if q.UseCursor && hasMore && len(scans) > 0 {
		last := scans[len(scans)-1]
		nextCursor, err = pagination.BuildNextCursor(true, q.TenantID, cursorShopID, scopeHash, "updated_at", last.UpdatedAt, last.ID.String())
		if err != nil {
			return nil, err
		}
	}

	return &CenterListResult{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   ps,
		TotalPages: pagesOf(total, ps),
		Limit:      ps,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}
