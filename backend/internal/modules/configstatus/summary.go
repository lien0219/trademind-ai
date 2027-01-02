package configstatus

import (
	"context"
	"github.com/google/uuid"
)

// DashboardSummary is a compact config health snapshot for the operations dashboard.
type DashboardSummary struct {
	TotalItems      int `json:"totalItems"`
	RiskCount       int `json:"riskCount"`
	IncompleteCount int `json:"incompleteCount"`
	BlockedCount    int `json:"blockedCount"`
}

// DashboardSummary builds a lightweight config status count (no large payloads).
func (s *Service) DashboardSummary(ctx context.Context) (*DashboardSummary, error) {
	return s.dashboardSummary(ctx, statusRead{summary: true})
}

func (s *Service) TenantDashboardSummary(ctx context.Context, tenantID int64, shops []uuid.UUID) (*DashboardSummary, error) {
	return s.dashboardSummary(ctx, statusRead{tenant: &tenantID, shops: shops, summary: true})
}

func (s *Service) dashboardSummary(ctx context.Context, snapshot statusRead) (*DashboardSummary, error) {
	ov, err := s.build(ctx, snapshot)
	if err != nil || ov == nil {
		return nil, err
	}
	out := &DashboardSummary{TotalItems: len(ov.Items)}
	for _, it := range ov.Items {
		switch it.Status {
		case StatusNotConfigured, StatusConfigError, StatusAwaitingCredential, StatusAwaitingPublicURL, StatusAbnormal:
			out.RiskCount++
			out.IncompleteCount++
		case StatusUnsupported, StatusDisabled:
			out.BlockedCount++
		}
	}
	return out, ctx.Err()
}
