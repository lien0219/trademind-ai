package collect

import (
	"encoding/json"
	"math"
	"strings"
)

const (
	CollectResultQualityComplete = "complete"
	CollectResultQualityPartial  = "partial"
	CollectResultQualityUnknown  = "unknown"
)

// CollectResultQualityDTO describes extracted-field quality without changing
// the task execution status: a partial result can still be a successfully
// executed collection task.
type CollectResultQualityDTO struct {
	Status        string   `json:"status"`
	MissingFields []string `json:"missingFields,omitempty"`
	WarningCount  int      `json:"warningCount,omitempty"`
}

type collectorQualityPayload struct {
	Raw json.RawMessage `json:"raw"`
}

type collectorQualityDetails struct {
	CollectStatus   string          `json:"collectStatus"`
	Completeness    *float64        `json:"completeness"`
	MissingFields   []string        `json:"missingFields"`
	QualityWarnings []string        `json:"qualityWarnings"`
	Warnings        []string        `json:"warnings"`
	AccessReport    json.RawMessage `json:"accessReport"`
}

type collectorAccessReportQuality struct {
	MissingFields []string `json:"missingFields"`
	Warnings      []string `json:"warnings"`
}

func deriveCollectResultQuality(rawResult json.RawMessage) CollectResultQualityDTO {
	out := CollectResultQualityDTO{Status: CollectResultQualityUnknown}
	if len(rawResult) == 0 || !json.Valid(rawResult) {
		return out
	}
	var payload collectorQualityPayload
	if err := json.Unmarshal(rawResult, &payload); err != nil || len(payload.Raw) == 0 || !json.Valid(payload.Raw) {
		return out
	}
	var raw collectorQualityDetails
	if err := json.Unmarshal(payload.Raw, &raw); err != nil {
		return out
	}

	missingFields := make([]string, 0, len(raw.MissingFields))
	seenMissing := make(map[string]struct{}, len(raw.MissingFields))
	appendMissing := func(values []string) {
		for _, value := range values {
			field := strings.TrimSpace(value)
			if field == "" {
				continue
			}
			key := strings.ToLower(field)
			if _, exists := seenMissing[key]; exists {
				continue
			}
			seenMissing[key] = struct{}{}
			missingFields = append(missingFields, field)
		}
	}
	appendMissing(raw.MissingFields)

	warnings := make(map[string]struct{})
	appendWarnings := func(values []string) {
		for _, value := range values {
			warning := strings.TrimSpace(value)
			if warning != "" {
				warnings[warning] = struct{}{}
			}
		}
	}
	appendWarnings(raw.QualityWarnings)
	appendWarnings(raw.Warnings)
	if len(raw.AccessReport) > 0 && json.Valid(raw.AccessReport) {
		var report collectorAccessReportQuality
		if json.Unmarshal(raw.AccessReport, &report) == nil {
			appendMissing(report.MissingFields)
			appendWarnings(report.Warnings)
		}
	}

	out.MissingFields = missingFields
	out.WarningCount = len(warnings)
	status := strings.ToLower(strings.TrimSpace(raw.CollectStatus))
	partial := status == CollectResultQualityPartial || status == "partial_success" || status == "failed" || len(missingFields) > 0 || len(warnings) > 0
	if raw.Completeness != nil && !math.IsNaN(*raw.Completeness) && !math.IsInf(*raw.Completeness, 0) && *raw.Completeness < 1 {
		partial = true
	}
	if partial {
		out.Status = CollectResultQualityPartial
		return out
	}
	if status == CollectResultQualityComplete || status == "success" {
		out.Status = CollectResultQualityComplete
	}
	return out
}

func hasPartialCollectResult(rawResult json.RawMessage) bool {
	return deriveCollectResultQuality(rawResult).Status == CollectResultQualityPartial
}

func countPartialCollectorResults(tasks []CollectTask) int {
	count := 0
	for i := range tasks {
		if tasks[i].Status == StatusSuccess && hasPartialCollectResult(json.RawMessage(tasks[i].RawResult)) {
			count++
		}
	}
	return count
}
