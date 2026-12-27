package pricing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	errStalePricing = errors.New("pricing preview changed")
	errPricingScope = errors.New("invalid or oversized pricing selection")
)

// The HTTP adapter adds the existing store grant predicate to the tenant scope.
func (s *Service) visibleProducts(ctx context.Context, db *gorm.DB) (*gorm.DB, error) {
	tenant, err := security.RequireTenantContext(ctx)
	if err != nil {
		return nil, err
	}
	tx := db.WithContext(ctx).Model(&product.Product{}).Where("products.tenant_id = ?", tenant.TenantID)
	return adminperm.RestrictProductStores(tx, tenant.ShopScope), nil
}

type selection struct {
	productID uuid.UUID
	skuIDs    []uuid.UUID
	batch     BatchApplyBody
}

func singleProduct(id uuid.UUID, body ProductApplyBody) selection {
	return selection{productID: id, skuIDs: body.SKUIDs, batch: BatchApplyBody{
		ProductIDs: []uuid.UUID{id}, Platform: body.Platform, Rule: body.Rule, PreviewRevision: body.PreviewRevision, Confirm: body.Confirm,
	}}
}

func (s *Service) PreviewProduct(ctx context.Context, id uuid.UUID, body ProductApplyBody) (*ApplySummary, error) {
	return s.priceSelection(ctx, singleProduct(id, body), false, nil)
}

func (s *Service) ApplyProduct(ctx context.Context, id uuid.UUID, body ProductApplyBody, adminID *uuid.UUID) (*ApplySummary, error) {
	return s.priceSelection(ctx, singleProduct(id, body), true, adminID)
}

func (s *Service) BatchPreview(ctx context.Context, body BatchApplyBody) (*ApplySummary, error) {
	return s.priceSelection(ctx, selection{batch: body}, false, nil)
}

func (s *Service) BatchApply(ctx context.Context, body BatchApplyBody, adminID *uuid.UUID) (*ApplySummary, error) {
	return s.priceSelection(ctx, selection{batch: body}, true, adminID)
}

type priceProduct struct {
	ID        uuid.UUID
	Currency  string
	Status    string
	UpdatedAt time.Time
}

func uniqueIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return nil, errPricingScope
		}
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out, nil
}

// For a confirmation read products first, then SKUs in stable order. The same
// transaction owns both the revision check and every price update.
func (s *Service) readSelection(ctx context.Context, db *gorm.DB, sel selection, limit int, lock bool) ([]priceProduct, []product.ProductSKU, error) {
	query, err := s.visibleProducts(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	ids, err := uniqueIDs(sel.batch.ProductIDs)
	if err != nil || len(ids) > limit {
		return nil, nil, errPricingScope
	}
	if len(ids) > 0 {
		query = query.Where("products.id IN ?", ids)
	} else {
		f := sel.batch.Filters
		if status := strings.TrimSpace(f.Status); status != "" {
			query = query.Where("products.status = ?", status)
		}
		if source := strings.TrimSpace(f.Source); source != "" {
			query = query.Where("products.source = ?", source)
		}
		if keyword := strings.TrimSpace(f.Keyword); keyword != "" {
			pat := "%" + strings.ToLower(keyword) + "%"
			query = query.Where("(LOWER(products.title) LIKE ? OR LOWER(products.original_title) LIKE ?)", pat, pat)
		}
	}
	rows := db.WithContext(ctx).Model(&product.ProductSKU{})
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		rows = rows.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var products []priceProduct
	if err := query.Select("products.id,products.currency,products.status,products.updated_at").Order("products.id").Limit(limit + 1).Find(&products).Error; err != nil {
		return nil, nil, err
	}
	if len(products) > limit {
		return nil, nil, errPricingScope
	}
	if len(ids) > 0 && len(products) != len(ids) {
		return nil, nil, gorm.ErrRecordNotFound
	}
	if len(products) == 0 {
		return nil, nil, nil
	}
	ids = ids[:0]
	for _, p := range products {
		ids = append(ids, p.ID)
	}
	rows = rows.Where("product_id IN ?", ids)
	skuIDs, err := uniqueIDs(sel.skuIDs)
	if err != nil || len(skuIDs) > limit {
		return nil, nil, errPricingScope
	}
	if len(skuIDs) > 0 {
		rows = rows.Where("id IN ?", skuIDs)
	}
	var skus []product.ProductSKU
	if err := rows.Order("product_id, id").Limit(limit + 1).Find(&skus).Error; err != nil {
		return nil, nil, err
	}
	if len(skus) > limit {
		return nil, nil, errPricingScope
	}
	if len(skuIDs) > 0 && len(skuIDs) != len(skus) {
		return nil, nil, gorm.ErrRecordNotFound
	}
	return products, skus, nil
}

func (s *Service) priceSelection(ctx context.Context, sel selection, write bool, adminID *uuid.UUID) (*ApplySummary, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("pricing unavailable")
	}
	body := sel.batch
	if (!batchScopePresent(body) && !body.ConfirmAll) || (write && !body.Confirm) {
		return nil, errPricingScope
	}
	rule, _, err := s.defaultRule(ctx, body.Platform, body.Rule)
	if err != nil {
		return nil, err
	}
	limit := s.batchMax(ctx)
	summary := &ApplySummary{}
	run := func(db *gorm.DB) error {
		products, skus, err := s.readSelection(ctx, db, sel, limit, write)
		if err != nil {
			return err
		}
		currencies := make(map[uuid.UUID]string, len(products))
		for _, p := range products {
			currencies[p.ID] = strings.TrimSpace(p.Currency)
		}
		summary.ProductCount = len(products)
		summary.SKUCount = len(skus)
		digest := sha256.New()
		enc := json.NewEncoder(digest)
		if err := enc.Encode([]any{sel.productID, body.Platform, rule, products}); err != nil {
			return err
		}
		for _, row := range skus {
			line := s.planForSKU(row, row.ProductID, rule, currencies[row.ProductID])
			if err := enc.Encode([]any{line, row.UpdatedAt.UTC(), row.MinPublishPrice}); err != nil {
				return err
			}
			summary.Preview = append(summary.Preview, line)
		}
		revision := hex.EncodeToString(digest.Sum(nil))
		if !write {
			summary.PreviewRevision = revision
			return nil
		}
		// Old clients can still explicitly confirm without a revision. Admin
		// always binds the confirmation to the returned preview.
		if body.PreviewRevision != "" {
			if body.PreviewRevision != revision {
				return errStalePricing
			}
			for _, line := range summary.Preview {
				if line.Currency == "" || line.BelowProtection || line.Placeholder || line.CostBasis == "missing" ||
					line.CalculatedPrice <= 0 || (rule.CostSource == "manual" && line.CostBasis != "manual") {
					return errPricingScope
				}
			}
		}
		for i, line := range summary.Preview {
			if line.CalculatedPrice <= 0 {
				summary.Skipped++
				continue
			}
			row := skus[i]
			result := db.Model(&product.ProductSKU{}).Where("id = ? AND product_id = ?", row.ID, row.ProductID).Update("price", line.CalculatedPrice)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errStalePricing
			}
			summary.Updated++
		}
		summary.Preview = nil
		return nil
	}
	if !write {
		if err := run(s.DB); err != nil {
			return nil, err
		}
		return summary, nil
	}
	if err := s.DB.WithContext(ctx).Transaction(run); err != nil {
		return nil, err
	}
	action, resource := "pricing.batch_apply", ""
	if sel.productID != uuid.Nil {
		action, resource = "pricing.product.apply", sel.productID.String()
	}
	s.writeApplyOpLog(ctx, adminID, action, resource, body.Platform, rule, summary)
	return summary, nil
}
