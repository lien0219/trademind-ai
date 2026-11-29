package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// PinduoduoProfileKey is the dedicated collector persistent profile (not 1688/custom).
const PinduoduoProfileKey = "pinduoduo"

func isPifaPinduoduoURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "pifa.pinduoduo.com" || strings.HasSuffix(host, ".pifa.pinduoduo.com")
}

func isPinduoduoCollectURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || !isPifaPinduoduoURL(raw) {
		return false
	}
	path := strings.ToLower(u.Path)
	if path != "/goods/detail" && path != "/goods/detail/" {
		return false
	}
	id := strings.TrimSpace(u.Query().Get("gid"))
	if id == "" {
		id = strings.TrimSpace(u.Query().Get("goods_id"))
	}
	return id != "" && strings.Trim(id, "0123456789") == "" && strings.ContainsAny(id, "123456789")
}

func validatePinduoduoCollectURL(raw string) error {
	if !isPinduoduoCollectURL(raw) {
		return fmt.Errorf("UNSUPPORTED_PINDUODUO_URL: use a Pifa product detail link with a numeric gid")
	}
	return nil
}

func filterPinduoduoBatchURLs(urls []string) (valid []string, skipped []string) {
	seen := make(map[string]struct{}, len(urls))
	for _, raw := range urls {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if !isPinduoduoCollectURL(value) {
			skipped = append(skipped, value)
			continue
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		valid = append(valid, value)
	}
	return valid, skipped
}

func (s *Service) buildPinduoduoRequestOptions(ctx context.Context, _sourceURL string, useBrowserProfile bool) []byte {
	opts := map[string]any{"useBrowserProfile": useBrowserProfile}
	if useBrowserProfile {
		opts["profileKey"] = PinduoduoProfileKey
	}
	if s != nil && s.Settings != nil {
		m, err := s.Settings.PlainByGroup(ctx, 0, "collector")
		if err == nil && len(m) > 0 {
			if v := strings.TrimSpace(m["collect_pinduoduo_timeout_ms"]); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					opts["gotoTimeoutMs"] = n
				}
			} else if v := strings.TrimSpace(m["goto_timeout_ms"]); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					opts["gotoTimeoutMs"] = n
				}
			}
		}
	}
	blob, _ := json.Marshal(opts)
	return blob
}

func mergeJSONIntoCollectorOpts(base map[string]any, blob []byte) map[string]any {
	if len(blob) == 0 {
		return base
	}
	var extra map[string]any
	if err := json.Unmarshal(blob, &extra); err != nil || len(extra) == 0 {
		return base
	}
	if base == nil {
		return extra
	}
	for k, v := range extra {
		base[k] = v
	}
	return base
}
