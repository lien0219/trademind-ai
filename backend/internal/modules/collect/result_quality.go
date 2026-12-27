package collect

import (
	"encoding/json"

	"github.com/trademind-ai/trademind/backend/internal/pkg/collectquality"
)

const (
	CollectResultQualityComplete = collectquality.Complete
	CollectResultQualityPartial  = collectquality.Partial
	CollectResultQualityUnknown  = collectquality.Unknown
)

type CollectResultQualityDTO = collectquality.Summary

func deriveCollectResultQuality(rawResult json.RawMessage) CollectResultQualityDTO {
	return collectquality.Derive(rawResult)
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
