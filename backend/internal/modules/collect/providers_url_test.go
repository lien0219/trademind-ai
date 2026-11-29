package collect

import "testing"

func TestLooksLikeCollectURLRejectsCredentialsAndMalformedTargets(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{url: "https://example.com/product/1", want: true},
		{url: "HTTP://example.com/product/1", want: true},
		{url: "https://user:pass@example.com/product/1", want: false},
		{url: "http://127.0.0.1:3100/product/1", want: false},
		{url: "http://localhost:3100/product/1", want: false},
		{url: "http://192.168.1.5/product/1", want: false},
		{url: "https:///product/1", want: false},
		{url: "ftp://example.com/product/1", want: false},
		{url: "/product/1", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := looksLikeCollectURL(tc.url); got != tc.want {
				t.Fatalf("looksLikeCollectURL(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}
