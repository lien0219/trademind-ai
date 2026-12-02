package collect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CollectorClient calls the Node collector HTTP API with strict timeouts.
type CollectorClient struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

// NewCollectorClient builds an HTTP client using baseURL (no trailing slash) and timeout.
func NewCollectorClient(baseURL string, timeout time.Duration, token string) *CollectorClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &CollectorClient{
		BaseURL: baseURL,
		Token:   strings.TrimSpace(token),
		Client: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *CollectorClient) authorize(req *http.Request) {
	if c == nil || req == nil || strings.TrimSpace(c.Token) == "" {
		return
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
}

// CollectorRejectedError is returned when collector responds with ok=false (e.g. HTTP 422).
type CollectorRejectedError struct {
	Code         string
	Message      string
	AccessReport json.RawMessage `json:"-"`
}

func (e *CollectorRejectedError) Error() string {
	if e == nil {
		return "collector rejected"
	}
	return fmt.Sprintf("collector rejected: %s (%s)", e.Message, e.Code)
}

type collectEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type collectDataProduct struct {
	Product json.RawMessage `json:"product"`
}

// CollectOutcome holds parsed normalized JSON returned by the collector.
type CollectOutcome struct {
	ProductJSON json.RawMessage
}

// Collect invokes POST /v1/collect and returns normalized product JSON on success.
// CustomRuleTestResult is the structured preview from POST /v1/collect/custom-rule-test.
type CustomRuleTestResult struct {
	AccessStatus    string          `json:"accessStatus"`
	FinalURL        string          `json:"finalUrl"`
	HTTPStatus      int             `json:"httpStatus,omitempty"`
	ExtractedFields json.RawMessage `json:"extractedFields"`
	MissingFields   []string        `json:"missingFields"`
	Warnings        []string        `json:"warnings"`
	QualityScore    json.RawMessage `json:"qualityScore,omitempty"`
	ErrorCode       string          `json:"errorCode,omitempty"`
	Suggestion      string          `json:"suggestion"`
	Product         json.RawMessage `json:"product,omitempty"`
}

// AnalyzePageDigest is a safe page structure summary from POST /v1/custom/analyze-page.
type AnalyzePageDigest struct {
	URL          string          `json:"url"`
	FinalURL     string          `json:"finalUrl"`
	AccessStatus string          `json:"accessStatus"`
	Title        string          `json:"title"`
	Meta         json.RawMessage `json:"meta"`
	Candidates   json.RawMessage `json:"candidates"`
	DomHints     []string        `json:"domHints"`
}

// AnalyzePage invokes POST /v1/custom/analyze-page (no full HTML).
func (c *CollectorClient) AnalyzePage(ctx context.Context, rawURL string, options map[string]any) (*AnalyzePageDigest, error) {
	if c == nil || c.Client == nil {
		return nil, fmt.Errorf("collector client unavailable")
	}
	if c.BaseURL == "" {
		return nil, fmt.Errorf("collector base url is empty")
	}
	body := map[string]any{"url": strings.TrimSpace(rawURL)}
	for k, v := range options {
		body[k] = v
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/custom/analyze-page", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("collector invalid json: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		msg := "analyze page failed"
		code := "UNKNOWN"
		if env.Error != nil {
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
			if env.Error.Code != "" {
				code = env.Error.Code
			}
		}
		return nil, &CollectorRejectedError{Code: code, Message: msg}
	}
	var out AnalyzePageDigest
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return nil, fmt.Errorf("parse analyze page: %w", err)
	}
	return &out, nil
}

// CustomRuleTest invokes POST /v1/collect/custom-rule-test (no collect_tasks / products).
func (c *CollectorClient) CustomRuleTest(ctx context.Context, rawURL string, options map[string]any) (*CustomRuleTestResult, error) {
	if c == nil || c.Client == nil {
		return nil, fmt.Errorf("collector client unavailable")
	}
	if c.BaseURL == "" {
		return nil, fmt.Errorf("collector base url is empty")
	}
	body := map[string]any{"url": strings.TrimSpace(rawURL), "options": options}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/collect/custom-rule-test", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("collector invalid json: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		msg := "custom rule test failed"
		code := "UNKNOWN"
		if env.Error != nil {
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
			if env.Error.Code != "" {
				code = env.Error.Code
			}
		}
		return nil, &CollectorRejectedError{Code: code, Message: msg}
	}
	var out CustomRuleTestResult
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return nil, fmt.Errorf("parse custom rule test: %w", err)
	}
	return &out, nil
}

// ProfileAccessDTO mirrors collector POST /v1/browser-profiles/:key/check.
type ProfileAccessDTO struct {
	AccessStatus string `json:"accessStatus"`
	FinalURL     string `json:"finalUrl"`
	HTTPStatus   int    `json:"httpStatus,omitempty"`
	ErrorCode    string `json:"errorCode,omitempty"`
	Message      string `json:"message"`
}

type profileOpenLoginData struct {
	Message     string `json:"message"`
	ProfilePath string `json:"profilePath"`
	AlreadyOpen bool   `json:"alreadyOpen"`
}

// OpenBrowserProfileLogin opens headed persistent browser for manual login (custom profiles).
func (c *CollectorClient) OpenBrowserProfileLogin(ctx context.Context, profileKey, rawURL string) (string, error) {
	if c == nil || c.Client == nil {
		return "", fmt.Errorf("collector client unavailable")
	}
	profileKey = strings.TrimSpace(profileKey)
	rawURL = strings.TrimSpace(rawURL)
	if profileKey == "" || rawURL == "" {
		return "", fmt.Errorf("profileKey and url required")
	}
	body, _ := json.Marshal(map[string]string{"url": rawURL})
	path := fmt.Sprintf("%s/v1/browser-profiles/%s/open-login", c.BaseURL, url.PathEscape(profileKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)
	resp, err := c.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return "", fmt.Errorf("collector invalid json: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		code, msg := "UNKNOWN", "open login failed"
		if env.Error != nil {
			if env.Error.Code != "" {
				code = env.Error.Code
			}
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
		}
		return "", &CollectorRejectedError{Code: code, Message: msg}
	}
	var data profileOpenLoginData
	_ = json.Unmarshal(env.Data, &data)
	if data.Message != "" {
		return data.Message, nil
	}
	return "采集浏览器已打开", nil
}

// CheckBrowserProfileAccess uses profile persistent context to probe URL access.
func (c *CollectorClient) CheckBrowserProfileAccess(ctx context.Context, profileKey, rawURL string) (*ProfileAccessDTO, error) {
	if c == nil || c.Client == nil {
		return nil, fmt.Errorf("collector client unavailable")
	}
	profileKey = strings.TrimSpace(profileKey)
	rawURL = strings.TrimSpace(rawURL)
	body, _ := json.Marshal(map[string]string{"url": rawURL})
	path := fmt.Sprintf("%s/v1/browser-profiles/%s/check", c.BaseURL, url.PathEscape(profileKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("collector invalid json: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		code, msg := "UNKNOWN", "profile check failed"
		if env.Error != nil {
			if env.Error.Code != "" {
				code = env.Error.Code
			}
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
		}
		return nil, &CollectorRejectedError{Code: code, Message: msg}
	}
	var out ProfileAccessDTO
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *CollectorClient) Collect(ctx context.Context, source, rawURL string, options map[string]any) (*CollectOutcome, error) {
	return c.CollectWithTimeout(ctx, source, rawURL, options, 0)
}

// CollectWithTimeout invokes POST /v1/collect. When timeout > 0 it overrides the client default.
func (c *CollectorClient) CollectWithTimeout(ctx context.Context, source, rawURL string, options map[string]any, timeout time.Duration) (*CollectOutcome, error) {
	if c == nil || c.Client == nil {
		return nil, fmt.Errorf("collector client unavailable")
	}
	if c.BaseURL == "" {
		return nil, fmt.Errorf("collector base url is empty")
	}

	body := map[string]any{
		"source": strings.TrimSpace(source),
		"url":    strings.TrimSpace(rawURL),
	}
	if len(options) > 0 {
		body["options"] = options
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/collect", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)

	resp, err := c.doCollectRequest(req, timeout)
	if err != nil {
		return nil, uncertainCollectOutcome(err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return nil, &CollectorRejectedError{Code: "RATE_LIMITED", Message: "collection is rate limited; retry only after reviewing the source policy"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, &CollectorRejectedError{Code: "COLLECTOR_AUTH_REJECTED", Message: "collector service authentication rejected; check service configuration"}
	case http.StatusGatewayTimeout:
		return nil, uncertainCollectOutcome(context.DeadlineExceeded)
	case http.StatusOK, http.StatusUnprocessableEntity:
	default:
		return nil, uncertainCollectOutcome(nil)
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, uncertainCollectOutcome(err)
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, uncertainCollectOutcome(nil)
	}
	if !env.OK && env.Error != nil && strings.TrimSpace(env.Error.Code) != "" {
		return nil, &CollectorRejectedError{Code: env.Error.Code, Message: env.Error.Message, AccessReport: env.Data}
	}
	if resp.StatusCode != http.StatusOK || !env.OK || env.Error != nil {
		return nil, uncertainCollectOutcome(nil)
	}
	var wrap collectDataProduct
	if err := json.Unmarshal(env.Data, &wrap); err != nil || len(wrap.Product) == 0 || bytes.Equal(wrap.Product, []byte("null")) {
		return nil, uncertainCollectOutcome(nil)
	}
	return &CollectOutcome{ProductJSON: wrap.Product}, nil
}

// A service redirect is not part of the Collector contract. In particular, do not
// submit a second POST or forward the service credential to a redirect target.
func (c *CollectorClient) doCollectRequest(req *http.Request, timeout time.Duration) (*http.Response, error) {
	client := *c.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if timeout > 0 {
		client.Timeout = timeout
	}
	return client.Do(req)
}

func uncertainCollectOutcome(err error) *CollectorRejectedError {
	const msg = "collector outcome unknown; verify the previous attempt before retrying"
	var timeout interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return &CollectorRejectedError{Code: "COLLECTOR_RESPONSE_TIMEOUT", Message: "collector response timed out; verify the previous attempt before retrying"}
	}
	return &CollectorRejectedError{Code: "COLLECTOR_OUTCOME_UNKNOWN", Message: msg}
}

func isUncertainCollectOutcome(err error) bool {
	switch collectorErrorCode(err) {
	case "COLLECTOR_OUTCOME_UNKNOWN", "COLLECTOR_RESPONSE_TIMEOUT":
		return true
	default:
		return false
	}
}

// FetchProviders calls GET /v1/providers with a short timeout (independent of Collect timeout).
func (c *CollectorClient) FetchProviders(parent context.Context) ([]CollectProviderDTO, error) {
	if c == nil || c.Client == nil || strings.TrimSpace(c.BaseURL) == "" {
		return nil, fmt.Errorf("collector client unavailable")
	}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/providers", nil)
	if err != nil {
		return nil, err
	}
	c.authorize(req)
	resp, err := c.doCollectRequest(req, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		return nil, fmt.Errorf("collector providers http %d", resp.StatusCode)
	}
	var list []CollectProviderDTO
	if err := json.Unmarshal(env.Data, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// ProbeHealth GET /health with a short timeout for observability (do not use for server-wide /health).
func (c *CollectorClient) ProbeHealth(parent context.Context) (reachable bool, message string) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return false, "collector client unavailable"
	}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/health", nil)
	if err != nil {
		return false, err.Error()
	}
	c.authorize(req)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return true, "ok"
	}
	return false, fmt.Sprintf("collector http %d", resp.StatusCode)
}

func (c *CollectorClient) decodeDataEnvelope(parent context.Context, method, path string, timeout time.Duration) (json.RawMessage, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return nil, fmt.Errorf("collector client unavailable")
	}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authorize(req)
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("collector read body: %w", err)
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("collector invalid json (http %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		msg := "collector returned error"
		code := "UNKNOWN"
		if env.Error != nil {
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
			if env.Error.Code != "" {
				code = env.Error.Code
			}
		}
		return nil, &CollectorRejectedError{Code: code, Message: msg}
	}
	return env.Data, nil
}

func (c *CollectorClient) decodeDataEnvelopeWithBody(
	parent context.Context,
	method, path string,
	body []byte,
	timeout time.Duration,
) (json.RawMessage, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return nil, fmt.Errorf("collector client unavailable")
	}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authorize(req)
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("collector request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("collector read body: %w", err)
	}
	var env collectEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("collector invalid json (http %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		msg := "collector returned error"
		code := "UNKNOWN"
		if env.Error != nil {
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
			if env.Error.Code != "" {
				code = env.Error.Code
			}
		}
		return nil, &CollectorRejectedError{Code: code, Message: msg}
	}
	return env.Data, nil
}

// Get1688AuthStatus calls GET /v1/providers/1688/auth-status.
func (c *CollectorClient) Get1688AuthStatus(parent context.Context) (*Provider1688AuthStatusDTO, error) {
	raw, err := c.decodeDataEnvelope(parent, http.MethodGet, "/v1/providers/1688/auth-status", 90*time.Second)
	if err != nil {
		return nil, err
	}
	var out Provider1688AuthStatusDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse auth status: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}

// Open1688LoginBrowser calls POST /v1/providers/1688/open-login-browser.
func (c *CollectorClient) Open1688LoginBrowser(parent context.Context) (*Provider1688OpenLoginResultDTO, error) {
	raw, err := c.decodeDataEnvelope(parent, http.MethodPost, "/v1/providers/1688/open-login-browser", 60*time.Second)
	if err != nil {
		return nil, err
	}
	var out Provider1688OpenLoginResultDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse open login: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}

// GetPinduoduoAuthStatus calls GET /v1/providers/pinduoduo/auth-status (legacy; prefer CheckPinduoduoLogin).
func (c *CollectorClient) GetPinduoduoAuthStatus(parent context.Context, checkURL, settingsTestURL string) (*ProviderPinduoduoAuthStatusDTO, error) {
	return c.CheckPinduoduoLogin(parent, checkURL, settingsTestURL)
}

// CheckPinduoduoLogin calls POST /v1/providers/pinduoduo/check-login.
func (c *CollectorClient) CheckPinduoduoLogin(parent context.Context, checkURL, settingsTestURL string) (*ProviderPinduoduoAuthStatusDTO, error) {
	body, _ := json.Marshal(map[string]string{
		"url":     strings.TrimSpace(checkURL),
		"testUrl": strings.TrimSpace(settingsTestURL),
	})
	raw, err := c.decodeDataEnvelopeWithBody(parent, http.MethodPost, "/v1/providers/pinduoduo/check-login", body, 90*time.Second)
	if err != nil {
		return nil, err
	}
	var out ProviderPinduoduoAuthStatusDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse pinduoduo check login: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}

// OpenPinduoduoLoginBrowser calls POST /v1/providers/pinduoduo/open-login-browser.
func (c *CollectorClient) OpenPinduoduoLoginBrowser(parent context.Context, loginURL string) (*ProviderPinduoduoOpenLoginResultDTO, error) {
	body, _ := json.Marshal(map[string]string{"url": strings.TrimSpace(loginURL)})
	raw, err := c.decodeDataEnvelopeWithBody(parent, http.MethodPost, "/v1/providers/pinduoduo/open-login-browser", body, 60*time.Second)
	if err != nil {
		return nil, err
	}
	var out ProviderPinduoduoOpenLoginResultDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse pinduoduo open login: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}

// CheckTaobaoTmallLogin calls POST /v1/providers/taobao_tmall/check-login.
func (c *CollectorClient) CheckTaobaoTmallLogin(parent context.Context, checkURL, settingsTestURL string) (*ProviderTaobaoTmallAuthStatusDTO, error) {
	body, _ := json.Marshal(map[string]string{
		"url":     strings.TrimSpace(checkURL),
		"testUrl": strings.TrimSpace(settingsTestURL),
	})
	raw, err := c.decodeDataEnvelopeWithBody(parent, http.MethodPost, "/v1/providers/taobao_tmall/check-login", body, 90*time.Second)
	if err != nil {
		return nil, err
	}
	var out ProviderTaobaoTmallAuthStatusDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse taobao_tmall check login: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}

// OpenTaobaoTmallLoginBrowser calls POST /v1/providers/taobao_tmall/open-login-browser.
func (c *CollectorClient) OpenTaobaoTmallLoginBrowser(parent context.Context, loginURL string) (*ProviderTaobaoTmallOpenLoginResultDTO, error) {
	body, _ := json.Marshal(map[string]string{"url": strings.TrimSpace(loginURL)})
	raw, err := c.decodeDataEnvelopeWithBody(parent, http.MethodPost, "/v1/providers/taobao_tmall/open-login-browser", body, 60*time.Second)
	if err != nil {
		return nil, err
	}
	var out ProviderTaobaoTmallOpenLoginResultDTO
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("collector parse taobao_tmall open login: %w", err)
	}
	out.ProfilePath = ""
	return &out, nil
}
