package collect

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
)

func TestGeneratedCompatibilitySKUIsMarkedUnobservedAndPartial(t *testing.T) {
	normalizers := []struct {
		name      string
		source    string
		normalize func(string, *normalizedProduct, json.RawMessage) (product.ImportDraftParams, json.RawMessage)
	}{
		{name: "custom", source: "custom", normalize: normalizeCustomImport},
		{name: "pinduoduo", source: "pinduoduo", normalize: normalizePinduoduoImport},
		{name: "taobao_tmall", source: "taobao_tmall", normalize: normalizeTaobaoTmallImport},
	}

	for _, tc := range normalizers {
		t.Run(tc.name, func(t *testing.T) {
			input := json.RawMessage(`{"source":"custom","sourceUrl":"https://example.test/item/1","title":"Sample item","currency":"CNY","mainImages":["https://example.test/item.jpg"],"raw":{"productPrice":19.5}}`)
			normalized, err := parseNormalized(input)
			require.NoError(t, err)

			params, result := tc.normalize(tc.source, normalized, input)
			require.Len(t, params.SKUs, 1)
			require.Equal(t, "默认规格", params.SKUs[0].SKUName)

			var skuRaw map[string]any
			require.NoError(t, json.Unmarshal(params.SKUs[0].RawSKU, &skuRaw))
			require.Equal(t, true, skuRaw["compatibilityPlaceholder"])
			require.Equal(t, false, skuRaw["sourceObserved"])

			require.JSONEq(t, string(result), string(params.FullNormalizedJSON))
			quality := deriveCollectResultQuality(result)
			require.Equal(t, CollectResultQualityPartial, quality.Status)
			require.Equal(t, []string{"skus"}, quality.MissingFields)
		})
	}
}
