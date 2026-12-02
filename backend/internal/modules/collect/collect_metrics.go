package collect

import (
	"encoding/json"
	"time"
)

func (s *Service) observeCollectAttempt(task *CollectTask, err error, duration time.Duration) {
	if s.Metrics == nil {
		return
	}
	result := "failure"
	switch collectorErrorCode(err) {
	case "TIMEOUT", "PAGE_TIMEOUT", "PAGE_LOAD_TIMEOUT", "COLLECTOR_RESPONSE_TIMEOUT":
		result = "timeout"
	case "RATE_LIMITED":
		result = "rate_limited"
	case "PAGE_BLOCKED", "PAGE_BLOCKED_OR_VERIFY_REQUIRED", "CAPTCHA":
		result = "blocked"
	case "LOGIN_REQUIRED", "PROFILE_LOGIN_REQUIRED", "WECHAT_AUTH_REQUIRED":
		result = "login_required"
	case "VERIFY_REQUIRED":
		result = "verification_required"
	case "ACCESS_DENIED":
		result = "access_denied"
	case "COLLECTOR_AUTH_REJECTED":
		result = "service_auth"
	case "COLLECTOR_OUTCOME_UNKNOWN":
		result = "unknown"
	default:
		if err == nil {
			result = "success"
		}
	}
	s.Metrics.ObserveCollectAttempt(canonicalCollectProviderSource(task.Source), task.BatchID != nil, result, duration)
}

func (s *Service) observeCollectQuality(task *CollectTask, raw json.RawMessage) {
	if s.Metrics == nil {
		return
	}
	quality := deriveCollectResultQuality(raw)
	s.Metrics.ObserveCollectQuality(canonicalCollectProviderSource(task.Source), task.BatchID != nil, quality.Status, quality.MissingFields)
}

func (s *Service) observeCollectWorkerEvent(task *CollectTask, event string) {
	s.Metrics.ObserveCollectWorkerEvent(canonicalCollectProviderSource(task.Source), task.BatchID != nil, event)
}
