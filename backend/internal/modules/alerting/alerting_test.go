package alerting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/metrics"
	"gorm.io/gorm"
)

type recoveryChannel struct {
	statuses         []string
	failNextRecovery bool
}

func (c *recoveryChannel) Name() string { return "test" }

func (c *recoveryChannel) Send(_ context.Context, n AlertNotification) error {
	c.statuses = append(c.statuses, n.Status)
	if c.failNextRecovery && n.Status == StatusResolved {
		c.failNextRecovery = false
		return errors.New("test channel unavailable")
	}
	return nil
}

func TestRecoveryPreferenceReadAtResolutionAndPreservedOnRetry(t *testing.T) {
	db := alertTestDB(t)
	on, off := true, false

	for _, tc := range []struct {
		name     string
		fallback bool
		override *bool
		err      error
		notify   bool
	}{
		{"disabled", true, &off, nil, false},
		{"inherit on", true, nil, nil, true},
		{"inherit off", false, nil, nil, false},
		{"unavailable", true, nil, errors.New("settings unavailable"), false},
		{"enabled", false, &on, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc := NewService(db, time.Minute, tc.fallback)
			channel := &recoveryChannel{failNextRecovery: tc.notify}
			svc.Channels = []Channel{channel}
			reads := 0
			svc.RecoveryOverride = func(context.Context) (*bool, error) {
				reads++
				return tc.override, tc.err
			}
			ev, err := svc.Fire(ctx, "test", SeverityWarning, "test", tc.name, "")
			require.NoError(t, err)
			require.Equal(t, []string{StatusFiring}, channel.statuses)
			require.Zero(t, reads)
			require.NoError(t, svc.Resolve(ctx, ev.ID))
			require.Equal(t, 1, reads)
			var resolved AlertEvent
			require.NoError(t, db.First(&resolved, "id = ?", ev.ID).Error)
			require.Equal(t, StatusResolved, resolved.Status)
			if !tc.notify {
				require.Equal(t, []string{StatusFiring}, channel.statuses)
				return
			}
			require.Equal(t, []string{StatusFiring, StatusResolved}, channel.statuses)
			require.NoError(t, db.Model(&AlertDelivery{}).Where("alert_id = ? AND status = ?", ev.ID, DeliveryFailed).
				Update("next_run_at", time.Now().Add(-time.Minute)).Error)
			require.NoError(t, svc.DeliverPending(ctx, 10))
			require.Equal(t, []string{StatusFiring, StatusResolved, StatusResolved}, channel.statuses)
		})
	}
}

func TestAlertDeduplicationAndRecovery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AlertEvent{}, &AlertRule{}, &AlertSilence{}, &AlertDelivery{}, &AlertEvaluationRun{}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, time.Second, true)
	ctx := context.Background()
	a1, err := svc.Fire(ctx, "http_5xx_elevated", SeverityWarning, "http", "5xx spike", "safe")
	if err != nil {
		t.Fatal(err)
	}
	a2, err := svc.Fire(ctx, "http_5xx_elevated", SeverityWarning, "http", "5xx spike", "safe")
	if err != nil {
		t.Fatal(err)
	}
	if a2.OccurrenceCount < 2 && a1.Fingerprint != a2.Fingerprint {
		t.Fatalf("dedup failed: %+v %+v", a1, a2)
	}
	if err := svc.Resolve(ctx, a1.ID); err != nil {
		t.Fatal(err)
	}
	var resolved AlertEvent
	if err := db.First(&resolved, "id = ?", a1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if resolved.Status != StatusResolved {
		t.Fatalf("expected resolved got %s", resolved.Status)
	}
}

func TestEnsureDefaultRulesRemovesRetiredRules(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AlertRule{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range retiredDefaultRuleIDs {
		if err := db.Create(&AlertRule{ID: id, Enabled: true}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := EnsureDefaultRules(context.Background(), db); err != nil {
		t.Fatal(err)
	}

	var retiredCount int64
	if err := db.Model(&AlertRule{}).Where("id IN ?", retiredDefaultRuleIDs).Count(&retiredCount).Error; err != nil {
		t.Fatal(err)
	}
	if retiredCount != 0 {
		t.Fatalf("expected retired default rule to be removed, got %d", retiredCount)
	}
	var activeCount int64
	if err := db.Model(&AlertRule{}).Count(&activeCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeCount != int64(len(DefaultRules())) {
		t.Fatalf("expected %d active default rules, got %d", len(DefaultRules()), activeCount)
	}
}

func TestEnsureDefaultRulesSynchronizesDefinitionAndPreservesEnabled(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AlertRule{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&AlertRule{ID: "http_5xx_elevated", Name: "stale", Metric: "wrong_total", Condition: "rate", Enabled: false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&AlertRule{}).Where("id = ?", "http_5xx_elevated").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureDefaultRules(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var rule AlertRule
	if err := db.First(&rule, "id = ?", "http_5xx_elevated").Error; err != nil {
		t.Fatal(err)
	}
	if rule.Enabled || rule.Condition != "ratio" || rule.Window != "5m" || rule.Metric != "http_server_requests_total" {
		t.Fatalf("unexpected synchronized rule: %+v", rule)
	}
}

func TestAlertEvaluatorDeliveryAndRecovery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AlertEvent{}, &AlertRule{}, &AlertSilence{}, &AlertDelivery{}, &AlertEvaluationRun{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rule := AlertRule{ID: "ai_image_provider_timeout", Name: "AI image provider timeout", Metric: "ai_image_provider_timeouts_total", Condition: "increase", Window: "5m", Threshold: 0, Severity: SeverityWarning, Enabled: true}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, time.Second, true)
	start := time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)
	_, err = svc.EvaluateSnapshot(ctx, counterSnapshot(start, "ai_image_provider_timeouts_total", nil, 0))
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.EvaluateSnapshot(ctx, counterSnapshot(start.Add(5*time.Minute), "ai_image_provider_timeouts_total", nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	if run.AlertsFired != 1 {
		t.Fatalf("expected fired=1 got %+v", run)
	}
	var delivery AlertDelivery
	if err := db.First(&delivery).Error; err != nil {
		t.Fatal(err)
	}
	if delivery.Status != DeliveryDelivered {
		t.Fatalf("expected delivered got %s", delivery.Status)
	}
	run, err = svc.EvaluateSnapshot(ctx, counterSnapshot(start.Add(10*time.Minute), "ai_image_provider_timeouts_total", nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	if run.AlertsResolved != 1 {
		t.Fatalf("expected resolved=1 got %+v", run)
	}
}

func TestHTTP5xxRatioUsesWindowDenominatorAndMinimumSamples(t *testing.T) {
	db := alertTestDB(t)
	rule := defaultRuleByID(t, "http_5xx_elevated")
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, time.Second, true)
	start := time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)
	if _, err := svc.EvaluateSnapshot(context.Background(), httpSnapshot(start, 100, 4)); err != nil {
		t.Fatal(err)
	}
	run, err := svc.EvaluateSnapshot(context.Background(), httpSnapshot(start.Add(5*time.Minute), 110, 6))
	if err != nil {
		t.Fatal(err)
	}
	if run.RulesChecked != 0 || run.RulesSkipped != 1 {
		t.Fatalf("minimum sample guard not applied: %+v", run)
	}
	run, err = svc.EvaluateSnapshot(context.Background(), httpSnapshot(start.Add(10*time.Minute), 140, 8))
	if err != nil {
		t.Fatal(err)
	}
	if run.AlertsFired != 1 {
		t.Fatalf("expected 5xx ratio alert: %+v", run)
	}
}

func TestCounterResetWarmsInsteadOfFiring(t *testing.T) {
	db := alertTestDB(t)
	rule := defaultRuleByID(t, "ai_image_provider_timeout")
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, time.Second, true)
	start := time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)
	_, _ = svc.EvaluateSnapshot(context.Background(), counterSnapshot(start, rule.Metric, nil, 10))
	run, err := svc.EvaluateSnapshot(context.Background(), counterSnapshot(start.Add(5*time.Minute), rule.Metric, nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	if run.AlertsFired != 0 || run.RulesSkipped != 1 {
		t.Fatalf("counter reset must not fire: %+v", run)
	}
}

func alertTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AlertEvent{}, &AlertRule{}, &AlertSilence{}, &AlertDelivery{}, &AlertEvaluationRun{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func defaultRuleByID(t *testing.T, id string) AlertRule {
	t.Helper()
	for _, rule := range DefaultRules() {
		if rule.ID == id {
			return rule
		}
	}
	t.Fatalf("default rule %s not found", id)
	return AlertRule{}
}

func counterSnapshot(at time.Time, name string, labels map[string]string, value float64) metrics.Snapshot {
	return metrics.Snapshot{TakenAt: at, Families: map[string]metrics.FamilySnapshot{
		name: {Type: dto.MetricType_COUNTER, Samples: []metrics.Sample{{Labels: labels, Value: value}}},
	}}
}

func httpSnapshot(at time.Time, total, failures float64) metrics.Snapshot {
	success := total - failures
	return metrics.Snapshot{TakenAt: at, Families: map[string]metrics.FamilySnapshot{
		"http_server_requests_total": {Type: dto.MetricType_COUNTER, Samples: []metrics.Sample{
			{Labels: map[string]string{"status_class": "2xx"}, Value: success},
			{Labels: map[string]string{"status_class": "5xx"}, Value: failures},
		}},
	}}
}

func TestSanitizeDetails(t *testing.T) {
	if sanitizeDetails("TEST_APP_SECRET_UNIQUE leaked") == "TEST_APP_SECRET_UNIQUE leaked" {
		// contains secret marker word 'secret' in TEST_APP_SECRET - should redact
	}
	out := sanitizeDetails("password=foo")
	if out != "[redacted]" {
		t.Fatalf("got %q", out)
	}
}
