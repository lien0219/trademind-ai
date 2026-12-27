package procurement

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"gorm.io/gorm"
)

var errInvalidAnalysis = errors.New("invalid replenishment analysis filter")

// Nil metrics distinguish unavailable evidence from a verified zero. No field
// here is used by the procurement state machine or suggestion hash.
type StockAnalysis struct {
	Days                  int      `json:"days"`
	Risk                  string   `json:"risk"`
	Outbound              *int64   `json:"outbound,omitempty"`
	SalesReturns          *int64   `json:"salesReturns,omitempty"`
	RefundRestores        *int64   `json:"refundRestores,omitempty"`
	DailyOutbound         *float64 `json:"dailyOutbound,omitempty"`
	AverageOnHand         *float64 `json:"averageOnHand,omitempty"`
	Turnover              *float64 `json:"turnover,omitempty"`
	CoverageDays          *float64 `json:"coverageDays,omitempty"`
	ProjectedCoverageDays *float64 `json:"projectedCoverageDays,omitempty"`
	LeadTimeDays          *int     `json:"leadTimeDays,omitempty"`
	LeadDemand            *int64   `json:"leadDemand,omitempty"`
	LeadGap               *int64   `json:"leadGap,omitempty"`
	ReferenceQuantity     *int64   `json:"referenceQuantity,omitempty"`
}

// Health covers the whole selected warehouse search, before risk and page.
// The cost reference is a current supplier quote, never a booked valuation.
type StockHealth struct {
	Total       int               `json:"total"`
	Counts      map[string]int    `json:"counts"`
	ExcessUnits int64             `json:"excessUnits"`
	Unpriced    int               `json:"unpriced"`
	QuoteMinor  map[string]string `json:"quoteMinor"`
}

func stockHealth(rows []ReplenishmentSuggestion) *StockHealth {
	health := &StockHealth{Total: len(rows), Counts: map[string]int{}, QuoteMinor: map[string]string{}}
	totals := map[string]*big.Int{}
	for _, row := range rows {
		risk := row.Analysis.Risk
		health.Counts[risk]++
		if risk != "slow_moving" && risk != "high_cover" {
			continue
		}
		units := int64(row.AvailableStock)
		health.ExcessUnits += units
		if len(row.SupplierOptions) != 1 {
			health.Unpriced++
			continue
		}
		quote := row.SupplierOptions[0]
		currency := strings.ToUpper(strings.TrimSpace(quote.Currency))
		if quote.UnitCostMinor < 0 || len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			health.Unpriced++
			continue
		}
		if totals[currency] == nil {
			totals[currency] = new(big.Int)
		}
		value := new(big.Int).Mul(big.NewInt(quote.UnitCostMinor), big.NewInt(units))
		totals[currency].Add(totals[currency], value)
	}
	for currency, total := range totals {
		health.QuoteMinor[currency] = total.String()
	}
	return health
}

func validAnalysisFilter(days int, risk string) bool {
	if days == 0 {
		return risk == ""
	}
	if days != 7 && days != 30 && days != 90 {
		return false
	}
	switch risk {
	case "slow_moving":
		return days == 90
	case "", inventory.FlowShort, inventory.FlowMismatch, "out_of_stock", "no_outbound", "lead_shortfall", "inbound_dependent", "lead_unknown", "covered", "high_cover":
		return true
	default:
		return false
	}
}

func (s *Service) ListReplenishmentSuggestions(ctx context.Context, tenantID int64, q ReplenishmentQuery) (*ReplenishmentResult, error) {
	q.Risk = strings.TrimSpace(q.Risk)
	if (q.Health && (q.AnalysisDays == 0 || q.Export)) || !validAnalysisFilter(q.AnalysisDays, q.Risk) {
		return nil, errInvalidAnalysis
	}
	if q.AnalysisDays == 0 || s == nil || s.DB == nil {
		return s.listSuggestions(ctx, tenantID, q)
	}
	if q.Health {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	var result *ReplenishmentResult
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		read := *s
		read.DB = tx
		var err error
		result, err = read.listSuggestions(ctx, tenantID, q)
		return err
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) analyzeSuggestions(ctx context.Context, tenantID int64, q ReplenishmentQuery, rows []ReplenishmentSuggestion, asOf time.Time) error {
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		if !strings.HasPrefix(rows[i].Status, "blocked_inventory_") {
			ids = append(ids, rows[i].ProductSKUID)
		}
	}
	flows, err := inventory.ReadWarehouseFlows(ctx, s.DB, tenantID, q.WarehouseID, ids, q.AnalysisDays, asOf)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Analysis = stockAnalysis(rows[i], flows[rows[i].ProductSKUID], q.AnalysisDays)
	}
	return nil
}

func stockAnalysis(row ReplenishmentSuggestion, flow inventory.WarehouseFlow, days int) *StockAnalysis {
	a := &StockAnalysis{Days: days, Risk: inventory.FlowMismatch}
	if strings.HasPrefix(row.Status, "blocked_inventory_") {
		return a
	}
	if flow.State == inventory.FlowShort {
		a.Risk = inventory.FlowShort
		return a
	}
	if flow.State != inventory.FlowVerified {
		return a
	}
	// Bound arithmetic before adding incoming quantities or multiplying by days.
	for _, v := range []int{row.AvailableStock, row.PendingPurchase, row.InTransitTransfer, row.SafetyStock} {
		if v < 0 || int64(v) > 10_000_000_000 {
			return a
		}
	}
	a.Outbound = &flow.Outbound
	a.SalesReturns = &flow.SalesReturns
	a.RefundRestores = &flow.RefundRestores
	a.DailyOutbound = roundedMetric(float64(flow.Outbound)/float64(days), 1000)
	a.AverageOnHand = roundedMetric(flow.AverageOnHand, 100)
	if flow.AverageOnHand > 0 {
		a.Turnover = roundedMetric(float64(flow.Outbound)/flow.AverageOnHand, 1000)
	}
	if flow.Outbound == 0 {
		a.Risk = "no_outbound"
		if row.AvailableStock == 0 {
			a.Risk = "out_of_stock"
		} else if days == 90 && flow.ContinuouslyStocked {
			a.Risk = "slow_moving"
		}
		return a
	}
	available := int64(row.AvailableStock)
	projected := available + int64(row.InTransitTransfer) + int64(row.PendingPurchase)
	coverage := func(units int64) *float64 {
		value := float64(units*int64(days)*100/flow.Outbound) / 100
		return &value
	}
	a.CoverageDays = coverage(available)
	a.ProjectedCoverageDays = coverage(projected)
	a.Risk = "lead_unknown"
	if len(row.SupplierOptions) == 1 {
		option := row.SupplierOptions[0]
		lead := option.LeadTimeDays
		if lead > 0 && lead <= 3650 {
			// Round only once, from the exact integer ratio, not the displayed daily rate.
			demand := (flow.Outbound*int64(lead) + int64(days) - 1) / int64(days)
			need := demand + int64(row.SafetyStock)
			gap := max(int64(0), need-projected)
			a.LeadTimeDays = &lead
			a.LeadDemand = &demand
			a.LeadGap = &gap
			if option.MinOrderQty >= 1 && option.MinOrderQty <= maxQuantity {
				moq := int64(option.MinOrderQty)
				qty := ((gap + moq - 1) / moq) * moq
				if qty <= maxQuantity {
					a.ReferenceQuantity = &qty
				}
			}
			switch {
			case projected < need:
				a.Risk = "lead_shortfall"
			case available < need:
				a.Risk = "inbound_dependent"
			default:
				a.Risk = "covered"
			}
		}
	}
	if available == 0 {
		a.Risk = "out_of_stock"
	} else if available*int64(days) >= 90*flow.Outbound && (a.Risk == "covered" || a.Risk == "lead_unknown") {
		a.Risk = "high_cover"
	}
	return a
}

func roundedMetric(value, scale float64) *float64 {
	rounded := math.Round(value*scale) / scale
	return &rounded
}

var analysisCSVHeaders = []string{"分析天数", "库存风险", "订单出库", "销售退货入库", "退款回补", "日均出库", "平均在手", "数量周转次数", "可用覆盖天数", "含在途覆盖天数", "参考交期天数", "交期需求", "交期缺口", "交期参考量"}

func analysisCSV(a *StockAnalysis) []string {
	if a == nil {
		return make([]string, len(analysisCSVHeaders))
	}
	count := func(v *int64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatInt(*v, 10)
	}
	number := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	lead := ""
	if a.LeadTimeDays != nil {
		lead = strconv.Itoa(*a.LeadTimeDays)
	}
	return []string{strconv.Itoa(a.Days), a.Risk, count(a.Outbound), count(a.SalesReturns), count(a.RefundRestores), number(a.DailyOutbound), number(a.AverageOnHand), number(a.Turnover), number(a.CoverageDays), number(a.ProjectedCoverageDays), lead, count(a.LeadDemand), count(a.LeadGap), count(a.ReferenceQuantity)}
}
