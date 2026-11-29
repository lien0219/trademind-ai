package collect

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// is1688CollectURL accepts only the canonical 1688 offer-detail URL shape.
func is1688CollectURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host != "detail.1688.com" {
		return false
	}
	path := strings.ToLower(u.Path)
	if !strings.HasPrefix(path, "/offer/") || !strings.HasSuffix(path, ".html") {
		return false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, "/offer/"), ".html")
	return id != "" && !strings.Contains(id, "/") && strings.Trim(id, "0123456789") == "" && strings.ContainsAny(id, "123456789")
}

func validate1688CollectURL(raw string) error {
	if !is1688CollectURL(raw) {
		return fmt.Errorf("INVALID_URL: expected detail.1688.com/offer/<numeric-id>.html")
	}
	return nil
}

func filter1688BatchURLs(urls []string) (valid []string, skipped []string) {
	seen := make(map[string]struct{}, len(urls))
	for _, raw := range urls {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if !is1688CollectURL(value) {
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

// resolveUseBrowserProfile preserves legacy profile behavior for stored tasks
// without the flag while honoring explicit anonymous/profile choices on new tasks.
func resolveUseBrowserProfile(options []byte, legacyDefault bool) bool {
	if len(options) == 0 {
		return legacyDefault
	}
	var snapshot struct {
		UseBrowserProfile *bool `json:"useBrowserProfile"`
	}
	if err := json.Unmarshal(options, &snapshot); err != nil || snapshot.UseBrowserProfile == nil {
		return legacyDefault
	}
	return *snapshot.UseBrowserProfile
}

func is1688CollectSource(source string) bool {
	return strings.EqualFold(strings.TrimSpace(source), "1688")
}

func build1688RequestOptions(useBrowserProfile bool) []byte {
	blob, _ := json.Marshal(map[string]any{"useBrowserProfile": useBrowserProfile})
	return blob
}
