package collect

import (
	"context"
	"encoding/json"
	"testing"
)

func decodeOptions(t *testing.T, blob []byte) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(blob, &got); err != nil {
		t.Fatalf("decode options: %v", err)
	}
	return got
}

func TestResolveUseBrowserProfileHonorsExplicitOptInAndLegacyDefault(t *testing.T) {
	cases := []struct {
		name          string
		options       []byte
		legacyDefault bool
		want          bool
	}{
		{name: "legacy task without options keeps profile behavior", legacyDefault: true, want: true},
		{name: "explicit anonymous opt out", options: []byte(`{"useBrowserProfile":false}`), legacyDefault: true, want: false},
		{name: "explicit profile opt in", options: []byte(`{"useBrowserProfile":true}`), want: true},
		{name: "missing flag uses legacy default", options: []byte(`{"batchMode":true}`), legacyDefault: true, want: true},
		{name: "new anonymous default", options: []byte(`{"useBrowserProfile":false}`), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveUseBrowserProfile(tc.options, tc.legacyDefault); got != tc.want {
				t.Fatalf("resolveUseBrowserProfile() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPinduoduoRequestOptionsRequireExplicitProfileOptIn(t *testing.T) {
	ctx := context.Background()
	url := "https://pifa.pinduoduo.com/goods/detail/?gid=123"
	for _, useProfile := range []bool{false, true} {
		got := decodeOptions(t, (&Service{}).buildPinduoduoRequestOptions(ctx, url, useProfile))
		if got["useBrowserProfile"] != useProfile {
			t.Fatalf("useBrowserProfile = %v, want %v", got["useBrowserProfile"], useProfile)
		}
		if useProfile && got["profileKey"] != PinduoduoProfileKey {
			t.Fatalf("profileKey = %v, want %q", got["profileKey"], PinduoduoProfileKey)
		}
		if !useProfile && got["profileKey"] != nil {
			t.Fatalf("anonymous options unexpectedly include profileKey: %v", got["profileKey"])
		}
	}
}

func TestTaobaoTmallRequestOptionsRequireExplicitProfileOptIn(t *testing.T) {
	for _, useProfile := range []bool{false, true} {
		got := decodeOptions(t, (&Service{}).buildTaobaoTmallRequestOptions(context.Background(), "https://item.taobao.com/item.htm?id=1", useProfile))
		if got["useBrowserProfile"] != useProfile {
			t.Fatalf("useBrowserProfile = %v, want %v", got["useBrowserProfile"], useProfile)
		}
		if useProfile && got["profileKey"] != TaobaoTmallProfileKey {
			t.Fatalf("profileKey = %v, want %q", got["profileKey"], TaobaoTmallProfileKey)
		}
		if !useProfile && got["profileKey"] != nil {
			t.Fatalf("anonymous options unexpectedly include profileKey: %v", got["profileKey"])
		}
	}
}

func Test1688RequestOptionsKeepAnonymousDefaultExplicit(t *testing.T) {
	if got := decodeOptions(t, build1688RequestOptions(false)); got["useBrowserProfile"] != false {
		t.Fatalf("anonymous useBrowserProfile = %v, want false", got["useBrowserProfile"])
	}
	if got := decodeOptions(t, build1688RequestOptions(true)); got["useBrowserProfile"] != true {
		t.Fatalf("profile useBrowserProfile = %v, want true", got["useBrowserProfile"])
	}
}

func TestCreateBatchBodyProfileFlagDefaultsToAnonymous(t *testing.T) {
	var body CreateBatchBody
	if err := json.Unmarshal([]byte(`{"source":"pinduoduo","urls":["https://pifa.pinduoduo.com/goods/detail/?gid=123"]}`), &body); err != nil {
		t.Fatalf("decode legacy batch request: %v", err)
	}
	if body.UseBrowserProfile {
		t.Fatal("omitted useBrowserProfile must default to false")
	}
}
