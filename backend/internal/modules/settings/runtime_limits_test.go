package settings

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/config"
	"gorm.io/gorm"
)

func runtimeTestService(t *testing.T) (*Service, *config.Config) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.AutoMigrate(&Setting{}))
	cfg := &config.Config{
		CollectBatchMaxURLs: 41, CollectWorkerConcurrency: 3, JWTSecret: "private-test-value",
		CollectRetryBaseDelaySeconds: 30, CollectRetryMaxDelaySeconds: 600,
		ImageRetryBaseDelaySeconds: 30, ImageRetryMaxDelaySeconds: 300,
	}
	limits, err := LoadRuntimeLimits(context.Background(), db, cfg)
	require.NoError(t, err)
	return &Service{DB: db, Runtime: limits}, cfg
}

func runtimeItem(key, value string) PutItem {
	return PutItem{GroupKey: runtimeGroup, ItemKey: key, ItemValue: value, ValueType: "number"}
}

func TestAlertRecoveryGlobalOverrideAndReset(t *testing.T) {
	ctx := t.Context()
	svc, _ := runtimeTestService(t)
	svc.AlertRecoveryDefault = true
	require.NoError(t, svc.DB.Create(&Setting{TenantID: 7, GroupKey: "system", ItemKey: alertRecoveryKey, ItemValue: "false"}).Error)
	value, err := svc.AlertRecoveryOverride(ctx)
	require.NoError(t, err)
	require.Nil(t, value)
	item := PutItem{GroupKey: "system", ItemKey: alertRecoveryKey, ValueType: "boolean"}
	for _, v := range []string{"false", "true", ""} {
		item.ItemValue = v
		require.NoError(t, svc.PutBulk(ctx, []PutItem{item}))
		value, err = svc.AlertRecoveryOverride(ctx)
		require.NoError(t, err)
		if v == "" {
			require.Nil(t, value)
		} else {
			require.NotNil(t, value)
			require.Equal(t, v == "true", *value)
		}
		require.Equal(t, true, svc.listResponse(nil)["alertRecoveryDefault"])
	}
	require.Error(t, svc.PutBulk(ctx, []PutItem{item, item}))
	for _, invalid := range []PutItem{
		{GroupKey: "system", ItemKey: alertRecoveryKey, ItemValue: "1"},
		{GroupKey: "system", ItemKey: alertRecoveryKey, ValueType: "number", ItemValue: "true"},
		{GroupKey: "system", ItemKey: alertRecoveryKey, TenantID: 7},
		{GroupKey: "system", ItemKey: alertRecoveryKey, IsEncrypted: true},
		runtimeItem(alertRecoveryKey, "1"),
	} {
		require.Error(t, svc.PutBulk(ctx, []PutItem{invalid}))
	}
	require.NoError(t, svc.DB.Model(&Setting{}).Where("tenant_id = ? AND item_key = ?", 0, alertRecoveryKey).
		Update("item_value", "invalid").Error)
	_, err = svc.AlertRecoveryOverride(ctx)
	require.Error(t, err)
}

func TestRuntimeLimitsInheritUntilOverriddenAndRestoreAfterClearing(t *testing.T) {
	ctx := context.Background()
	svc, cfg := runtimeTestService(t)
	const batch, worker = "collect_batch_max_urls", "collect_worker_concurrency"
	require.Len(t, svc.Runtime, 46)
	require.Equal(t, 41, svc.Runtime[batch].Default)
	require.NoError(t, svc.DB.Create(&Setting{TenantID: 22, GroupKey: runtimeGroup, ItemKey: batch, ItemValue: "1"}).Error)
	values, err := svc.BatchLimits(ctx)
	require.NoError(t, err)
	require.Empty(t, values)

	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem(batch, "11"), runtimeItem(worker, "5")}))
	values, err = svc.BatchLimits(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]int{batch: 11}, values)
	rows, err := svc.ListForTenant(ctx, 0)
	require.NoError(t, err)
	fields := svc.listResponse(rows)["runtimeLimits"].(RuntimeLimits)
	require.Equal(t, 11, fields[batch].Active)
	require.Equal(t, 41, svc.Runtime[batch].Active)
	require.Equal(t, 3, fields[worker].Active)
	require.True(t, fields[worker].Restart)

	restarted := *cfg
	fields, err = LoadRuntimeLimits(ctx, svc.DB, &restarted)
	require.NoError(t, err)
	require.Equal(t, 5, restarted.CollectWorkerConcurrency)
	require.Equal(t, 3, fields[worker].Default)
	require.Equal(t, 5, fields[worker].Active)
	require.False(t, restarted.CollectQueueEnabled)
	require.False(t, restarted.CollectAutoRetryEnabled)
	require.Equal(t, cfg.JWTSecret, restarted.JWTSecret)

	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem(batch, ""), runtimeItem(worker, "")}))
	values, err = svc.BatchLimits(ctx)
	require.NoError(t, err)
	require.Empty(t, values)
	_, err = LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.NoError(t, err)
	require.Equal(t, 3, cfg.CollectWorkerConcurrency)
	require.Equal(t, 41, cfg.CollectBatchMaxURLs)
}

func TestSessionLimitsRespectDeploymentPolicyAndRestoreInheritance(t *testing.T) {
	ctx := t.Context()
	svc, cfg := runtimeTestService(t)
	const access, refresh = "auth_access_token_ttl_minutes", "auth_refresh_token_ttl_days"
	const attempts, window, lock = "auth_login_max_attempts", "auth_login_window_minutes", "auth_account_lock_minutes"
	require.Equal(t, 15, svc.Runtime[access].Max)
	require.Equal(t, 7, svc.Runtime[refresh].Max)
	require.Equal(t, 5, svc.Runtime[attempts].Max)
	require.Equal(t, 15, svc.Runtime[window].Min)
	require.Equal(t, 30, svc.Runtime[lock].Min)
	for _, bad := range []PutItem{
		runtimeItem(access, "16"), runtimeItem(refresh, "8"), runtimeItem(attempts, "6"),
		runtimeItem(attempts, "1"), runtimeItem(window, "14"), runtimeItem(lock, "29"),
		runtimeItem(lock, "1441"), runtimeItem("auth_session_mode", "1"), runtimeItem("auth_secure_cookie", "0"),
	} {
		require.Error(t, svc.PutBulk(ctx, []PutItem{bad}), bad.ItemKey)
	}

	require.NoError(t, svc.PutBulk(ctx, []PutItem{
		runtimeItem(access, "10"), runtimeItem(refresh, "3"), runtimeItem(attempts, "3"),
		runtimeItem(window, "25"), runtimeItem(lock, "45"),
	}))
	require.Equal(t, 15*time.Minute, cfg.AccessTokenTTL())
	restarted := *cfg
	fields, err := LoadRuntimeLimits(ctx, svc.DB, &restarted)
	require.NoError(t, err)
	require.True(t, fields[access].Restart)
	require.Equal(t, 10*time.Minute, restarted.AccessTokenTTL())
	require.Equal(t, 72*time.Hour, restarted.RefreshTokenTTL())
	require.Equal(t, 3, restarted.AuthLoginMaxAttempts())
	require.Equal(t, 25, restarted.AuthLoginWindowMinutes())
	require.Equal(t, 45, restarted.AuthAccountLockMinutes())
	require.Equal(t, cfg.Auth.SessionMode, restarted.Auth.SessionMode)
	require.Equal(t, cfg.Auth.SecureCookie, restarted.Auth.SecureCookie)
	require.Equal(t, cfg.JWTSecret, restarted.JWTSecret)

	// A new deployment may tighten policy without editing or deleting stored values.
	stricter := *cfg
	stricter.Auth.AccessTokenTTLMinutes = 5
	stricter.Auth.AccountLockMinutes = 60
	fields, err = LoadRuntimeLimits(ctx, svc.DB, &stricter)
	require.NoError(t, err)
	require.Equal(t, 5, fields[access].Active)
	require.Equal(t, 60, fields[lock].Active)
	require.Equal(t, 5*time.Minute, stricter.AccessTokenTTL())
	require.Equal(t, 60, stricter.AuthAccountLockMinutes())
	svc.Runtime = fields
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(access, "6")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(lock, "59")}))
	var saved Setting
	require.NoError(t, svc.DB.First(&saved, "group_key = ? AND item_key = ?", runtimeGroup, access).Error)
	require.Equal(t, "10", saved.ItemValue)
	require.NoError(t, svc.PutBulk(ctx, []PutItem{
		runtimeItem(access, ""), runtimeItem(refresh, ""), runtimeItem(attempts, ""),
		runtimeItem(window, ""), runtimeItem(lock, ""),
	}))
	inherited := *cfg
	_, err = LoadRuntimeLimits(ctx, svc.DB, &inherited)
	require.NoError(t, err)
	require.Equal(t, cfg.Auth, inherited.Auth)
}

func TestRuntimeLimitsRejectUnsafeOrInconsistentPartialUpdates(t *testing.T) {
	ctx := context.Background()
	svc, cfg := runtimeTestService(t)
	good := runtimeItem("upload_max_mb", "42")
	for _, bad := range []PutItem{
		runtimeItem("jwt_secret", "42"), runtimeItem("collect_queue_enabled", "1"),
		runtimeItem("worker_heartbeat_enabled", "1"), runtimeItem("worker_reaper_enabled", "1"),
		runtimeItem("task_alert_scan_enabled", "1"), runtimeItem("webhook_max_clock_skew_seconds", "180"),
		runtimeItem("worker_heartbeat_interval_seconds", "0"), runtimeItem("worker_stale_after_seconds", "3601"),
		runtimeItem("worker_reaper_interval_seconds", "4"), runtimeItem("worker_legacy_running_timeout_seconds", "299"),
		runtimeItem("task_alert_scan_lock_ttl_seconds", "3601"), runtimeItem("webhook_max_body_kb", "4097"),
		runtimeItem("p10_real_platform_network_enabled", "1"),
		runtimeItem("platform_real_network_enabled", "1"), runtimeItem("platform_local_credential_key", "1"),
		runtimeItem("platform_oauth_redirect_allowlist", "1"), runtimeItem("platform_capability_level", "1"),
		runtimeItem("platform_douyin_api_base_url", "1"), runtimeItem("platform_oauth_state_ttl_seconds", "59"),
		runtimeItem("platform_provider_max_response_bytes", "10485761"), runtimeItem("platform_provider_concurrency", "11"),
		runtimeItem("platform_pagination_limit", "101"), runtimeItem("upload_max_mb", "0"),
		runtimeItem("upload_max_mb", "101"), runtimeItem("upload_max_mb", "1.5"),
		runtimeItem("upload_max_mb", "-1"), runtimeItem("upload_max_mb", " 3"),
		{GroupKey: runtimeGroup, ItemKey: good.ItemKey, TenantID: 9, ItemValue: "2"},
		{GroupKey: runtimeGroup, ItemKey: good.ItemKey, IsEncrypted: true, ItemValue: "2"},
		{GroupKey: runtimeGroup, ItemKey: good.ItemKey, ValueType: "boolean", ItemValue: "2"},
	} {
		require.Error(t, svc.PutBulk(ctx, []PutItem{bad}), bad.ItemKey)
	}
	require.Error(t, svc.PutBulk(ctx, []PutItem{good, good}))
	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem("collect_retry_max_delay_seconds", "40")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{good, runtimeItem("collect_retry_base_delay_seconds", "41")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem("image_retry_max_delay_seconds", "25")}))
	var count int64
	require.NoError(t, svc.DB.Model(&Setting{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, svc.PutBulk(ctx, []PutItem{good, runtimeItem("collect_retry_base_delay_seconds", "45"), runtimeItem("collect_retry_max_delay_seconds", "50")}))
	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem("collect_retry_base_delay_seconds", "")}))
	cfg.CollectRetryBaseDelaySeconds = 55
	before := *cfg
	_, err := LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.Error(t, err)
	require.Equal(t, before, *cfg)
}

func TestBatchLimitsFailClosedWhenUnavailable(t *testing.T) {
	svc, _ := runtimeTestService(t)
	ctx := context.Background()
	require.NoError(t, svc.DB.Create(&Setting{GroupKey: runtimeGroup, ItemKey: "collect_batch_max_urls", ItemValue: "5000"}).Error)
	_, err := svc.BatchLimits(ctx)
	require.Error(t, err)
	require.NoError(t, svc.DB.Migrator().DropTable(&Setting{}))
	_, err = svc.BatchLimits(ctx)
	require.Error(t, err)
}

func TestPlatformLimitsConvertUnitsAndPreserveDeploymentControls(t *testing.T) {
	ctx := context.Background()
	svc, cfg := runtimeTestService(t)
	cfg.ProductionCapabilities = config.ProductionCapabilityConfig{
		CurrentAllowedLevel: "L0", LocalCredentialKey: "private-test-value",
		ProviderConnectTimeout: 7 * time.Second, ProviderMaxResponseBytes: 131072, SKUPageSize: 23,
	}
	original := *cfg
	changes := []PutItem{
		runtimeItem("platform_provider_request_timeout_seconds", "60"),
		runtimeItem("platform_provider_connect_timeout_seconds", "10"),
		runtimeItem("platform_provider_response_header_timeout_seconds", "20"),
		runtimeItem("platform_provider_max_response_bytes", "65536"),
		runtimeItem("platform_provider_concurrency", "3"),
		runtimeItem("platform_sku_page_size", "25"),
		runtimeItem("platform_pagination_limit", "5"),
		runtimeItem("platform_oauth_state_ttl_seconds", "1800"),
	}
	require.NoError(t, svc.PutBulk(ctx, changes))
	fields, err := LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.NoError(t, err)
	require.Equal(t, 7, fields["platform_provider_connect_timeout_seconds"].Default)
	require.Equal(t, 10, fields["platform_provider_connect_timeout_seconds"].Active)
	require.Equal(t, config.ProductionCapabilityConfig{
		CurrentAllowedLevel: "L0", LocalCredentialKey: "private-test-value",
		ProviderRequestTimeout: time.Minute, ProviderConnectTimeout: 10 * time.Second,
		ProviderResponseHeaderTime: 20 * time.Second, ProviderMaxResponseBytes: 65536,
		ProviderConcurrency: 3, SKUPageSize: 25, PaginationLimit: 5, OAuthStateTTL: 30 * time.Minute,
	}, cfg.ProductionCapabilities)
	for i, item := range changes {
		require.True(t, fields[item.ItemKey].Restart)
		changes[i].ItemValue = ""
	}
	require.NoError(t, svc.PutBulk(ctx, changes))
	restarted := original
	_, err = LoadRuntimeLimits(ctx, svc.DB, &restarted)
	require.NoError(t, err)
	require.Equal(t, original, restarted)
}

func TestWorkerAndWebhookSettingsRequireRestartAndRespectDeploymentSwitches(t *testing.T) {
	ctx := t.Context()
	svc, cfg := runtimeTestService(t)
	cfg.WorkerHeartbeatIntervalSeconds = 12
	cfg.WorkerStaleAfterSeconds = 40
	cfg.WebhookMaxBodyKB = 256
	original := *cfg
	var err error
	svc.Runtime, err = LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.NoError(t, err)
	require.Equal(t, 120, svc.Runtime["task_alert_scan_lock_ttl_seconds"].Default)
	require.Equal(t, 256, svc.Runtime["webhook_max_body_kb"].Default)

	changes := []PutItem{
		runtimeItem("worker_heartbeat_interval_seconds", "20"),
		runtimeItem("worker_stale_after_seconds", "60"),
		runtimeItem("worker_reaper_interval_seconds", "25"),
		runtimeItem("worker_legacy_running_timeout_seconds", "2400"),
		runtimeItem("task_alert_scan_lock_ttl_seconds", "90"),
		runtimeItem("webhook_max_body_kb", "1024"),
	}
	require.NoError(t, svc.PutBulk(ctx, changes))
	require.Equal(t, original, *cfg)
	require.Equal(t, 12, svc.Runtime["worker_heartbeat_interval_seconds"].Active)
	restarted := original
	fields, err := LoadRuntimeLimits(ctx, svc.DB, &restarted)
	require.NoError(t, err)
	require.Equal(t, 20, restarted.WorkerHeartbeatIntervalSeconds)
	require.Equal(t, 60, restarted.WorkerStaleAfterSeconds)
	require.Equal(t, 25, restarted.WorkerReaperIntervalSeconds)
	require.Equal(t, 2400, restarted.WorkerLegacyRunningTimeoutSeconds)
	require.Equal(t, 90, restarted.TaskAlertScanLockTTLSeconds)
	require.EqualValues(t, 1024*1024, restarted.WebhookMaxBodyBytes())
	require.False(t, restarted.WorkerHeartbeatEnabled)
	require.False(t, restarted.WorkerReaperEnabled)
	require.False(t, restarted.TaskAlertScanEnabled)
	for i, change := range changes {
		require.True(t, fields[change.ItemKey].Restart)
		require.Equal(t, svc.Runtime[change.ItemKey].Default, fields[change.ItemKey].Default)
		changes[i].ItemValue = ""
	}
	require.NoError(t, svc.PutBulk(ctx, changes))
	_, err = LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.NoError(t, err)
	require.Equal(t, original, *cfg)
}

func TestHeartbeatThresholdUsesSavedAndInheritedValuesAtomically(t *testing.T) {
	ctx := t.Context()
	svc, cfg := runtimeTestService(t)
	const heartbeat, stale = "worker_heartbeat_interval_seconds", "worker_stale_after_seconds"
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(heartbeat, "30")}))
	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem(heartbeat, "40"), runtimeItem(stale, "90")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(stale, "")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(heartbeat, "90")}))
	require.Error(t, svc.PutBulk(ctx, []PutItem{runtimeItem(stale, "39")}))
	require.NoError(t, svc.PutBulk(ctx, []PutItem{runtimeItem(heartbeat, "")}))

	// A deployment default can change between a successful edit and a restart.
	cfg.WorkerHeartbeatIntervalSeconds = 90
	cfg.WorkerStaleAfterSeconds = 240
	before := *cfg
	_, err := LoadRuntimeLimits(ctx, svc.DB, cfg)
	require.ErrorContains(t, err, stale)
	require.Equal(t, before, *cfg)
}
