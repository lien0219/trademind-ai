package collect

import "testing"

func TestRateLimitedCollectorErrorsAreNeverAutomaticallyRetried(t *testing.T) {
	for _, inBatch := range []bool{false, true} {
		if isCollectorCodeRetryable("RATE_LIMITED", inBatch, BatchSourcePolicy{RetryOnTimeout: true}) {
			t.Fatalf("RATE_LIMITED retryable for inBatch=%v", inBatch)
		}
	}
}

func TestRateLimitedCollectorErrorsAreReportedSeparatelyFromAccessChallenges(t *testing.T) {
	if _, ok := rateLimitedErrorCodes()["RATE_LIMITED"]; !ok {
		t.Fatal("RATE_LIMITED must have a dedicated batch counter")
	}
	if _, ok := blockedErrorCodes()["RATE_LIMITED"]; ok {
		t.Fatal("rate limiting must not be reported as an access challenge")
	}
	if hint := collectFailureHint("RATE_LIMITED", "taobao_tmall", false); hint == "" {
		t.Fatal("RATE_LIMITED needs actionable recovery guidance")
	}
}
