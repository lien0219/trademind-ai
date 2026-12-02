package collect

import (
	"encoding/json"
	"strings"
)

const compatibilityPlaceholderSKUJSON = `{"compatibilityPlaceholder":true,"sourceObserved":false,"origin":"compatibility_fallback"}`

func compatibilityPlaceholderSKUData() json.RawMessage {
	return json.RawMessage(compatibilityPlaceholderSKUJSON)
}

// markCompatibilitySKUAsPartialResult preserves the normalized product while
// recording that its generated price-only SKU is not a source-observed variant.
func markCompatibilitySKUAsPartialResult(result json.RawMessage) json.RawMessage {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(result, &envelope); err != nil || len(envelope) == 0 {
		return result
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(envelope["raw"], &raw); err != nil || raw == nil {
		return result
	}

	raw["compatibilityPlaceholderSKU"] = json.RawMessage(`true`)
	raw["collectStatus"] = json.RawMessage(`"partial_success"`)
	var missingFields []string
	_ = json.Unmarshal(raw["missingFields"], &missingFields)
	found := false
	for _, field := range missingFields {
		if strings.EqualFold(strings.TrimSpace(field), "skus") {
			found = true
			break
		}
	}
	if !found {
		missingFields = append(missingFields, "skus")
	}
	encodedMissing, err := json.Marshal(missingFields)
	if err != nil {
		return result
	}
	raw["missingFields"] = encodedMissing

	encodedRaw, err := json.Marshal(raw)
	if err != nil {
		return result
	}
	envelope["raw"] = encodedRaw
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return result
	}
	return encoded
}
