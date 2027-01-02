package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProductionCapabilityValidateZeroValueUsesSafeL0Defaults(t *testing.T) {
	t.Parallel()

	if err := (ProductionCapabilityConfig{}).Validate(EnvProduction); err != nil {
		t.Fatalf("zero-value production capability config should remain safely disabled: %v", err)
	}
}

func TestProductionCapabilityValidateBlankLevelCannotEnableRealCapabilities(t *testing.T) {
	t.Parallel()

	err := (ProductionCapabilityConfig{RealPlatformNetworkEnabled: true}).Validate(EnvDevelopment)
	if err == nil || !strings.Contains(err.Error(), ErrCodeProductionBoundaryViolation) {
		t.Fatalf("blank level must not bypass the L0 capability boundary: %v", err)
	}
}

func TestProductionCapabilityValidateL3RequiresCompleteDraftWriteControls(t *testing.T) {
	t.Parallel()

	err := (ProductionCapabilityConfig{CurrentAllowedLevel: "L3", RealProviderEnabled: true}).Validate(EnvProduction)
	if err == nil || !strings.Contains(err.Error(), ErrCodeProductionBoundaryViolation) {
		t.Fatalf("partial L3 configuration must fail closed: %v", err)
	}

	cfg := ProductionCapabilityConfig{
		CurrentAllowedLevel:          "L3",
		RealProviderEnabled:          true,
		RealPlatformNetworkEnabled:   true,
		RealCredentialsEnabled:       true,
		RealProductDraftWriteEnabled: true,
		BackgroundWorkerEnabled:      true,
	}
	if err := cfg.Validate(EnvProduction); err != nil {
		t.Fatalf("complete L3 draft-write configuration should validate: %v", err)
	}
	cfg.AutomaticRetryEnabled = true
	if err := cfg.Validate(EnvProduction); err == nil {
		t.Fatal("real draft writes must reject automatic retry")
	}
}

func TestConfigValidateRequiresPublishQueueForProductionDraftWrites(t *testing.T) {
	t.Parallel()

	cfg := &Config{
		AppEnv:                 EnvDevelopment,
		DB:                     DBConfig{Driver: "postgres", User: "test", Name: "test"},
		StorageProvider:        "local",
		ProductionCapabilities: enabledDraftWriteConfig(),
		WorkerReaperEnabled:    true,
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "PRODUCT_PUBLISH_QUEUE_ENABLED") {
		t.Fatalf("production draft writes must require the publish queue: %v", err)
	}
	cfg.ProductPublishQueueEnabled = true
	cfg.WorkerReaperEnabled = false
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "WORKER_REAPER_ENABLED") {
		t.Fatalf("production draft writes must require the task reaper: %v", err)
	}
}

func enabledDraftWriteConfig() ProductionCapabilityConfig {
	return ProductionCapabilityConfig{
		CurrentAllowedLevel: "L3", RealProviderEnabled: true, RealPlatformNetworkEnabled: true,
		RealCredentialsEnabled: true, RealProductDraftWriteEnabled: true, BackgroundWorkerEnabled: true,
	}
}

func TestPlatformEnvironmentAliases(t *testing.T) {
	for _, keys := range [][2]string{
		{"PLATFORM_CAPABILITY_LEVEL", "P10_CURRENT_ALLOWED_LEVEL"},
		{"PLATFORM_REAL_NETWORK_ENABLED", "P10_REAL_PLATFORM_NETWORK_ENABLED"},
		{"PLATFORM_PROVIDER_CONNECT_TIMEOUT_SECONDS", "P10_PROVIDER_CONNECT_TIMEOUT_SECONDS"},
		{"PLATFORM_LOCAL_CREDENTIAL_KEY", "P10_LOCAL_CREDENTIAL_KEY"},
	} {
		for _, key := range keys {
			t.Setenv(key, "")
		}
	}
	t.Setenv("P10_CURRENT_ALLOWED_LEVEL", "L1")
	t.Setenv("P10_REAL_PLATFORM_NETWORK_ENABLED", "true")
	t.Setenv("P10_PROVIDER_CONNECT_TIMEOUT_SECONDS", "11")
	legacy, err := loadProductionCapabilityConfig()
	require.NoError(t, err)
	require.True(t, legacy.RealPlatformNetworkEnabled)
	require.Equal(t, 11*time.Second, legacy.ProviderConnectTimeout)
	t.Setenv("PLATFORM_CAPABILITY_LEVEL", "L1")
	t.Setenv("PLATFORM_REAL_NETWORK_ENABLED", "true")
	t.Setenv("PLATFORM_PROVIDER_CONNECT_TIMEOUT_SECONDS", "11")
	both, err := loadProductionCapabilityConfig()
	require.NoError(t, err)
	require.Equal(t, legacy, both)
	t.Setenv("P10_CURRENT_ALLOWED_LEVEL", "")
	t.Setenv("P10_REAL_PLATFORM_NETWORK_ENABLED", "")
	t.Setenv("P10_PROVIDER_CONNECT_TIMEOUT_SECONDS", "")
	current, err := loadProductionCapabilityConfig()
	require.NoError(t, err)
	require.Equal(t, legacy, current)
	t.Setenv("P10_REAL_PLATFORM_NETWORK_ENABLED", "false")
	_, err = loadProductionCapabilityConfig()
	require.ErrorContains(t, err, "PLATFORM_REAL_NETWORK_ENABLED")
	t.Setenv("P10_REAL_PLATFORM_NETWORK_ENABLED", "")
	t.Setenv("P10_LOCAL_CREDENTIAL_KEY", "original-private-value")
	t.Setenv("PLATFORM_LOCAL_CREDENTIAL_KEY", "changed-private-value")
	_, err = loadProductionCapabilityConfig()
	require.ErrorContains(t, err, "PLATFORM_LOCAL_CREDENTIAL_KEY")
	require.NotContains(t, err.Error(), "private-value")
}
