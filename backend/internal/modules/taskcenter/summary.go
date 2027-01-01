package taskcenter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
)

// Mark counters span the filtered population before hiding handled or ignored
// rows. Every other counter and total describes the visible population.
func (su *FailuresSummary) visible(p ListFailureParams, ignored, handled bool, n int64) bool {
	if ignored {
		su.IgnoredCount += n
	}
	if handled {
		su.HandledCount += n
	}
	switch {
	case p.RequireIgnored:
		return ignored
	case p.RequireHandled:
		return handled
	default:
		return p.IncludeMarked || !ignored && !handled
	}
}

func (s *Service) summarize(ctx context.Context, p ListFailureParams, now time.Time) (FailuresSummary, error) {
	return s.summarizeSources(ctx, p, now, nil)
}

// With a page merge, defer only the sources which need Go classification.
// SQL aggregates stay on their existing fast path.
func (s *Service) summarizeSources(ctx context.Context, p ListFailureParams, now time.Time, stream map[string]bool) (FailuresSummary, error) {
	su := FailuresSummary{ByType: map[string]int64{}, ByPlatform: map[string]int64{}}
	types := taskTypesFor(p)
	if len(types) == 0 {
		return su, fmt.Errorf("%w: invalid taskType", errTaskInvalidRequest)
	}
	all := p
	all.IncludeMarked, all.RequireIgnored, all.RequireHandled = true, false, false
	for _, kind := range types {
		if err := ctx.Err(); err != nil {
			return FailuresSummary{}, err
		}
		if !sourceApplicable(kind, p) {
			continue
		}
		// AI retryability depends on provider classification. Keywords include
		// mapped labels, and recovery may depend on the source's structured output.
		if p.Keyword == "" && p.Severity == "" && p.FailureCategory == "" && p.RecoveryStatus == "" && !p.IncludeResolved && kind != TaskTypeAIImage && kind != TaskTypeAIText && kind != TaskTypeCustomerFailure && s.DB.Dialector.Name() == "postgres" {
			if err := s.groupFailures(ctx, kind, all, p, now, &su); err != nil {
				return FailuresSummary{}, err
			}
			continue
		}
		if stream != nil {
			stream[kind] = true
			continue
		}
		buf := sourceBuffer{next: TaskSourceCursor{SourceID: kind}}
		for {
			d, err := s.nextMatch(ctx, &buf, all, now, taskReadBatch)
			if err != nil {
				return FailuresSummary{}, err
			}
			if d == nil {
				break
			}
			if su.visible(p, d.Ignored, d.Handled, 1) {
				su.fillFromMerged([]UnifiedTaskDTO{*d})
			}
		}
	}
	return su, nil
}

// PostgreSQL can group lease-backed tasks without loading task bodies. Keep
// these four normalized families in step with normalizeFromLease.
func (s *Service) groupFailures(ctx context.Context, kind string, all, p ListFailureParams, now time.Time, su *FailuresSummary) error {
	tx := s.sourceRows(ctx, kind, all, now)
	table := sourceTableForType(kind)
	platform := "platform"
	norm := "CASE WHEN status='running' THEN 'lease_expired' ELSE status END"
	var args []any
	if kind == TaskTypeCollect || kind == TaskTypeImage {
		platform = "''"
		if kind == TaskTypeCollect {
			platform = "TRIM(source)"
		}
		norm = "CASE WHEN status='running' THEN 'lease_expired' WHEN status='retrying' AND next_retry_at < ? THEN 'stale' ELSE status END"
		args = append(args, now.Add(-staleRetryAfterDrift*time.Minute))
	}
	mark := "EXISTS (SELECT 1 FROM task_failure_marks m WHERE m.tenant_id=? AND m.task_type=? AND m.source_id=CAST(" + table + ".id AS text) AND m.mark_type=?)"
	args = append(args, p.TenantID, kind, MarkIgnored, p.TenantID, kind, MarkHandled)
	unknown := "FALSE"
	if kind == TaskTypeInventorySync {
		unknown = "LEFT(COALESCE(error_message,''),?)=?"
		args = append(args, len(inventory.UnknownInventoryResult), inventory.UnknownInventoryResult)
	}
	facts := tx.Select(platform+" AS channel,"+norm+" AS normalized,"+mark+" AS ignored,"+mark+" AS handled, "+unknown+" AS uncertain, COALESCE(finished_at,updated_at) AS occurred", args...)
	var groups []struct {
		Channel, Normalized         string
		Ignored, Handled, Uncertain bool
		N                           int64
		Latest                      *time.Time
	}
	err := s.DB.WithContext(ctx).Raw(`SELECT channel, normalized, ignored, handled, uncertain, COUNT(*) AS n, MAX(occurred) AS latest
        FROM (?) AS facts GROUP BY channel, normalized, ignored, handled, uncertain`, facts).Scan(&groups).Error
	if err != nil {
		return err
	}
	for _, g := range groups {
		if p.NormalizedStatus != "" && !strings.EqualFold(p.NormalizedStatus, g.Normalized) {
			continue
		}
		if !su.visible(p, g.Ignored, g.Handled, g.N) {
			continue
		}
		su.ByType[kind] += g.N
		if strings.TrimSpace(g.Channel) != "" {
			su.ByPlatform[g.Channel] += g.N
		}
		switch g.Normalized {
		case NormFailed:
			su.TotalFailed += g.N
			if !g.Uncertain {
				su.RetryableCount += g.N
			}
			if g.Latest != nil && (su.LatestFailedAt == nil || g.Latest.After(*su.LatestFailedAt)) {
				su.LatestFailedAt = g.Latest
			}
		case NormPartialSuccess:
			if kind == TaskTypeOrderSync {
				su.RetryableCount += g.N
			}
		case NormLeaseExpired:
			su.LeaseExpiredTotal += g.N
		case NormStale:
			su.StaleTotal += g.N
		case NormRetrying:
			su.RetryingTotal += g.N
		}
	}
	return nil
}
