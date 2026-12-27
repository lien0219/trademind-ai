package procurement

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/supplier"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"gorm.io/gorm"
)

const maxReplenishmentRows = 5000

var (
	ErrReplenishmentWarehouseRequired = errors.New("replenishment warehouse is required")
	ErrReplenishmentWarehouseInvalid  = errors.New("replenishment warehouse is not active")
	ErrReplenishmentInvalidStatus     = errors.New("invalid replenishment status")
	ErrReplenishmentTooManyRows       = errors.New("replenishment result exceeds export limit")
	ErrReplenishmentBlocked           = errors.New("replenishment suggestion is blocked")
	ErrReplenishmentStale             = errors.New("replenishment suggestion is stale")
	ErrReplenishmentSupplierInvalid   = errors.New("replenishment supplier is invalid")
	ErrReplenishmentQuantityInvalid   = errors.New("replenishment quantity is invalid")
	ErrReplenishmentCurrencyConflict  = errors.New("replenishment currency conflict")
)

type ReplenishmentQuery struct {
	Health        bool
	AnalysisDays  int
	Risk          string
	WarehouseID   uuid.UUID
	ProductSKUIDs []uuid.UUID
	Keyword       string
	Status        string
	Page          int
	PageSize      int
	Export        bool
}

type ReplenishmentSuggestion struct {
	Analysis               *StockAnalysis                `json:"analysis,omitempty"`
	WarehouseID            uuid.UUID                     `json:"warehouseId"`
	WarehouseCode          string                        `json:"warehouseCode"`
	WarehouseName          string                        `json:"warehouseName"`
	ProductID              uuid.UUID                     `json:"productId"`
	ProductTitle           string                        `json:"productTitle"`
	ProductSKUID           uuid.UUID                     `json:"productSkuId"`
	SKUCode                string                        `json:"skuCode"`
	SKUName                string                        `json:"skuName"`
	AvailableStock         int                           `json:"availableStock"`
	InTransitTransfer      int                           `json:"inTransitTransfer"`
	PendingPurchase        int                           `json:"pendingPurchase"`
	WarningStock           int                           `json:"warningStock"`
	SafetyStock            int                           `json:"safetyStock"`
	Deficit                int                           `json:"deficit"`
	SuggestedQuantity      int                           `json:"suggestedQuantity"`
	MinOrderQty            int                           `json:"minOrderQty"`
	UnitCostMinor          int64                         `json:"unitCostMinor"`
	Currency               string                        `json:"currency"`
	LeadTimeDays           int                           `json:"leadTimeDays"`
	SupplierID             *uuid.UUID                    `json:"supplierId,omitempty"`
	SupplierSKUID          *uuid.UUID                    `json:"supplierSkuId,omitempty"`
	SupplierName           string                        `json:"supplierName,omitempty"`
	SupplierOptions        []ReplenishmentSupplierOption `json:"supplierOptions,omitempty"`
	SuggestionHash         string                        `json:"suggestionHash"`
	Status                 string                        `json:"status"`
	BlockReasonCode        string                        `json:"blockReasonCode,omitempty"`
	BlockReason            string                        `json:"blockReason,omitempty"`
	InventoryOnHandTotal   int                           `json:"inventoryOnHandTotal"`
	InventorySellableTotal int                           `json:"inventorySellableTotal"`
	InventoryBalanceCount  int                           `json:"inventoryBalanceCount"`
}

type ReplenishmentSupplierOption struct {
	SupplierID    uuid.UUID `json:"supplierId"`
	SupplierSKUID uuid.UUID `json:"supplierSkuId"`
	SupplierName  string    `json:"supplierName"`
	UnitCostMinor int64     `json:"unitCostMinor"`
	Currency      string    `json:"currency"`
	MinOrderQty   int       `json:"minOrderQty"`
	LeadTimeDays  int       `json:"leadTimeDays"`
}

type ReplenishmentResult struct {
	Health        *StockHealth              `json:"health,omitempty"`
	AnalysisAsOf  *time.Time                `json:"analysisAsOf,omitempty"`
	WarehouseID   uuid.UUID                 `json:"warehouseId"`
	WarehouseCode string                    `json:"warehouseCode"`
	WarehouseName string                    `json:"warehouseName"`
	List          []ReplenishmentSuggestion `json:"list"`
	Page          int                       `json:"page"`
	PageSize      int                       `json:"pageSize"`
	Total         int                       `json:"total"`
	TotalPages    int                       `json:"totalPages"`
}

type replenishmentSKU struct {
	ProductID              uuid.UUID `gorm:"column:product_id"`
	ProductTitle           string    `gorm:"column:product_title"`
	ProductSKUID           uuid.UUID `gorm:"column:product_sku_id"`
	SKUCode                string    `gorm:"column:sku_code"`
	SKUName                string    `gorm:"column:sku_name"`
	AggregateStock         int       `gorm:"column:aggregate_stock"`
	WarningStock           int       `gorm:"column:warning_stock"`
	SafetyStock            int       `gorm:"column:safety_stock"`
	TargetOnHand           int       `gorm:"column:target_on_hand"`
	TargetReserved         int       `gorm:"column:target_reserved"`
	TargetDamaged          int       `gorm:"column:target_damaged"`
	InventoryOnHandTotal   int       `gorm:"column:inventory_on_hand_total"`
	InventorySellableTotal int       `gorm:"column:inventory_sellable_total"`
	InventoryBalanceCount  int       `gorm:"column:inventory_balance_count"`
}

type replenishmentSupplier struct {
	SupplierID    uuid.UUID `gorm:"column:supplier_id"`
	SupplierSKUID uuid.UUID `gorm:"column:supplier_sku_id"`
	ProductSKUID  uuid.UUID `gorm:"column:product_sku_id"`
	SupplierName  string    `gorm:"column:supplier_name"`
	UnitCostMinor int64     `gorm:"column:unit_cost_minor"`
	Currency      string    `gorm:"column:currency"`
	MinOrderQty   int       `gorm:"column:min_order_qty"`
	LeadTimeDays  int       `gorm:"column:lead_time_days"`
}

type replenishmentSuggestionSnapshot struct {
	WarehouseID            uuid.UUID
	ProductSKUID           uuid.UUID
	Status                 string
	AvailableStock         int
	InTransitTransfer      int
	PendingPurchase        int
	WarningStock           int
	SafetyStock            int
	Deficit                int
	SuggestedQuantity      int
	InventoryOnHandTotal   int
	InventorySellableTotal int
	InventoryBalanceCount  int
	BlockReasonCode        string
	Currency               string
	Suppliers              []replenishmentSupplier
}

func (s *Service) listSuggestions(ctx context.Context, tenantID int64, q ReplenishmentQuery) (*ReplenishmentResult, error) {
	if s == nil || s.DB == nil || tenantID < 0 {
		return nil, fmt.Errorf("replenishment: database unavailable")
	}
	if q.WarehouseID == uuid.Nil {
		return nil, ErrReplenishmentWarehouseRequired
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.Export {
		q.Page = 1
		q.PageSize = maxReplenishmentRows
	} else if q.PageSize > 100 {
		q.PageSize = 100
	}
	q.Status = strings.TrimSpace(strings.ToLower(q.Status))
	if q.Status != "" && q.Status != "all" && q.Status != "actionable" && q.Status != "not_needed" &&
		q.Status != "blocked_inventory_mismatch" && q.Status != "blocked_inventory_unmigrated" &&
		q.Status != "blocked_supplier_missing" && q.Status != "blocked_supplier_selection" {
		return nil, ErrReplenishmentInvalidStatus
	}
	var wh warehouse.Warehouse
	if err := s.DB.WithContext(ctx).Where("id = ? AND tenant_id = ?", q.WarehouseID, tenantID).First(&wh).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrReplenishmentWarehouseInvalid
		}
		return nil, fmt.Errorf("load replenishment warehouse: %w", err)
	}
	if wh.Status != warehouse.StatusActive {
		return nil, ErrReplenishmentWarehouseInvalid
	}

	var asOf *time.Time
	if q.AnalysisDays > 0 {
		now := time.Now().UTC()
		asOf = &now
	}
	globalBalances := s.DB.WithContext(ctx).Table("warehouse_stock_balances AS all_balances").
		Select(`all_balances.product_sku_id,
			COALESCE(SUM(all_balances.on_hand), 0) AS inventory_on_hand_total,
			COALESCE(SUM(CASE WHEN all_balances.on_hand > all_balances.damaged THEN all_balances.on_hand - all_balances.damaged ELSE 0 END), 0) AS inventory_sellable_total,
			COUNT(*) AS inventory_balance_count`).
		Where("all_balances.tenant_id = ?", tenantID).
		Group("all_balances.product_sku_id")
	base := s.DB.WithContext(ctx).Table("product_skus AS sk").
		Select(`sk.product_id, p.title AS product_title, sk.id AS product_sku_id, sk.sku_code, sk.sku_name,
			COALESCE(sk.stock, 0) AS aggregate_stock, sk.warning_stock, sk.safety_stock,
			COALESCE(target.on_hand, 0) AS target_on_hand, COALESCE(target.reserved, 0) AS target_reserved,
			COALESCE(target.damaged, 0) AS target_damaged,
			COALESCE(global_balances.inventory_on_hand_total, 0) AS inventory_on_hand_total,
			COALESCE(global_balances.inventory_sellable_total, 0) AS inventory_sellable_total,
			COALESCE(global_balances.inventory_balance_count, 0) AS inventory_balance_count`).
		Joins("JOIN products AS p ON p.id = sk.product_id AND p.tenant_id = ? AND p.deleted_at IS NULL", tenantID).
		Joins("LEFT JOIN warehouse_stock_balances AS target ON target.tenant_id = ? AND target.warehouse_id = ? AND target.product_sku_id = sk.id", tenantID, q.WarehouseID).
		Joins("LEFT JOIN (?) AS global_balances ON global_balances.product_sku_id = sk.id", globalBalances)
	if len(q.ProductSKUIDs) > 0 {
		base = base.Where("sk.id IN ?", q.ProductSKUIDs)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		base = base.Where("p.title LIKE ? OR sk.sku_code LIKE ? OR sk.sku_name LIKE ?", like, like, like)
	}
	base = base.Order("p.title ASC, sk.sku_code ASC, sk.id ASC")
	if q.Health {
		base = base.Limit(maxReplenishmentRows + 1)
	}
	var rows []replenishmentSKU
	if err := base.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list replenishment SKUs: %w", err)
	}
	if q.Health && len(rows) > maxReplenishmentRows {
		return nil, ErrReplenishmentTooManyRows
	}
	var health *StockHealth
	if q.Health {
		health = stockHealth(nil)
	}
	if len(rows) == 0 {
		return &ReplenishmentResult{Health: health, AnalysisAsOf: asOf, WarehouseID: wh.ID, WarehouseCode: wh.Code, WarehouseName: wh.Name, List: []ReplenishmentSuggestion{}, Page: q.Page, PageSize: q.PageSize, TotalPages: 0}, nil
	}
	skuIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		skuIDs = append(skuIDs, row.ProductSKUID)
	}
	transferPending, err := s.pendingTransferQuantities(ctx, tenantID, q.WarehouseID, skuIDs)
	if err != nil {
		return nil, err
	}
	purchasePending, err := s.pendingPurchaseQuantities(ctx, tenantID, q.WarehouseID, skuIDs)
	if err != nil {
		return nil, err
	}
	suppliers, err := s.replenishmentSuppliers(ctx, tenantID, skuIDs)
	if err != nil {
		return nil, err
	}
	all := make([]ReplenishmentSuggestion, 0, len(rows))
	for _, row := range rows {
		available := row.TargetOnHand - row.TargetReserved - row.TargetDamaged
		if available < 0 {
			available = 0
		}
		inTransit := transferPending[row.ProductSKUID]
		pendingPurchase := purchasePending[row.ProductSKUID]
		deficit := row.WarningStock - (available + inTransit + pendingPurchase)
		if deficit < 0 {
			deficit = 0
		}
		item := ReplenishmentSuggestion{
			WarehouseID: q.WarehouseID, WarehouseCode: wh.Code, WarehouseName: wh.Name,
			ProductID: row.ProductID, ProductTitle: row.ProductTitle, ProductSKUID: row.ProductSKUID,
			SKUCode: row.SKUCode, SKUName: row.SKUName, AvailableStock: available,
			InTransitTransfer: inTransit, PendingPurchase: pendingPurchase, WarningStock: row.WarningStock,
			SafetyStock: row.SafetyStock, Deficit: deficit, InventoryOnHandTotal: row.InventoryOnHandTotal,
			InventorySellableTotal: row.InventorySellableTotal,
			InventoryBalanceCount:  row.InventoryBalanceCount, Status: "not_needed",
		}
		item.SupplierOptions = replenishmentSupplierOptions(suppliers[row.ProductSKUID])
		if row.InventoryBalanceCount == 0 {
			item.Status, item.BlockReasonCode, item.BlockReason = "blocked_inventory_unmigrated", "inventory_unmigrated", "尚未建立完整仓库库存账，不能计算补货建议"
		} else if row.InventorySellableTotal != row.AggregateStock {
			item.Status, item.BlockReasonCode, item.BlockReason = "blocked_inventory_mismatch", "inventory_mismatch", "仓库库存账与聚合库存不一致，需人工对账"
		} else if deficit > 0 {
			bound := suppliers[row.ProductSKUID]
			switch len(bound) {
			case 0:
				item.Status, item.BlockReasonCode, item.BlockReason = "blocked_supplier_missing", "supplier_missing", "未找到有效供应商，请先维护供应商绑定"
			case 1:
				item.Status = "actionable"
				item.SupplierID, item.SupplierSKUID, item.SupplierName = &bound[0].SupplierID, &bound[0].SupplierSKUID, bound[0].SupplierName
				item.MinOrderQty, item.UnitCostMinor, item.Currency, item.LeadTimeDays = bound[0].MinOrderQty, bound[0].UnitCostMinor, bound[0].Currency, bound[0].LeadTimeDays
				if item.MinOrderQty < 1 {
					item.MinOrderQty = 1
				}
				item.SuggestedQuantity = int(math.Ceil(float64(deficit)/float64(item.MinOrderQty))) * item.MinOrderQty
			default:
				item.Status, item.BlockReasonCode, item.BlockReason = "blocked_supplier_selection", "multiple_suppliers", "存在多个有效供应商，请人工选择后再采购"
			}
		}
		item.SuggestionHash = replenishmentSuggestionHash(item, suppliers[row.ProductSKUID])
		if q.Status == "" || q.Status == "all" || q.Status == item.Status {
			all = append(all, item)
		}
	}
	// Only the displayed page needs history by default. A risk predicate must
	// be evaluated before COUNT, pagination and CSV truncation checks.
	if q.Risk != "" || q.Health {
		if err := s.analyzeSuggestions(ctx, tenantID, q, all, *asOf); err != nil {
			return nil, err
		}
		if q.Health {
			health = stockHealth(all)
		}
	}
	if q.Risk != "" {
		matches := all[:0]
		for _, item := range all {
			if item.Analysis.Risk == q.Risk {
				matches = append(matches, item)
			}
		}
		all = matches
	}
	if q.Export && len(all) > maxReplenishmentRows {
		return nil, ErrReplenishmentTooManyRows
	}
	total := len(all)
	offset := total
	if q.Page-1 <= total/q.PageSize {
		offset = (q.Page - 1) * q.PageSize
	}
	end := min(total, offset+q.PageSize)
	list := all[offset:end]
	if !q.Health && q.Risk == "" && asOf != nil {
		if err := s.analyzeSuggestions(ctx, tenantID, q, list, *asOf); err != nil {
			return nil, err
		}
	}
	return &ReplenishmentResult{Health: health, AnalysisAsOf: asOf, WarehouseID: wh.ID, WarehouseCode: wh.Code, WarehouseName: wh.Name, List: list, Page: q.Page, PageSize: q.PageSize, Total: total, TotalPages: replenishmentPagesOf(total, q.PageSize)}, nil
}

func (s *Service) pendingTransferQuantities(ctx context.Context, tenantID int64, warehouseID uuid.UUID, skuIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	type row struct {
		ProductSKUID uuid.UUID `gorm:"column:product_sku_id"`
		Quantity     int       `gorm:"column:quantity"`
	}
	var rows []row
	err := s.DB.WithContext(ctx).Table("warehouse_transfer_items AS item").
		Select("item.product_sku_id, COALESCE(SUM(item.quantity - item.received_quantity), 0) AS quantity").
		Joins("JOIN warehouse_transfers AS transfer ON transfer.id = item.transfer_id AND transfer.tenant_id = ? AND transfer.deleted_at IS NULL", tenantID).
		Where("item.tenant_id = ? AND transfer.target_warehouse_id = ? AND transfer.status = ? AND item.product_sku_id IN ? AND item.received_quantity < item.quantity", tenantID, warehouseID, inventory.TransferInTransit, skuIDs).
		Group("item.product_sku_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load in-transit transfers: %w", err)
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.ProductSKUID] = r.Quantity
	}
	return out, nil
}

// The replenishment number and its drill-down must use exactly the same open lines.
func pendingPurchaseItems(db *gorm.DB, tenantID int64, warehouseID uuid.UUID, skuIDs []uuid.UUID) *gorm.DB {
	return db.Table("purchase_order_items AS item").
		Joins("JOIN purchase_orders AS po ON po.id = item.purchase_order_id AND po.tenant_id = item.tenant_id AND po.deleted_at IS NULL").
		Where("item.tenant_id = ? AND po.warehouse_id = ? AND po.status IN ? AND item.product_sku_id IN ? AND item.received_quantity < item.quantity", tenantID, warehouseID, openPurchaseStatuses(), skuIDs)
}

func (s *Service) pendingPurchaseQuantities(ctx context.Context, tenantID int64, warehouseID uuid.UUID, skuIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	type row struct {
		ProductSKUID uuid.UUID `gorm:"column:product_sku_id"`
		Quantity     int       `gorm:"column:quantity"`
	}
	var rows []row
	err := pendingPurchaseItems(s.DB.WithContext(ctx), tenantID, warehouseID, skuIDs).
		Select("item.product_sku_id, COALESCE(SUM(item.quantity - item.received_quantity), 0) AS quantity").
		Group("item.product_sku_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load pending purchase quantities: %w", err)
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.ProductSKUID] = r.Quantity
	}
	return out, nil
}

func (s *Service) replenishmentSuppliers(ctx context.Context, tenantID int64, skuIDs []uuid.UUID) (map[uuid.UUID][]replenishmentSupplier, error) {
	var rows []replenishmentSupplier
	err := s.DB.WithContext(ctx).Table("supplier_skus AS ss").
		Select("ss.supplier_id, ss.id AS supplier_sku_id, ss.product_sku_id, suppliers.name AS supplier_name, ss.unit_cost_minor, ss.currency, ss.min_order_qty, ss.lead_time_days").
		Joins("JOIN suppliers ON suppliers.id = ss.supplier_id AND suppliers.tenant_id = ? AND suppliers.status = ? AND suppliers.deleted_at IS NULL", tenantID, supplier.StatusActive).
		Where("ss.tenant_id = ? AND ss.deleted_at IS NULL AND ss.product_sku_id IN ?", tenantID, skuIDs).
		Order("ss.product_sku_id ASC, suppliers.name ASC, ss.id ASC").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load supplier bindings: %w", err)
	}
	out := make(map[uuid.UUID][]replenishmentSupplier, len(rows))
	for _, r := range rows {
		out[r.ProductSKUID] = append(out[r.ProductSKUID], r)
	}
	return out, nil
}

func replenishmentSupplierOptions(rows []replenishmentSupplier) []ReplenishmentSupplierOption {
	options := make([]ReplenishmentSupplierOption, 0, len(rows))
	for _, row := range rows {
		options = append(options, ReplenishmentSupplierOption{
			SupplierID: row.SupplierID, SupplierSKUID: row.SupplierSKUID, SupplierName: row.SupplierName,
			UnitCostMinor: row.UnitCostMinor, Currency: row.Currency, MinOrderQty: row.MinOrderQty, LeadTimeDays: row.LeadTimeDays,
		})
	}
	return options
}

func replenishmentSuggestionHash(row ReplenishmentSuggestion, suppliers []replenishmentSupplier) string {
	payload, _ := json.Marshal(replenishmentSuggestionSnapshot{
		WarehouseID: row.WarehouseID, ProductSKUID: row.ProductSKUID, Status: row.Status,
		AvailableStock: row.AvailableStock, InTransitTransfer: row.InTransitTransfer, PendingPurchase: row.PendingPurchase,
		WarningStock: row.WarningStock, SafetyStock: row.SafetyStock, Deficit: row.Deficit, SuggestedQuantity: row.SuggestedQuantity,
		InventoryOnHandTotal: row.InventoryOnHandTotal, InventorySellableTotal: row.InventorySellableTotal,
		InventoryBalanceCount: row.InventoryBalanceCount, BlockReasonCode: row.BlockReasonCode, Currency: row.Currency,
		Suppliers: suppliers,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func WriteReplenishmentCSV(w io.Writer, rows []ReplenishmentSuggestion) error {
	return writeReplenishmentCSV(w, rows, len(rows) > 0 && rows[0].Analysis != nil)
}

func writeReplenishmentCSV(w io.Writer, rows []ReplenishmentSuggestion, withAnalysis bool) error {
	c := csv.NewWriter(w)
	header := []string{"仓库", "商品", "规格编码", "可用库存", "在途调拨", "待收采购", "预警库存", "安全库存", "缺口", "建议采购量", "MOQ", "采购价(最小单位)", "币种", "交期(天)", "供应商", "状态", "阻断原因"}
	if withAnalysis {
		header = append(header, analysisCSVHeaders...)
	}
	if err := c.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		fields := []string{row.WarehouseCode, row.ProductTitle, row.SKUCode, strconv.Itoa(row.AvailableStock), strconv.Itoa(row.InTransitTransfer),
			strconv.Itoa(row.PendingPurchase), strconv.Itoa(row.WarningStock), strconv.Itoa(row.SafetyStock), strconv.Itoa(row.Deficit),
			strconv.Itoa(row.SuggestedQuantity), strconv.Itoa(row.MinOrderQty), strconv.FormatInt(row.UnitCostMinor, 10), row.Currency,
			strconv.Itoa(row.LeadTimeDays), row.SupplierName, row.Status, row.BlockReason}
		if withAnalysis {
			fields = append(fields, analysisCSV(row.Analysis)...)
		}
		if err := c.Write(fields); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func replenishmentPagesOf(total, pageSize int) int {
	if total == 0 {
		return 0
	}
	return (total + pageSize - 1) / pageSize
}
