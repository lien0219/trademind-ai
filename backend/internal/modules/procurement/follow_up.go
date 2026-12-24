package procurement

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const waitingPredicate = "status IN ? AND approved_at >= created_at AND approved_at > ? AND approved_at <= ?"

func openPurchaseStatuses() []string { return []string{StatusApproved, StatusPartiallyReceived} }

// PurchaseOrderQuery filters operational records, not the mutable supplier catalogue.
type PurchaseOrderQuery struct {
	PendingSKUID            uuid.UUID
	Page, PageSize          int
	OrderNo, Status         string
	WarehouseID, SupplierID uuid.UUID
	MinWaitingDays          int
}

// FollowUpSummary counts the same order number, supplier and warehouse scope
// before status/age selection. WaitingSevenDays overlaps both open statuses.
type FollowUpSummary struct {
	PendingSKULabel    string `gorm:"-" json:"pendingSkuLabel,omitempty"`
	PendingSKUQuantity *int64 `json:"pendingSkuQuantity,omitempty"`
	PendingApproval    int64  `json:"pendingApproval"`
	Approved           int64  `json:"approved"`
	Partial            int64  `json:"partial"`
	WaitingSevenDays   int64  `json:"waitingSevenDays"`
}

type ReceiptProgress struct {
	PendingSKUQuantity *int `json:"pendingSkuQuantity,omitempty"`
	Ordered            int  `json:"ordered"`
	Received           int  `json:"received"`
	Outstanding        int  `json:"outstanding"`
	WaitingDays        *int `json:"waitingDays,omitempty"`
}

func (s *Service) ListPurchaseOrders(ctx context.Context, tenantID int64, q PurchaseOrderQuery) (*ListResult, error) {
	return s.listOrders(ctx, tenantID, q, time.Now().UTC())
}

func (s *Service) listOrders(ctx context.Context, tenantID int64, q PurchaseOrderQuery, now time.Time) (*ListResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	q.OrderNo = strings.TrimSpace(q.OrderNo)
	q.Status = strings.TrimSpace(q.Status)
	switch q.Status {
	case "", StatusDraft, StatusPendingApproval, StatusApproved, StatusPartiallyReceived, StatusReceived, StatusClosed, StatusCancelled:
	default:
		return nil, ErrInvalidInput
	}
	if tenantID < 0 || len([]rune(q.OrderNo)) > 64 || q.MinWaitingDays < 0 || q.MinWaitingDays > 3650 ||
		(q.PendingSKUID != uuid.Nil && q.WarehouseID == uuid.Nil) {
		return nil, ErrInvalidInput
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	q.PageSize = min(q.PageSize, 100)
	if q.Page-1 > math.MaxInt/q.PageSize {
		return nil, ErrInvalidInput
	}
	result := &ListResult{Page: q.Page, PageSize: q.PageSize}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		base := tx.Model(&PurchaseOrder{}).Where("tenant_id = ?", tenantID)
		if q.SupplierID != uuid.Nil {
			base = base.Where("supplier_id = ?", q.SupplierID)
		}
		if q.WarehouseID != uuid.Nil {
			base = base.Where("warehouse_id = ?", q.WarehouseID)
		}
		if q.OrderNo != "" {
			literal := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q.OrderNo))
			base = base.Where("LOWER(purchase_order_no) LIKE ? ESCAPE '!'", "%"+literal+"%")
		}
		base, err := purchaseScopeSummary(ctx, tx, base, tenantID, q, now, &result.FollowUp)
		if err != nil {
			return err
		}
		if q.Status != "" {
			base = base.Where("status = ?", q.Status)
		}
		orderBy := "created_at DESC, id DESC"
		if q.MinWaitingDays > 0 {
			base = base.Where(waitingPredicate, openPurchaseStatuses(), time.Time{}, now.Add(-time.Duration(q.MinWaitingDays)*24*time.Hour))
			orderBy = "approved_at ASC, id ASC"
		}
		if err := base.Session(&gorm.Session{}).Count(&result.Total).Error; err != nil {
			return err
		}
		result.TotalPages = int((result.Total + int64(q.PageSize) - 1) / int64(q.PageSize))
		if err := base.Preload("Items", "tenant_id = ?", tenantID).Order(orderBy).Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&result.List).Error; err != nil {
			return err
		}
		for i := range result.List {
			order := &result.List[i]
			order.Progress = receiptProgress(order, now)
			if q.PendingSKUID != uuid.Nil && order.Progress != nil {
				for _, item := range order.Items {
					if item.ProductSKUID == q.PendingSKUID {
						remaining := item.Quantity - item.ReceivedQuantity
						order.Progress.PendingSKUQuantity = &remaining
						break
					}
				}
			}
			order.Items = nil
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// The overview is independent of list pagination, state and waiting-age filters.
func purchaseScopeSummary(ctx context.Context, tx, base *gorm.DB, tenantID int64, q PurchaseOrderQuery, now time.Time, summary *FollowUpSummary) (*gorm.DB, error) {

	var pendingQty int64
	if q.PendingSKUID != uuid.Nil {
		pending := pendingPurchaseItems(tx, tenantID, q.WarehouseID, []uuid.UUID{q.PendingSKUID})
		scope := base.Session(&gorm.Session{}).Select("purchase_orders.id")
		if err := pending.Session(&gorm.Session{}).Where("item.purchase_order_id IN (?)", scope).
			Select("COALESCE(SUM(item.quantity - item.received_quantity),0)").Scan(&pendingQty).Error; err != nil {
			return nil, err
		}
		base = base.Where("purchase_orders.id IN (?)", pending.Select("item.purchase_order_id"))
	}
	if err := base.Session(&gorm.Session{}).Select(`
            COUNT(CASE WHEN status = ? THEN 1 END) AS pending_approval,
            COUNT(CASE WHEN status = ? THEN 1 END) AS approved,
            COUNT(CASE WHEN status = ? THEN 1 END) AS partial,
            COUNT(CASE WHEN `+waitingPredicate+` THEN 1 END) AS waiting_seven_days`,
		StatusPendingApproval, StatusApproved, StatusPartiallyReceived, openPurchaseStatuses(), time.Time{}, now.Add(-7*24*time.Hour)).Scan(summary).Error; err != nil {
		return nil, err
	}
	if q.PendingSKUID != uuid.Nil {
		summary.PendingSKUQuantity = &pendingQty
		if pendingQty > 0 {
			line := []PurchaseOrderItem{{ProductSKUID: q.PendingSKUID}}
			if err := enrichPurchaseOrderItems(ctx, tx, tenantID, line); err != nil {
				return nil, err
			}
			summary.PendingSKULabel = strings.TrimSpace(line[0].SKUCode)
			if summary.PendingSKULabel == "" {
				summary.PendingSKULabel = strings.TrimSpace(line[0].SKUName)
			}
		}
	}
	return base, nil
}

// A closed short shipment is not a pending delivery. Supplier returns never
// cancel the original receipt or re-open a purchase order.
func receiptProgress(order *PurchaseOrder, now time.Time) *ReceiptProgress {
	if len(order.Items) == 0 || len(order.Items) > maxOrderItems {
		return nil
	}
	p := &ReceiptProgress{}
	for _, item := range order.Items {
		if item.Quantity <= 0 || item.Quantity > maxQuantity || item.ReceivedQuantity < 0 || item.ReceivedQuantity > item.Quantity {
			return nil
		}
		p.Ordered += item.Quantity
		p.Received += item.ReceivedQuantity
	}
	switch order.Status {
	case StatusApproved, StatusPartiallyReceived:
		if (order.Status == StatusApproved && p.Received != 0) || (order.Status == StatusPartiallyReceived && p.Received == 0) || p.Received == p.Ordered {
			return nil
		}
		p.Outstanding = p.Ordered - p.Received
		if t := order.ApprovedAt; t != nil && !t.IsZero() && !t.Before(order.CreatedAt) && !t.After(now) {
			days := int(now.Sub(*t) / (24 * time.Hour))
			p.WaitingDays = &days
		}
	case StatusReceived:
		if p.Ordered != p.Received {
			return nil
		}
	case StatusClosed:
	case StatusDraft, StatusPendingApproval, StatusCancelled:
		if p.Received != 0 {
			return nil
		}
	default:
		return nil
	}
	return p
}
