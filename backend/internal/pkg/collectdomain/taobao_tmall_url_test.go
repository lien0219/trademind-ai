package collectdomain

import "testing"

func TestClassifyTaobaoTmallURLRequiresProductDetailShape(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"https://item.taobao.com/item.htm?id=123", "product_detail"},
		{"https://detail.tmall.com/item.htm?id=123", "product_detail"},
		{"https://world.taobao.com/item/123.htm", "product_detail"},
		{"https://item.taobao.com/login", "unsupported_taobao"},
		{"https://item.taobao.com/item.htm", "unsupported_taobao"},
		{"https://item.taobao.com/item.htm?id=0", "unsupported_taobao"},
		{"https://item.taobao.com/item.htm?id=abc", "unsupported_taobao"},
		{"https://world.taobao.com/item/abc.htm", "unsupported_taobao"},
		{"https://world.taobao.com/store/123.htm", "unsupported_taobao"},
		{"https://user:pass@item.taobao.com/item.htm?id=123", ""},
		{"javascript://item.taobao.com/item.htm?id=123", ""},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := ClassifyTaobaoTmallURL(tc.url); got != tc.want {
				t.Fatalf("ClassifyTaobaoTmallURL(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}
