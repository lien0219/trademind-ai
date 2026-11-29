package collect

import "testing"

func TestPinduoduoCollectURLRequiresPifaDetailAndNumericID(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://pifa.pinduoduo.com/goods/detail/?gid=123", true},
		{"https://pifa.pinduoduo.com/goods/detail/?goods_id=123", true},
		{"https://pifa.pinduoduo.com/goods/detail/", false},
		{"https://pifa.pinduoduo.com/goods/detail/?gid=0", false},
		{"https://pifa.pinduoduo.com/goods/detail/?gid=0000", false},
		{"https://pifa.pinduoduo.com/goods/list/?gid=123", false},
		{"https://user:pass@pifa.pinduoduo.com/goods/detail/?gid=123", false},
		{"https://mobile.yangkeduo.com/goods.html?goods_id=123", false},
		{"ftp://pifa.pinduoduo.com/goods/detail/?gid=123", false},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := isPinduoduoCollectURL(tc.url); got != tc.want {
				t.Fatalf("isPinduoduoCollectURL(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}

func TestFilterPinduoduoBatchURLsSeparatesUnsupportedLinks(t *testing.T) {
	valid, skipped := filterPinduoduoBatchURLs([]string{
		"https://pifa.pinduoduo.com/goods/detail/?gid=123",
		"https://mobile.yangkeduo.com/goods.html?goods_id=123",
		"https://pifa.pinduoduo.com/goods/detail/",
	})
	if len(valid) != 1 || valid[0] != "https://pifa.pinduoduo.com/goods/detail/?gid=123" {
		t.Fatalf("valid = %#v, want the single supported Pifa detail URL", valid)
	}
	if len(skipped) != 2 {
		t.Fatalf("skipped = %#v, want both unsupported URLs", skipped)
	}
}

func Test1688CollectURLRequiresNumericOfferDetailOnExactHost(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://detail.1688.com/offer/1048021652334.html", true},
		{"http://detail.1688.com/offer/123.html", true},
		{"https://detail.1688.com/offer/0.html", false},
		{"https://detail.1688.com/offer/not-an-id.html", false},
		{"https://user:pass@detail.1688.com/offer/123.html", false},
		{"https://detail.1688.com/page/index.html", false},
		{"https://detail.1688.com.evil.example/offer/123.html", false},
		{"javascript://detail.1688.com/offer/123.html", false},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := is1688CollectURL(tc.url); got != tc.want {
				t.Fatalf("is1688CollectURL(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}
