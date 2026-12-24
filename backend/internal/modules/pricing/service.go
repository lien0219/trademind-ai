package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/operationlog"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/settings"
	"gorm.io/gorm"
)

// Service applies publish pricing rules to local product_skus.price only.
type Service struct {
	DB       *gorm.DB
	Settings *settings.Service
	OpLog    *operationlog.Service
}

func (s *Service) defaultRule(ctx context.Context, platform string, override Rule) (Rule, string, error) {
	curr := "CNY"
	if s == nil || s.Settings == nil {
		r := RuleFromSettingsMap(nil)
		return MergeRule(r, override), curr, nil
	}
	m, err := s.Settings.PlainByGroup(ctx, 0, "pricing")
	if err != nil {
		return Rule{}, curr, err
	}
	if v := strings.TrimSpace(m["default_currency"]); v != "" {
		curr = v
	}
	base := RuleFromSettingsMap(settings.PricingRuleFromMap(m, platform))
	return MergeRule(base, override), curr, nil
}

func (s *Service) batchMax(ctx context.Context) int {
	if s == nil || s.Settings == nil {
		return 500
	}
	m, err := s.Settings.PlainByGroup(ctx, 0, "pricing")
	if err != nil {
		return 500
	}
	return settings.PricingBatchMaxFromMap(m)
}

func skuBasePrice(row product.ProductSKU) float64 {
	if row.CostPrice != nil && *row.CostPrice > 0 {
		return *row.CostPrice
	}
	if row.Price != nil && *row.Price > 0 {
		return *row.Price
	}
	return 0
}

func buildPreviewLine(row product.ProductSKU, prodID uuid.UUID, calc CalculateResult, rule Rule) PreviewLine {
	cur := row.Price
	delta := calc.CalculatedPrice
	if cur != nil {
		delta = calc.CalculatedPrice - *cur
	}
	basis := "missing"
	switch {
	case rule.CostSource == "manual" && rule.ManualCostPrice != nil && *rule.ManualCostPrice >= 0:
		basis = "manual"
	case row.CostPrice != nil && *row.CostPrice > 0:
		basis = "sku_cost"
	case row.Price != nil && *row.Price > 0:
		basis = "current_price"
	}
	floor := coalesceMinPub(rule.MinPublishPrice, row.MinPublishPrice)
	below := (floor != nil && calc.CalculatedPrice < *floor) ||
		(rule.MinProfit > 0 && calc.EstimatedProfit < rule.MinProfit) ||
		(rule.MinMarginPercent > 0 && calc.ProfitMarginPercent < rule.MinMarginPercent)
	return PreviewLine{
		CostBasis:           basis,
		BasePrice:           calc.BasePrice,
		ShippingCost:        calc.ShippingCost,
		Currency:            calc.Currency,
		Placeholder:         product.IsCompatibilityPlaceholderSKU(row),
		BelowProtection:     below,
		ProductSKUID:        row.ID.String(),
		ProductID:           prodID.String(),
		SKUCode:             row.SKUCode,
		SKUName:             row.SKUName,
		CostPrice:           row.CostPrice,
		CurrentPrice:        cur,
		LandedCost:          calc.LandedCost,
		CommissionFee:       calc.CommissionFee,
		CalculatedPrice:     calc.CalculatedPrice,
		EstimatedProfit:     calc.EstimatedProfit,
		ProfitMarginPercent: calc.ProfitMarginPercent,
		Delta:               roundMoney(delta),
	}
}

// Calculate runs a single SKU or explicit price trial.
func (s *Service) Calculate(ctx context.Context, body CalculateBody) (*CalculateResponse, error) {
	if s == nil || s.DB == nil {
		return nil, fmt.Errorf("pricing unavailable")
	}
	rule, curr, err := s.defaultRule(ctx, body.Platform, body.Rule)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(body.Currency) != "" {
		curr = strings.TrimSpace(body.Currency)
	}

	var cost, current *float64
	base := 0.0
	if body.ProductSKUID != nil && *body.ProductSKUID != uuid.Nil {
		var row product.ProductSKU
		products, err := s.visibleProducts(ctx, s.DB)
		if err != nil {
			return nil, err
		}
		if err := s.DB.WithContext(ctx).Where("product_id IN (?)", products.Select("products.id")).First(&row, "id = ?", *body.ProductSKUID).Error; err != nil {
			return nil, err
		}
		cost = row.CostPrice
		current = row.Price
		base = skuBasePrice(row)
		if body.BasePrice != nil {
			base = *body.BasePrice
		}
		if body.CostPrice != nil {
			cost = body.CostPrice
			if *body.CostPrice > 0 {
				base = *body.CostPrice
			}
		}
	} else {
		if body.CostPrice != nil && *body.CostPrice > 0 {
			cost = body.CostPrice
			base = *body.CostPrice
		} else if body.BasePrice != nil {
			base = *body.BasePrice
		}
	}
	if body.BasePrice != nil && body.ProductSKUID == nil {
		base = *body.BasePrice
	}

	calc := CalculatePublishPrice(CalculateInput{
		BasePrice:       base,
		CostPrice:       cost,
		CurrentPrice:    current,
		MinPublishPrice: rowMinPub(body, rule),
		Rule:            rule,
	}, curr)
	return &CalculateResponse{
		BasePrice:           calc.BasePrice,
		CostPrice:           calc.CostPrice,
		CurrentPrice:        calc.CurrentPrice,
		LandedCost:          calc.LandedCost,
		ShippingCost:        calc.ShippingCost,
		CommissionFee:       calc.CommissionFee,
		CalculatedPrice:     calc.CalculatedPrice,
		EstimatedProfit:     calc.EstimatedProfit,
		ProfitMarginPercent: calc.ProfitMarginPercent,
		Currency:            calc.Currency,
	}, nil
}

func rowMinPub(body CalculateBody, rule Rule) *float64 {
	if rule.MinPublishPrice != nil {
		return rule.MinPublishPrice
	}
	return nil
}

func (s *Service) planForSKU(row product.ProductSKU, prodID uuid.UUID, rule Rule, currency string) PreviewLine {
	base := skuBasePrice(row)
	calc := CalculatePublishPrice(CalculateInput{
		BasePrice:       base,
		CostPrice:       row.CostPrice,
		CurrentPrice:    row.Price,
		MinPublishPrice: coalesceMinPub(rule.MinPublishPrice, row.MinPublishPrice),
		Rule:            rule,
	}, currency)
	return buildPreviewLine(row, prodID, calc, rule)
}

func coalesceMinPub(a, b *float64) *float64 {
	if a != nil && *a > 0 {
		return a
	}
	if b != nil && *b > 0 {
		return b
	}
	return nil
}

func batchScopePresent(body BatchApplyBody) bool {
	if len(body.ProductIDs) > 0 {
		return true
	}
	f := body.Filters
	if strings.TrimSpace(f.Status) != "" {
		return true
	}
	if strings.TrimSpace(f.Source) != "" {
		return true
	}
	if strings.TrimSpace(f.Keyword) != "" {
		return true
	}
	return false
}

func (s *Service) writeApplyOpLog(ctx context.Context, adminID *uuid.UUID, action, productID, platform string, rule Rule, sum *ApplySummary) {
	if s == nil || s.OpLog == nil || sum == nil {
		return
	}
	payload := map[string]any{
		"productId":                 productID,
		"skuCount":                  sum.SKUCount,
		"updated":                   sum.Updated,
		"platform":                  strings.TrimSpace(platform),
		"markupType":                rule.MarkupType,
		"markupPercent":             rule.MarkupPercent,
		"markupAmount":              rule.MarkupAmount,
		"markupMultiplier":          rule.MarkupMultiplier,
		"shippingCost":              rule.ShippingCost,
		"platformCommissionPercent": rule.PlatformCommissionPercent,
		"minProfit":                 rule.MinProfit,
		"roundingMode":              rule.RoundingMode,
	}
	b, _ := json.Marshal(payload)
	_ = s.OpLog.WriteBackground(ctx, operationlog.WriteOpts{
		AdminUserID: adminID,
		Action:      action,
		Resource:    "pricing",
		ResourceID:  productID,
		Status:      "success",
		Message:     string(b),
	})
}
