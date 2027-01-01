package procurement

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
	"gorm.io/gorm"
)

const registerLimit = 2000

var errRegisterLimit = errors.New("purchase payable register exceeds review limit")

type PayableRegisterQuery struct {
	Forecast                                bool
	SupplierID, WarehouseID                 uuid.UUID
	Summary                                 bool
	SupplierNames, WarehouseNames, Products bool
	ProductStores                           []uuid.UUID
}

type PayableCounts struct {
	Overdue     int `json:"overdue"`
	DueToday    int `json:"dueToday"`
	NextSeven   int `json:"nextSeven"`
	Credit      int `json:"credit"`
	Unconfirmed int `json:"unconfirmed"`
	Blocked     int `json:"blocked"`
}

type RegisterOrder struct {
	Payable
	SupplierName  string            `json:"supplierName,omitempty"`
	WarehouseID   uuid.UUID         `json:"warehouseId"`
	WarehouseName string            `json:"warehouseName,omitempty"`
	ProductID     *uuid.UUID        `json:"productId,omitempty"`
	ProductTitle  string            `json:"productTitle,omitempty"`
	OpeningMinor  *int64            `json:"openingMinor,string"`
	Payments      map[string]string `json:"payments"`
}

type PayableRegister struct {
	Forecast *cashplan.Plan  `json:"forecast,omitempty"`
	AsOf     time.Time       `json:"asOf"`
	Counts   PayableCounts   `json:"counts"`
	Total    int             `json:"total"`
	Orders   []RegisterOrder `json:"orders"`
}

func (out *PayableRegister) count(row Payable) {
	switch row.Status {
	case "overdue":
		out.Counts.Overdue++
	case "due_today":
		out.Counts.DueToday++
	case "credit":
		out.Counts.Credit++
	case "unconfirmed":
		out.Counts.Unconfirmed++
	case "blocked":
		out.Counts.Blocked++
	case "open":
		if row.DueDate <= out.AsOf.AddDate(0, 0, 7).Format(time.DateOnly) {
			out.Counts.NextSeven++
		}
	}
}

// Opening balances have no known payment date. Only still-effective payment
// entries contribute to the UTC registration month, not the reversal month.
func registerRow(row Payable, po PurchaseOrder) RegisterOrder {
	result := RegisterOrder{WarehouseID: po.WarehouseID, Payments: map[string]string{}}
	if len(row.active) > 0 {
		opening := row.active[0].AmountMinor
		result.OpeningMinor = &opening
		monthly := map[string]int64{}
		for _, e := range row.active[1:] {
			// replay has already checked every payment against the remaining balance.
			monthly[e.CreatedAt.UTC().Format("2006-01")] += e.AmountMinor
		}
		for month, amount := range monthly {
			result.Payments[month] = strconv.FormatInt(amount, 10)
		}
	}
	row.Entries, row.Returns, row.Receipts, row.active = nil, nil, nil, nil
	row.Version, row.ReversibleID, row.basis = "", nil, ""
	result.Payable = row
	return result
}

type registerProduct struct {
	SKUID     uuid.UUID `gorm:"column:sku_id"`
	ProductID uuid.UUID
	Title     string
}

// Assign a whole order only if every received line resolves to the same
// visible local product. Never spread payment totals across a mixed order.
func singleReceivedProduct(po PurchaseOrder, products map[uuid.UUID]registerProduct) *registerProduct {
	var selected *registerProduct
	for _, item := range po.Items {
		if item.ReceivedQuantity <= 0 {
			continue
		}
		product, ok := products[item.ProductSKUID]
		if !ok || product.ProductID == uuid.Nil || (selected != nil && product.ProductID != selected.ProductID) {
			return nil
		}
		selected = &product
	}
	return selected
}

func registerProducts(tx *gorm.DB, tenantID int64, orders []PurchaseOrder, stores []uuid.UUID) (map[uuid.UUID]registerProduct, error) {
	ids := make([]uuid.UUID, 0, len(orders))
	for _, po := range orders {
		for _, line := range po.Items {
			if line.ReceivedQuantity > 0 {
				ids = append(ids, line.ProductSKUID)
			}
		}
	}
	if len(ids) == 0 || (stores != nil && len(stores) == 0) {
		return nil, nil
	}
	var rows []registerProduct
	q := tx.Table("products").Select("product_skus.id AS sku_id, products.id AS product_id, products.title").
		Joins("JOIN product_skus ON product_skus.product_id = products.id").
		Where("products.tenant_id = ? AND products.deleted_at IS NULL AND product_skus.id IN ?", tenantID, ids)
	if err := adminperm.RestrictProductStores(q, stores).Scan(&rows).Error; err != nil {
		return nil, err
	}
	labels := make(map[uuid.UUID]registerProduct, len(rows))
	for _, row := range rows {
		labels[row.SKUID] = row
	}
	return labels, nil
}

func registerNames(tx *gorm.DB, table string, tenantID int64, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	var rows []struct {
		ID   uuid.UUID
		Name string
	}
	if err := tx.Table(table).Select("id, name").Where("tenant_id=? AND deleted_at IS NULL AND id IN ?", tenantID, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	return names, nil
}

// Invalid registration timestamps cannot be assigned to a spending month.
// Do not silently drop an amount or present the remaining total as complete.
func validRegistrationTimes(entries []PayableEntry, asOf time.Time) bool {
	for _, entry := range entries {
		if entry.CreatedAt.IsZero() || entry.CreatedAt.After(asOf) {
			return false
		}
	}
	return true
}

func (s *Service) PayableRegister(ctx context.Context, tenantID int64, q PayableRegisterQuery) (*PayableRegister, error) {
	if tenantID <= 0 || (q.Forecast && (q.SupplierID != uuid.Nil || q.WarehouseID != uuid.Nil)) {
		return nil, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	out := &PayableRegister{Orders: []RegisterOrder{}}
	if q.Forecast {
		q.Summary = true
		out.Forecast = &cashplan.Plan{}
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Use the same first-statement cutoff as the enterprise cash report.
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Raw("SELECT statement_timestamp()").Scan(&out.AsOf).Error; err != nil {
				return err
			}
			out.AsOf = out.AsOf.UTC()
		} else {
			out.AsOf = time.Now().UTC()
		}
		return walkRegister(tx, tenantID, q, out, out.AsOf, "", func(row Payable, po PurchaseOrder, vendor, warehouse string, products map[uuid.UUID]registerProduct) {
			out.count(row)
			if q.Forecast && row.Outstanding != nil {
				out.Forecast.Add(out.AsOf, row.Currency, row.DueDate, *row.Outstanding)
			}
			if q.Summary {
				return
			}
			result := registerRow(row, po)
			if q.SupplierNames {
				result.SupplierName = vendor
			}
			result.WarehouseName = warehouse
			if len(result.Payments) > 0 {
				if product := singleReceivedProduct(po, products); product != nil {
					result.ProductID = &product.ProductID
					result.ProductTitle = product.Title
				}
			}
			out.Orders = append(out.Orders, result)
		})
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Both the existing register and the cash report visit exactly the same verified rows.
func walkRegister(tx *gorm.DB, tenantID int64, q PayableRegisterQuery, out *PayableRegister, asOf time.Time, currency string, visit func(Payable, PurchaseOrder, string, string, map[uuid.UUID]registerProduct)) error {
	var ids []uuid.UUID
	base := tx.Model(&PurchaseOrder{}).Where("tenant_id=? AND status IN ?", tenantID, []string{StatusClosed, StatusReceived})
	if q.SupplierID != uuid.Nil {
		base = base.Where("supplier_id=?", q.SupplierID)
	}
	if q.WarehouseID != uuid.Nil {
		base = base.Where("warehouse_id=?", q.WarehouseID)
	}
	if currency != "" {
		base = base.Where("currency=?", currency)
	}
	if err := base.Order("id").Limit(registerLimit+1).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) > registerLimit {
		return errRegisterLimit
	}
	if out != nil {
		out.Total = len(ids)
	}
	for offset := 0; offset < len(ids); offset += 100 {
		batch := ids[offset:min(offset+100, len(ids))]
		var orders []PurchaseOrder
		if err := tx.Where("tenant_id=? AND id IN ?", tenantID, batch).Order("id").Preload("Items", "tenant_id=?", tenantID).Find(&orders).Error; err != nil {
			return err
		}
		if len(orders) != len(batch) {
			return ErrPayableConflict
		}
		rows, err := readPayables(tx, tenantID, orders, false, asOf)
		if err != nil {
			return err
		}
		vendorIDs, warehouseIDs := make([]uuid.UUID, len(orders)), make([]uuid.UUID, len(orders))
		for i, po := range orders {
			vendorIDs[i] = po.SupplierID
			warehouseIDs[i] = po.WarehouseID
		}
		vendors, err := registerNames(tx, "suppliers", tenantID, vendorIDs)
		if err != nil {
			return err
		}
		var warehouses map[uuid.UUID]string
		if !q.Summary && q.WarehouseNames {
			warehouses, err = registerNames(tx, "warehouses", tenantID, warehouseIDs)
			if err != nil {
				return err
			}
		}
		var products map[uuid.UUID]registerProduct
		if !q.Summary && q.Products {
			products, err = registerProducts(tx, tenantID, orders, q.ProductStores)
			if err != nil {
				return err
			}
		}
		for i, row := range rows {
			_, vendorFound := vendors[row.SupplierID]
			if !vendorFound || !validRegistrationTimes(row.Entries, asOf) {
				row = Payable{PurchaseOrderID: row.PurchaseOrderID, PurchaseOrderNo: row.PurchaseOrderNo, SupplierID: row.SupplierID, Currency: row.Currency, Status: "blocked"}
			}
			visit(row, orders[i], vendors[row.SupplierID], warehouses[orders[i].WarehouseID], products)
		}
	}
	return nil
}
