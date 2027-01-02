package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const latestReleaseURL = "https://api.github.com/repos/lien0219/trademind-ai/releases/latest"

var stableTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type GitHub struct {
	client *http.Client
}

func NewGitHub() *GitHub {
	return &GitHub{client: &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (g *GitHub) Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", fmt.Errorf("create release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "TradeMind-Version-Check")
	res, err := g.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request latest release: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("latest release returned HTTP %d", res.StatusCode)
	}
	const maxBytes = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return "", fmt.Errorf("read latest release: %w", err)
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      *bool  `json:"draft"`
		Prerelease *bool  `json:"prerelease"`
	}
	if len(body) > maxBytes || json.Unmarshal(body, &release) != nil ||
		release.Draft == nil || *release.Draft || release.Prerelease == nil || *release.Prerelease ||
		len(release.Tag) > 49 || !stableTag.MatchString(release.Tag) {
		return "", errors.New("invalid stable release")
	}
	return strings.TrimPrefix(release.Tag, "v"), nil
}
