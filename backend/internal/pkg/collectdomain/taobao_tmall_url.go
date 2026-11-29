package collectdomain

import (
	"net/url"
	"strings"
)

var taobaoTmallSupportedProductHosts = map[string]struct{}{
	"item.taobao.com":   {},
	"detail.tmall.com":  {},
	"detail.tmall.hk":   {},
	"world.taobao.com":  {},
	"chaoshi.tmall.com": {},
	"ju.taobao.com":     {},
}

// IsTaobaoEcosystemHost reports whether hostname belongs to taobao/tmall ecosystem.
func IsTaobaoEcosystemHost(hostname string) bool {
	host := strings.ToLower(strings.TrimSpace(hostname))
	if host == "" {
		return false
	}
	if _, ok := taobaoTmallSupportedProductHosts[host]; ok {
		return true
	}
	if host == "taobao.com" || strings.HasSuffix(host, ".taobao.com") {
		return true
	}
	if host == "tmall.com" || host == "tmall.hk" || strings.HasSuffix(host, ".tmall.com") || strings.HasSuffix(host, ".tmall.hk") {
		return true
	}
	return false
}

func hasPositiveNumericTaobaoItemID(value string) bool {
	id := strings.TrimSpace(value)
	return id != "" && strings.Trim(id, "0123456789") == "" && strings.ContainsAny(id, "123456789")
}

func isTaobaoTmallProductDetailURL(u *url.URL, host string) bool {
	path := strings.TrimSpace(u.Path)
	if host == "world.taobao.com" {
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) != 2 || !strings.EqualFold(parts[0], "item") {
			return false
		}
		item := parts[1]
		lower := strings.ToLower(item)
		for _, suffix := range []string{".htm", ".html"} {
			if strings.HasSuffix(lower, suffix) {
				id := item[:len(item)-len(suffix)]
				return hasPositiveNumericTaobaoItemID(id)
			}
		}
		return false
	}
	return strings.EqualFold(path, "/item.htm") && hasPositiveNumericTaobaoItemID(u.Query().Get("id"))
}

// ClassifyTaobaoTmallURL returns product_detail, unsupported_taobao, or empty when not taobao ecosystem.
func ClassifyTaobaoTmallURL(urlStr string) string {
	u, err := url.Parse(strings.TrimSpace(urlStr))
	if err != nil || u.User != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return ""
	}
	if _, ok := taobaoTmallSupportedProductHosts[host]; ok {
		if isTaobaoTmallProductDetailURL(u, host) {
			return "product_detail"
		}
		return "unsupported_taobao"
	}
	if IsTaobaoEcosystemHost(host) {
		return "unsupported_taobao"
	}
	return ""
}

// IsSupportedTaobaoTmallProductURL is true for standard taobao/tmall product detail hosts.
func IsSupportedTaobaoTmallProductURL(urlStr string) bool {
	return ClassifyTaobaoTmallURL(urlStr) == "product_detail"
}
