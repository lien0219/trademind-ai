package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type networkKey struct{}

func networkFrom(ctx context.Context) string { n, _ := ctx.Value(networkKey{}).(string); return n }

func maskedNetwork(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	a = a.Unmap().WithZone("")
	bits := 48
	if a.Is4() {
		bits = 24
	}
	return netip.PrefixFrom(a, bits).Masked().String()
}

func effectiveLimit(tenant, client int) int {
	if client > 0 && (tenant <= 0 || client < tenant) {
		return client
	}
	return tenant
}

func validPolicy(p Policy) bool {
	return p.RPM >= 1 && p.RPM <= 600 && p.Concurrency >= 0 && p.Concurrency <= 32 && p.DailyLimit >= 0 && p.DailyLimit <= 1000000 && p.HeavyLimit >= 0 && p.HeavyLimit <= 50000 && p.BatchLimit >= 0 && p.BatchLimit <= 8 && p.RetentionDays >= 0 && p.RetentionDays <= 3650 && p.AIBudget >= 0 && p.AIBudget <= 100000000 && p.AIReserve >= 0 && p.AIReserve <= p.AIBudget && (p.AIBudget == 0 || p.AIReserve > 0)
}

func validGrant(in clientInput) bool {
	return strings.TrimSpace(in.Name) != "" && len([]rune(in.Name)) <= 80 && len([]rune(in.Note)) <= 200 && in.Days >= 1 && in.Days <= 90 && len(in.Tools) > 0 && in.RPM >= 0 && in.RPM <= 600 && in.DailyLimit >= 0 && in.DailyLimit <= 1000000
}

func dayStart(at time.Time) time.Time { return at.UTC().Truncate(24 * time.Hour) }

func fallback(n, d int) int {
	if n == 0 {
		return d
	}
	return n
}

func (p Policy) normalized() Policy {
	p.DailyLimit = fallback(p.DailyLimit, 10000)
	p.Concurrency = fallback(p.Concurrency, 4)
	p.HeavyLimit = fallback(p.HeavyLimit, 500)
	p.BatchLimit = fallback(p.BatchLimit, 8)
	p.RetentionDays = fallback(p.RetentionDays, 90)
	return p
}

func reserved(tx *gorm.DB, tenant int64, now time.Time) (int64, error) {
	var n int64
	err := tx.Model(&Review{}).Select("COALESCE(SUM(reservation),0)").Where("tenant_id = ? AND reserved_at >= ?", tenant, dayStart(now)).Scan(&n).Error
	return n, err
}

// This is an up-front administrative reservation, never an actual vendor bill.
// Unknown outcomes consume the reservation too, so there is no blind retry.
func reserveJob(tx *gorm.DB, p Policy, r *Review) error {
	if r.Tool == "create_collection_task" {
		return nil
	}
	if p.AIReserve <= 0 || p.AIBudget <= 0 {
		return limited
	}
	now := time.Now().UTC()
	used, err := reserved(tx, p.TenantID, now)
	if err != nil {
		return err
	}
	if used > p.AIBudget-p.AIReserve {
		return limited
	}
	r.Reservation = p.AIReserve
	r.ReservedAt = &now
	return nil
}

// One durable row per admitted call. The policy lock serializes admission across
// replicas. Old in-flight rows are never counted as successful executions.
func (s *Server) begin(ctx context.Context, cl Client, t tool, ev *Event) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := policy(tx, cl.TenantID, true)
		if err != nil {
			return err
		}
		p = p.normalized()
		var current Client
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", cl.TenantID, cl.ID).Take(&current).Error; err != nil {
			return err
		}
		if !p.Enabled || !available(t, p) || !slices.Contains(p.Tools, t.Name) || !slices.Contains(current.Tools, t.Name) || current.Revision != cl.Revision || current.TokenHash != cl.TokenHash || current.Paused || current.RevokedAt != nil || !current.TokenUntil.After(time.Now()) || !current.ExpiresAt.After(time.Now()) {
			return denied
		}
		now := time.Now().UTC()
		var counts struct{ Total, Own, Heavy, Running int64 }
		err = tx.Model(&Event{}).Select(`count(*) as total, count(case when client_id = ? then 1 end) as own, count(case when heavy then 1 end) as heavy`, cl.ID).Where("tenant_id = ? AND kind = ? AND created_at >= ?", cl.TenantID, "call", dayStart(now)).Scan(&counts).Error
		if err != nil {
			return err
		}
		if err = tx.Model(&Event{}).Where("tenant_id = ? AND client_id = ? AND kind = ? AND status = ? AND created_at > ?", cl.TenantID, cl.ID, "call", "started", now.Add(-45*time.Second)).Count(&counts.Running).Error; err != nil {
			return err
		}
		if counts.Total >= int64(p.DailyLimit) || counts.Own >= int64(effectiveLimit(p.DailyLimit, current.DailyLimit)) || counts.Running >= int64(p.Concurrency) || (t.Heavy && counts.Heavy >= int64(p.HeavyLimit)) {
			return limited
		}
		return tx.Create(ev).Error
	})
}

func (s *Server) call(ctx context.Context, cl Client, t tool, raw []byte) (out *sdk.CallToolResult) {
	start := time.Now()
	trace := uuid.NewString()
	ev := Event{ID: uuid.New(), ClientID: cl.ID, TenantID: cl.TenantID, Owner: cl.Owner, Action: t.Name, Kind: "call", Heavy: t.Heavy, Status: "started", TraceID: trace}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := s.begin(ctx, cl, t, &ev); err != nil {
		if errors.Is(err, limited) {
			ev.Status = "limited"
			ev.Kind = "quota"
			ev.ErrorCode = "QUOTA_EXCEEDED"
			if logErr := s.DB.WithContext(ctx).Create(&ev).Error; logErr != nil {
				return failure(errAudit, trace)
			}
		}
		return failure(err, trace)
	}
	var err error
	defer func() {
		if recover() != nil {
			err = errContract
		}
		status, code := "success", ""
		if err != nil {
			out = failure(err, trace)
			status = "failed"
			code = classify(err).Code
		}
		final, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		update := s.DB.WithContext(final).Model(&Event{}).Where("tenant_id = ? AND id = ?", cl.TenantID, ev.ID).Updates(object{"status": status, "duration_ms": time.Since(start).Milliseconds(), "error_code": code, "summary": ev.Summary, "review_id": ev.ReviewID})
		if update.Error != nil || update.RowsAffected != 1 {
			out = failure(errAudit, trace)
		}
	}()
	args, err := t.parse(raw)
	if err != nil {
		return nil
	}
	if ids, ok := args["productIds"].([]any); ok && len(ids) > cl.BatchLimit {
		err = limited
		return nil
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ev.Summary = strings.Join(keys, ",")
	var result object
	switch {
	case t.Mode != "read":
		result, err = s.submit(ctx, cl, t, args)
	case t.Name == "get_review_status":
		result, err = s.reviewStatus(s.DB.WithContext(ctx), cl, args["id"].(string))
	case len(t.steps) > 0:
		result, err = s.runReview(ctx, t, args)
	default:
		result, err = s.read(ctx, t.Name, args)
	}
	if err != nil {
		return nil
	}
	if result == nil {
		err = errContract
		return nil
	}
	if id, ok := result["reviewId"].(uuid.UUID); ok {
		ev.ReviewID = &id
	}
	result["success"] = true
	result["schemaVersion"] = contractVersion
	result["traceId"] = trace
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	if len(encoded) > 256<<10 {
		err = errSize
		return nil
	}
	var wire object
	if json.Unmarshal(encoded, &wire) != nil || t.outValidator.Validate(wire) != nil {
		err = errContract
		return nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(encoded)}}, StructuredContent: result}
}
