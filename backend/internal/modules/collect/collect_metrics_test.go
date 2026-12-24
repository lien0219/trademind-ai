package collect

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/metrics"
)

func TestCollectObservationsSeparateModeOutcomeAndFieldQuality(t *testing.T) {
	registry := metrics.NewRegistry("")
	catalog, err := metrics.RegisterCatalog(registry)
	require.NoError(t, err)
	service := &Service{Metrics: catalog}
	batch := uuid.New()
	task := &CollectTask{Source: "pdd", BatchID: &batch}
	for _, code := range []string{"LOGIN_REQUIRED", "VERIFY_REQUIRED", "PAGE_BLOCKED", "RATE_LIMITED", "COLLECTOR_RESPONSE_TIMEOUT"} {
		service.observeCollectAttempt(task, &CollectorRejectedError{Code: code}, 2*time.Second)
	}
	service.observeCollectAttempt(task, nil, 4*time.Second)
	service.observeCollectQuality(task, []byte(`{"raw":{"collectStatus":"partial_success","missingFields":["mainImage","MainImages","main_images","sku","skus","detail_images","descriptionImages","attributesCount","price","https://example.test/private"]}}`))
	catalog.ObserveCollectWorkerEvent("pinduoduo", true, "retry_scheduled")
	catalog.ObserveCollectWorkerEvent("arbitrary-tenant-data", false, "arbitrary-error")
	snapshot := registry.SnapshotNow()

	attempts := snapshot.Families["collect_attempts_total"].Samples
	require.Len(t, attempts, 6)
	results := make(map[string]bool)
	for _, sample := range attempts {
		require.Equal(t, "pinduoduo", sample.Labels["source"])
		require.Equal(t, "batch", sample.Labels["mode"])
		results[sample.Labels["result"]] = true
	}
	for _, result := range []string{"login_required", "verification_required", "blocked", "rate_limited", "timeout", "success"} {
		require.True(t, results[result], result)
	}
	latencies := snapshot.Families["collect_attempt_duration_seconds"].Samples
	require.Len(t, latencies, 1)
	require.Equal(t, uint64(6), latencies[0].Histogram.Count)
	require.Equal(t, 14.0, latencies[0].Histogram.Sum)
	require.Equal(t, "partial", snapshot.Families["collect_result_quality_total"].Samples[0].Labels["quality"])
	fields := map[string]float64{}
	for _, sample := range snapshot.Families["collect_missing_fields_total"].Samples {
		fields[sample.Labels["field"]] = sample.Value
	}
	require.Equal(t, map[string]float64{"price": 1, "main_images": 1, "description_images": 1, "attributes": 1, "skus": 1}, fields)
	events := snapshot.Families["collect_worker_events_total"].Samples
	require.Len(t, events, 1)
	require.Equal(t, "retry_scheduled", events[0].Labels["event"])
}
