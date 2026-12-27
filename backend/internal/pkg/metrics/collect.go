package metrics

import (
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type collectMetrics struct {
	attempts *prometheus.CounterVec
	latency  *prometheus.HistogramVec
	quality  *prometheus.CounterVec
	fields   *prometheus.CounterVec
	events   *prometheus.CounterVec
}

func (c *Catalog) registerCollect() (err error) {
	if c.collect.attempts, err = c.reg.Counter("collect_attempts_total", "Collector HTTP attempts by result", "source", "mode", "result"); err != nil {
		return err
	}
	if c.collect.latency, err = c.reg.Histogram("collect_attempt_duration_seconds", "Duration of Collector HTTP attempts", defaultBuckets, "source", "mode"); err != nil {
		return err
	}
	if c.collect.quality, err = c.reg.Counter("collect_result_quality_total", "Field quality of successfully imported collect results", "source", "mode", "quality"); err != nil {
		return err
	}
	if c.collect.fields, err = c.reg.Counter("collect_missing_fields_total", "Known missing fields in successfully imported collect results", "source", "mode", "field"); err != nil {
		return err
	}
	c.collect.events, err = c.reg.Counter("collect_worker_events_total", "Source gate and collect worker recovery events", "source", "mode", "event")
	return err
}

func collectMetricLabels(source string, batch bool) (string, string) {
	// Do not export a custom host, URL, task, tenant identifier, or error payload.
	switch source {
	case "1688", "pinduoduo", "taobao_tmall", "aliexpress", "shein_temu", "custom":
	default:
		source = "unknown"
	}
	mode := "single"
	if batch {
		mode = "batch"
	}
	return source, mode
}

// ObserveCollectAttempt observes one HTTP call, not queue wait or import time.
func (c *Catalog) ObserveCollectAttempt(source string, batch bool, result string, duration time.Duration) {
	if c == nil || c.collect.attempts == nil {
		return
	}
	source, mode := collectMetricLabels(source, batch)
	switch result {
	case "success", "timeout", "rate_limited", "blocked", "login_required", "verification_required", "access_denied", "service_auth", "unknown", "failure":
	default:
		result = "failure"
	}
	c.collect.attempts.WithLabelValues(source, mode, result).Inc()
	c.collect.latency.WithLabelValues(source, mode).Observe(duration.Seconds())
}

// ObserveCollectQuality records fixed field categories only, never raw diagnostics.
func (c *Catalog) ObserveCollectQuality(source string, batch bool, quality string, missing []string) {
	if c == nil || c.collect.quality == nil {
		return
	}
	source, mode := collectMetricLabels(source, batch)
	switch quality {
	case "complete", "partial":
	default:
		quality = "unknown"
	}
	c.collect.quality.WithLabelValues(source, mode, quality).Inc()
	seen := make(map[string]struct{})
	for _, field := range missing {
		switch strings.ToLower(strings.TrimSpace(field)) {
		case "title":
			field = "title"
		case "price":
			field = "price"
		case "currency":
			field = "currency"
		case "mainimage", "mainimages", "main_images":
			field = "main_images"
		case "descriptionimages", "detailimages", "description_images", "detail_images", "detailimagescount":
			field = "description_images"
		case "attributes", "attributescount":
			field = "attributes"
		case "skus", "sku":
			field = "skus"
		case "stock":
			field = "stock"
		default:
			continue
		}
		if _, exists := seen[field]; !exists {
			c.collect.fields.WithLabelValues(source, mode, field).Inc()
			seen[field] = struct{}{}
		}
	}
}

// ObserveCollectWorkerEvent counts bounded worker events without task identifiers.
func (c *Catalog) ObserveCollectWorkerEvent(source string, batch bool, event string) {
	if c == nil || c.collect.events == nil {
		return
	}
	switch event {
	case "source_budget_wait_timeout", "redis_unavailable", "retry_scheduled", "worker_interrupted":
		source, mode := collectMetricLabels(source, batch)
		c.collect.events.WithLabelValues(source, mode, event).Inc()
	}
}
