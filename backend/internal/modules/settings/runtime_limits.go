package settings

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/trademind-ai/trademind/backend/internal/config"
	"gorm.io/gorm"
)

const runtimeGroup = "runtime_limits"

// RuntimeField is the public numeric contract, never a serialized Config.
// Default is the deployment value before settings are applied.
type RuntimeField struct {
	Default int  `json:"default"`
	Min     int  `json:"min"`
	Max     int  `json:"max"`
	Restart bool `json:"restart"`
	Active  int  `json:"active"`
}

type RuntimeLimits map[string]RuntimeField

// CollectorDefaults keeps the existing 1688 form consistent with legacy deployments.
func CollectorDefaults(c *config.Config) map[string]string {
	if c == nil {
		return nil
	}
	return map[string]string{
		"collect_batch_concurrency_1688":  strconv.Itoa(c.CollectBatchConcurrency1688),
		"collect_batch_delay_min_ms_1688": strconv.Itoa(c.CollectBatchDelayMinMs1688),
		"collect_batch_delay_max_ms_1688": strconv.Itoa(c.CollectBatchDelayMaxMs1688),
		"collect_batch_retry_on_timeout":  strconv.FormatBool(c.CollectBatchRetryOnTimeout),
		"collect_batch_max_retries_1688":  strconv.Itoa(c.CollectBatchMaxRetries1688),
	}
}

// Both startup and partial PUTs must compare the resulting pair, including
// inherited values. Only heartbeat expiry needs a strictly larger upper value.
type runtimeOrder struct {
	lower, upper string
	strict       bool
}

var runtimeOrders = [...]runtimeOrder{
	{lower: "collect_retry_base_delay_seconds", upper: "collect_retry_max_delay_seconds"},
	{lower: "image_retry_base_delay_seconds", upper: "image_retry_max_delay_seconds"},
	{lower: "worker_heartbeat_interval_seconds", upper: "worker_stale_after_seconds", strict: true},
}

func (o runtimeOrder) validate(lower, upper int) error {
	if o.strict && lower >= upper {
		return fmt.Errorf("%s must be greater than %s", o.upper, o.lower)
	}
	if lower > upper {
		return fmt.Errorf("%s must not exceed %s", o.lower, o.upper)
	}
	return nil
}

// Bind only bounded operational values. Never bind capability flags, queue
// switches, credentials, provider endpoints or redirect policies.
type runtimeBinding struct {
	value    int
	apply    func(int)
	min, max int
	live     bool
	// Session policy can tighten, but never relax, a deployment's limits.
	bound deploymentBound
}

type deploymentBound int

const (
	noBound deploymentBound = iota
	deploymentCeiling
	deploymentFloor
)

func (b runtimeBinding) field() RuntimeField {
	f := RuntimeField{Default: b.value, Min: b.min, Max: b.max, Active: b.value, Restart: !b.live}
	switch b.bound {
	case deploymentCeiling:
		f.Max = min(f.Max, b.value)
	case deploymentFloor:
		f.Min = max(f.Min, b.value)
	}
	return f
}

func bindNumber[T ~int | ~int64](target *T, min, max int, live bool) runtimeBinding {
	return runtimeBinding{value: int(*target), apply: func(n int) { *target = T(n) }, min: min, max: max, live: live}
}

func bindSeconds(target *time.Duration, min, max int) runtimeBinding {
	return runtimeBinding{value: int(*target / time.Second), apply: func(n int) { *target = time.Duration(n) * time.Second }, min: min, max: max}
}

// Older deployments can set non-positive values to use the consumer's fallback.
// Report that effective value without rewriting the deployment configuration.
func bindPositive(target *int, fallback, min, max int) runtimeBinding {
	b := bindNumber(target, min, max, false)
	if b.value <= 0 {
		b.value = fallback
	}
	return b
}

func bindSession(target *int, effective, low, high int, bound deploymentBound) runtimeBinding {
	b := bindNumber(target, low, high, false)
	b.value, b.bound = effective, bound
	return b
}

func runtimeBindings(c *config.Config) map[string]runtimeBinding {
	p := &c.ProductionCapabilities
	return map[string]runtimeBinding{
		"auth_access_token_ttl_minutes": bindSession(&c.Auth.AccessTokenTTLMinutes, int(c.AccessTokenTTL()/time.Minute), 1, 1440, deploymentCeiling),
		"auth_refresh_token_ttl_days":   bindSession(&c.Auth.RefreshTokenTTLDays, int(c.RefreshTokenTTL()/(24*time.Hour)), 1, 30, deploymentCeiling),
		"auth_login_max_attempts":       bindSession(&c.Auth.LoginMaxAttempts, c.AuthLoginMaxAttempts(), 2, 10, deploymentCeiling),
		"auth_login_window_minutes":     bindSession(&c.Auth.LoginWindowMinutes, c.AuthLoginWindowMinutes(), 1, 1440, deploymentFloor),
		"auth_account_lock_minutes":     bindSession(&c.Auth.AccountLockMinutes, c.AuthAccountLockMinutes(), 1, 1440, deploymentFloor),

		"collect_batch_max_urls":     bindNumber(&c.CollectBatchMaxURLs, 1, 500, true),
		"publish_batch_max_products": bindNumber(&c.PublishBatchMaxProducts, 1, 500, true),
		"publish_batch_max_targets":  bindNumber(&c.PublishBatchMaxTargets, 1, 100, true),
		"publish_batch_max_tasks":    bindNumber(&c.PublishBatchMaxTasks, 1, 1000, true),

		"collect_worker_concurrency":               bindNumber(&c.CollectWorkerConcurrency, 1, 32, false),
		"image_worker_concurrency":                 bindNumber(&c.ImageWorkerConcurrency, 1, 32, false),
		"order_sync_worker_concurrency":            bindNumber(&c.OrderSyncWorkerConcurrency, 1, 32, false),
		"customer_message_sync_worker_concurrency": bindNumber(&c.CustomerMessageSyncWorkerConcurrency, 1, 32, false),
		"customer_auto_reply_worker_concurrency":   bindNumber(&c.CustomerAutoReplyWorkerConcurrency, 1, 8, false),
		"product_publish_worker_concurrency":       bindNumber(&c.ProductPublishWorkerConcurrency, 1, 32, false),
		"inventory_sync_worker_concurrency":        bindNumber(&c.InventorySyncWorkerConcurrency, 1, 32, false),

		"collector_timeout_seconds":                  bindNumber(&c.CollectorTimeoutSeconds, 1, 300, false),
		"collect_task_timeout_seconds":               bindNumber(&c.CollectTaskTimeoutSeconds, 60, 7200, false),
		"image_task_timeout_seconds":                 bindNumber(&c.ImageTaskTimeoutSeconds, 1, 3600, false),
		"order_sync_task_timeout_seconds":            bindNumber(&c.OrderSyncTaskTimeoutSeconds, 1, 3600, false),
		"customer_message_sync_task_timeout_seconds": bindNumber(&c.CustomerMessageSyncTaskTimeoutSeconds, 1, 3600, false),
		"product_publish_task_timeout_seconds":       bindNumber(&c.ProductPublishTaskTimeoutSeconds, 1, 3600, false),
		"inventory_sync_task_timeout_seconds":        bindNumber(&c.InventorySyncTaskTimeoutSeconds, 1, 3600, false),

		"collect_max_retries":              bindNumber(&c.CollectMaxRetries, 1, 10, false),
		"collect_retry_base_delay_seconds": bindNumber(&c.CollectRetryBaseDelaySeconds, 1, 3600, false),
		"collect_retry_max_delay_seconds":  bindNumber(&c.CollectRetryMaxDelaySeconds, 1, 86400, false),
		"image_max_retries":                bindNumber(&c.ImageMaxRetries, 1, 10, false),
		"image_retry_base_delay_seconds":   bindNumber(&c.ImageRetryBaseDelaySeconds, 1, 3600, false),
		"image_retry_max_delay_seconds":    bindNumber(&c.ImageRetryMaxDelaySeconds, 1, 86400, false),

		"worker_heartbeat_interval_seconds":     bindPositive(&c.WorkerHeartbeatIntervalSeconds, 10, 1, 300),
		"worker_stale_after_seconds":            bindPositive(&c.WorkerStaleAfterSeconds, 30, 10, 3600),
		"worker_reaper_interval_seconds":        bindPositive(&c.WorkerReaperIntervalSeconds, 15, 5, 3600),
		"worker_legacy_running_timeout_seconds": bindPositive(&c.WorkerLegacyRunningTimeoutSeconds, 1800, 300, 86400),
		"task_alert_scan_lock_ttl_seconds":      bindPositive(&c.TaskAlertScanLockTTLSeconds, 120, 10, 3600),
		"webhook_max_body_kb":                   bindPositive(&c.WebhookMaxBodyKB, 512, 1, 4096),

		"upload_max_mb":                   bindNumber(&c.UploadMaxMB, 1, 100, false),
		"alert_default_cooldown_seconds":  bindNumber(&c.Observability.AlertDefaultCooldownSecs, 1, 86400, false),
		"webhook_worker_interval_seconds": bindNumber(&c.WebhookWorkerIntervalSeconds, 1, 300, false),

		"platform_oauth_state_ttl_seconds":                  bindSeconds(&p.OAuthStateTTL, 60, 1800),
		"platform_provider_request_timeout_seconds":         bindSeconds(&p.ProviderRequestTimeout, 1, 120),
		"platform_provider_connect_timeout_seconds":         bindSeconds(&p.ProviderConnectTimeout, 1, 120),
		"platform_provider_response_header_timeout_seconds": bindSeconds(&p.ProviderResponseHeaderTime, 1, 120),
		"platform_provider_max_response_bytes":              bindNumber(&p.ProviderMaxResponseBytes, 65536, 10485760, false),
		"platform_provider_concurrency":                     bindNumber(&p.ProviderConcurrency, 1, 10, false),
		"platform_sku_page_size":                            bindNumber(&p.SKUPageSize, 1, 100, false),
		"platform_pagination_limit":                         bindNumber(&p.PaginationLimit, 1, 100, false),
	}
}

func (f RuntimeField) parse(key, value string) (int, error) {
	if value == "" {
		return f.Default, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || strconv.Itoa(n) != value || n < f.Min || n > f.Max {
		return 0, fmt.Errorf("%s must be an integer in [%d, %d]", key, f.Min, f.Max)
	}
	return n, nil
}

// LoadRuntimeLimits applies one immutable startup snapshot before constructing
// workers, HTTP clients or routes. Live limits are read per batch instead.
func LoadRuntimeLimits(ctx context.Context, db *gorm.DB, cfg *config.Config) (RuntimeLimits, error) {
	var rows []Setting
	if err := db.WithContext(ctx).Where("tenant_id = ? AND group_key = ?", 0, runtimeGroup).Find(&rows).Error; err != nil {
		return nil, err
	}
	next := *cfg
	bindings := runtimeBindings(&next)
	fields := make(RuntimeLimits, len(bindings))
	for k, b := range bindings {
		// A stricter legacy deployment can leave no valid override in the UI range.
		if field := b.field(); field.Min <= field.Max {
			fields[k] = field
		}
	}
	overridden := make(map[string]bool)
	for _, row := range rows {
		field, ok := fields[row.ItemKey]
		// A rollback may encounter keys introduced by a newer version.
		if !ok {
			continue
		}
		if row.IsEncrypted {
			return nil, fmt.Errorf("invalid encrypted runtime limit")
		}
		b := bindings[row.ItemKey]
		// Validate storage against absolute bounds. A stricter deployment after
		// a rolling restart takes precedence over a formerly valid override.
		stored := field
		stored.Min, stored.Max = b.min, b.max
		n, err := stored.parse(row.ItemKey, row.ItemValue)
		if err != nil {
			return nil, err
		}
		if b.bound != noBound && (n < field.Min || n > field.Max) {
			continue
		}
		if field.Restart && row.ItemValue != "" {
			overridden[row.ItemKey] = true
			b.apply(n)
			field.Active = n
			fields[row.ItemKey] = field
		}
	}
	for _, order := range runtimeOrders {
		if overridden[order.lower] || overridden[order.upper] {
			if err := order.validate(fields[order.lower].Active, fields[order.upper].Active); err != nil {
				return nil, err
			}
		}
	}
	if err := next.ProductionCapabilities.Validate(next.AppEnv); err != nil {
		return nil, err
	}
	*cfg = next
	return fields, nil
}

// The API reports the value used by this process separately from a saved
// override awaiting a rolling restart. Never mutate the shared startup map.
func (s *Service) listResponse(rows []Setting) map[string]any {
	result := map[string]any{"items": rows, "alertRecoveryDefault": s.AlertRecoveryDefault}
	if len(s.CollectorDefaults) > 0 {
		result["collectorDefaults"] = s.CollectorDefaults
	}
	if len(s.Runtime) == 0 {
		return result
	}
	fields := make(RuntimeLimits, len(s.Runtime))
	for key, f := range s.Runtime {
		fields[key] = f
	}
	for _, row := range rows {
		f, ok := fields[row.ItemKey]
		if row.GroupKey != runtimeGroup || !ok || f.Restart || row.IsEncrypted {
			continue
		}
		if n, err := f.parse(row.ItemKey, row.ItemValue); err == nil {
			f.Active = n
			fields[row.ItemKey] = f
		}
	}
	result["runtimeLimits"] = fields
	return result
}

// Validate the whole proposed change, including counterparts not in a partial PUT.
func (s *Service) validateRuntimeChanges(tx *gorm.DB, items []PutItem) error {
	changes := make(map[string]int)
	for _, it := range items {
		if strings.TrimSpace(it.GroupKey) != runtimeGroup {
			continue
		}
		key := strings.TrimSpace(it.ItemKey)
		field, ok := s.Runtime[key]
		if !ok || it.TenantID != 0 || it.IsEncrypted || (it.ValueType != "" && it.ValueType != "number") {
			return fmt.Errorf("invalid runtime setting")
		}
		if _, dup := changes[key]; dup {
			return fmt.Errorf("duplicate runtime setting")
		}
		n, err := field.parse(key, it.ItemValue)
		if err != nil {
			return err
		}
		changes[key] = n
	}
	if len(changes) == 0 {
		return nil
	}
	if tx.Dialector.Name() == "postgres" {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "settings:0:runtime_limits").Error; err != nil {
			return err
		}
	}
	for _, order := range runtimeOrders {
		lower, upper := order.lower, order.upper
		_, lowerChanged := changes[lower]
		_, upperChanged := changes[upper]
		if !lowerChanged && !upperChanged {
			continue
		}
		values := map[string]int{lower: s.Runtime[lower].Default, upper: s.Runtime[upper].Default}
		var rows []Setting
		if err := tx.Where("tenant_id = ? AND group_key = ? AND item_key IN ?", 0, runtimeGroup, []string{lower, upper}).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if _, replaced := changes[row.ItemKey]; replaced {
				continue
			}
			if row.IsEncrypted {
				return fmt.Errorf("invalid encrypted runtime limit")
			}
			n, err := s.Runtime[row.ItemKey].parse(row.ItemKey, row.ItemValue)
			if err != nil {
				return err
			}
			values[row.ItemKey] = n
		}
		if lowerChanged {
			values[lower] = changes[lower]
		}
		if upperChanged {
			values[upper] = changes[upper]
		}
		if err := order.validate(values[lower], values[upper]); err != nil {
			return err
		}
	}
	return nil
}

// BatchLimits returns overrides in a single query. Missing or cleared values
// inherit the caller's deployment defaults. A failed read must block creation.
func (s *Service) BatchLimits(ctx context.Context) (map[string]int, error) {
	if s == nil || len(s.Runtime) == 0 {
		return nil, nil
	}
	if s.DB == nil {
		return nil, fmt.Errorf("batch limits unavailable")
	}
	keys := make([]string, 0, 4)
	for key, field := range s.Runtime {
		if !field.Restart {
			keys = append(keys, key)
		}
	}
	var rows []Setting
	if err := s.DB.WithContext(ctx).Where("tenant_id = ? AND group_key = ? AND item_key IN ?", 0, runtimeGroup, keys).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("batch limits unavailable")
	}
	values := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.IsEncrypted {
			return nil, fmt.Errorf("invalid batch limit")
		}
		if row.ItemValue == "" {
			continue
		}
		n, err := s.Runtime[row.ItemKey].parse(row.ItemKey, row.ItemValue)
		if err != nil {
			return nil, err
		}
		values[row.ItemKey] = n
	}
	return values, nil
}
