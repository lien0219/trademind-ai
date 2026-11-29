package collect

import (
	"testing"

	"github.com/trademind-ai/trademind/backend/internal/modules/tenantconfig"
)

func TestFindCollectProviderResolvesLegacyAliases(t *testing.T) {
	providers := defaultCollectProvidersFallback()
	for _, tc := range []struct {
		name   string
		source string
		want   string
	}{
		{name: "pdd", source: "pdd", want: "pinduoduo"},
		{name: "taobao", source: "taobao", want: "taobao_tmall"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := findCollectProvider(providers, tc.source)
			if got == nil || got.Source != tc.want {
				t.Fatalf("findCollectProvider(%q) = %#v, want source %q", tc.source, got, tc.want)
			}
		})
	}
}

func TestCheckCollectSourcePolicyResolvesLegacyAliases(t *testing.T) {
	cfg := tenantconfig.Collect{AllowedSources: []string{"pinduoduo", "taobao_tmall"}}
	for _, source := range []string{"pdd", "taobao"} {
		if err := checkCollectSourcePolicy(cfg, source); err != nil {
			t.Fatalf("checkCollectSourcePolicy(%q) = %v, want nil", source, err)
		}
	}
}
