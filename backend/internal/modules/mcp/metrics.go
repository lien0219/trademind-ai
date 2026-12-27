package mcp

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"gorm.io/gorm"
)

func scopedEvents(db *gorm.DB, p *adminperm.Principal) *gorm.DB {
	q := db.Model(&Event{}).Where("tenant_id = ?", p.TenantID)
	if !manage(p) {
		q = q.Where("owner = ?", p.UserID)
	}
	return q
}

func (s *Server) events(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, e := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if err != nil || e != nil || page < 1 || page > 10000 || size < 1 || size > 100 {
		reply(c, nil, invalid)
		return
	}
	db := s.DB.WithContext(c.Request.Context())
	pol, err := policy(db, p.TenantID, false)
	if err != nil {
		reply(c, nil, err)
		return
	}
	if a, b := c.Query("start"), c.Query("end"); a != "" && b != "" && a > b {
		reply(c, nil, invalid)
		return
	}
	q := scopedEvents(db, p).Where("created_at >= ?", time.Now().AddDate(0, 0, -pol.RetentionDays))
	for key, col := range map[string]string{"clientId": "client_id", "reviewId": "review_id", "traceId": "trace_id"} {
		if v := c.Query(key); v != "" {
			if _, err := uuid.Parse(v); err != nil {
				reply(c, nil, invalid)
				return
			}
			q = q.Where(col+" = ?", v)
		}
	}
	for key, col := range map[string]string{"action": "action", "status": "status", "kind": "kind"} {
		if v := strings.TrimSpace(c.Query(key)); v != "" {
			if len(v) > 80 {
				reply(c, nil, invalid)
				return
			}
			q = q.Where(col+" = ?", v)
		}
	}
	for key, op := range map[string]string{"start": ">=", "end": "<"} {
		if v := c.Query(key); v != "" {
			at, e := time.Parse(time.DateOnly, v)
			if e != nil {
				reply(c, nil, invalid)
				return
			}
			if key == "end" {
				at = at.AddDate(0, 0, 1)
			}
			q = q.Where("created_at "+op+" ?", at)
		}
	}
	var count int64
	rows := []Event{}
	if err = q.Count(&count).Error; err == nil {
		err = q.Order("created_at desc,id desc").Limit(size).Offset((page - 1) * size).Find(&rows).Error
	}
	reply(c, object{"total": count, "list": rows, "page": page, "pageSize": size}, err)
}

type callStats struct {
	Calls                int64    `json:"calls"`
	Success              int64    `json:"success"`
	Failed               int64    `json:"failed"`
	Active               int64    `json:"active"`
	Average              *float64 `json:"average"`
	DurationPercentile95 *int64   `json:"p95"`
	Heavy                int64    `json:"heavy"`
	Stuck                int64    `json:"stuck"`
}
type bucket struct {
	Key      string `json:"key"`
	Count    int64  `json:"count"`
	Failures int64  `json:"failures"`
}

func (s *Server) stats(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	data, err := s.aggregate(s.DB.WithContext(ctx), p, time.Now().UTC())
	reply(c, data, err)
}

func (s *Server) aggregate(db *gorm.DB, p *adminperm.Principal, now time.Time) (object, error) {
	today := dayStart(now)
	calls := func() *gorm.DB {
		return scopedEvents(db, p).Where("kind = ? AND created_at >= ? AND created_at <= ?", "call", today, now)
	}
	var stats callStats
	columns := `count(*) as calls, count(distinct client_id) as active, count(case when heavy then 1 end) as heavy, count(case when status='success' then 1 end) as success, count(case when status='failed' then 1 end) as failed, avg(case when status in ('success','failed') then duration_ms end) as average, count(case when status='started' and created_at < ? then 1 end) as stuck`
	if err := calls().Select(columns, now.Add(-time.Minute)).Scan(&stats).Error; err != nil {
		return nil, err
	}
	if n := stats.Success + stats.Failed; n > 0 {
		var d []int64
		if err := calls().Where("status IN ?", []string{"success", "failed"}).Order("duration_ms asc").Offset(int((n*95+99)/100-1)).Limit(1).Pluck("duration_ms", &d).Error; err != nil {
			return nil, err
		}
		if len(d) > 0 {
			stats.DurationPercentile95 = &d[0]
		}
	}
	out := object{"today": stats, "asOf": now}
	for _, key := range []string{"action", "error_code"} {
		rows := []bucket{}
		q := calls()
		if key == "error_code" {
			q = q.Where("status = ?", "failed")
		}
		if err := q.Select(key + " as key, count(*) as count, count(case when status='failed' then 1 end) as failures").Group(key).Order("count desc, key asc").Limit(8).Scan(&rows).Error; err != nil {
			return nil, err
		}
		out[key] = rows
	}
	var trend []bucket
	date := "date(created_at)"
	if db.Dialector.Name() == "postgres" {
		date = "to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD')"
	}
	if err := scopedEvents(db, p).Where("kind = ? AND created_at >= ? AND created_at <= ?", "call", today.AddDate(0, 0, -6), now).Select(date + " as key, count(*) as count, count(case when status='failed' then 1 end) as failures").Group(date).Order("key asc").Scan(&trend).Error; err != nil {
		return nil, err
	}
	days := []bucket{}
	for i := -6; i <= 0; i++ {
		b := bucket{Key: today.AddDate(0, 0, i).Format(time.DateOnly)}
		for _, row := range trend {
			if row.Key == b.Key {
				b = row
			}
		}
		days = append(days, b)
	}
	out["trend"] = days
	var limited int64
	if err := scopedEvents(db, p).Where("kind = ? AND created_at >= ?", "quota", today).Count(&limited).Error; err != nil {
		return nil, err
	}
	out["limited"] = limited
	if manage(p) {
		used, err := reserved(db, p.TenantID, now)
		if err != nil {
			return nil, err
		}
		out["reserved"] = used
	}
	return out, nil
}

func (s *Server) diagnostics(c *gin.Context) {
	p := s.principal(c)
	if p == nil {
		return
	}
	db := s.DB.WithContext(c.Request.Context())
	pol, err := policy(db, p.TenantID, false)
	if err != nil {
		reply(c, nil, err)
		return
	}
	enabled := pol.Enabled && !s.EmergencyStop
	cl := Client{Owner: p.UserID, TenantID: p.TenantID, Tools: pol.Tools, BatchLimit: pol.BatchLimit}
	if raw := c.Query("clientId"); raw != "" {
		id, e := uuid.Parse(raw)
		if e != nil {
			reply(c, nil, invalid)
			return
		}
		cl = Client{}
		if db.Where("id = ? AND owner = ? AND tenant_id = ?", id, p.UserID, p.TenantID).Take(&cl).Error != nil {
			reply(c, nil, denied)
			return
		}
		state := s.clientState(db, cl, pol)
		enabled = enabled && (state == "active" || state == "restricted")
	}
	names := []string{}
	if enabled {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Second)
		defer cancel()
		names, err = probe(ctx, s.protocol(cl, pol, p))
	}
	hasJob := false
	for _, name := range names {
		if t, ok := s.find(name); ok && t.Mode == "job" {
			hasJob = true
			break
		}
	}
	reply(c, object{"enabled": enabled, "tools": names, "jobs": hasJob, "oauth": s.oauthEnabled(), "version": contractVersion}, err)
}

// Local MCP discovery only: no bearer is minted or forwarded, no user-supplied
// URL is dialled and no business tool is executed.
func probe(ctx context.Context, server *sdk.Server) ([]string, error) {
	a, b := sdk.NewInMemoryTransports()
	srv, err := server.Connect(ctx, a, nil)
	if err != nil {
		return nil, err
	}
	defer srv.Close()
	client := sdk.NewClient(&sdk.Implementation{Name: "trademind-diagnostics", Version: contractVersion}, nil)
	session, err := client.Connect(ctx, b, nil)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names, nil
}
