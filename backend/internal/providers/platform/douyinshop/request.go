package douyinshop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	douyinmetrics "github.com/trademind-ai/trademind/backend/internal/metrics/douyin"
	platformp "github.com/trademind-ai/trademind/backend/internal/providers/platform"
)

func (c *Client) do(ctx context.Context, method string, params map[string]any, accessToken string, out any) error {
	started := time.Now()
	paramJSON, err := json.Marshal(normalizeParams(params))
	if err != nil {
		if method == MethodSKUSyncStock {
			return platformp.InventoryNotSent(err)
		}
		return err
	}
	u, err := url.Parse(c.apiBaseURL() + "/" + strings.ReplaceAll(strings.TrimSpace(method), ".", "/"))
	if err != nil {
		if method == MethodSKUSyncStock {
			return platformp.InventoryNotSent(err)
		}
		return err
	}
	common := map[string]string{
		"app_key":     strings.TrimSpace(c.Config.AppKey),
		"method":      strings.TrimSpace(method),
		"param_json":  string(paramJSON),
		"sign_method": "hmac-sha256",
		"timestamp":   strconv.FormatInt(c.now().Unix(), 10),
		"v":           "2",
	}
	if at := strings.TrimSpace(accessToken); at != "" {
		common["access_token"] = at
	}
	common["sign"] = Sign(common, c.Config.AppSecret)

	q := u.Query()
	for k, v := range common {
		if k == "param_json" {
			continue
		}
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(paramJSON))
	if err != nil {
		if method == MethodSKUSyncStock {
			return platformp.InventoryNotSent(err)
		}
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	var platformCode, requestID string
	resp, err := c.httpClient().Do(req)
	if err != nil {
		outErr := mapTransportError(err)
		if method == MethodSKUSyncStock {
			transport := platformp.InventoryHTTPFailure(0, err)
			if _, known := platformp.InventoryFailureKnown(transport); known {
				return transport
			}
			outErr = unknownStockResponse("")
		}
		c.logRequest(ctx, SafeRequestLog{
			Method:    method,
			ElapsedMs: time.Since(started).Milliseconds(),
			Success:   false,
			ErrorCode: outErr.Code,
		})
		c.recordAPIFailure(method, started, outErr)
		return outErr
	}
	defer resp.Body.Close()

	limit := int64(1 << 20)
	if method == MethodSKUSyncStock {
		limit++
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, limit))
	requestID = strings.TrimSpace(resp.Header.Get("X-Tt-Logid"))
	if requestID == "" {
		requestID = strings.TrimSpace(resp.Header.Get("X-Request-Id"))
	}
	if method == MethodSKUSyncStock && (readErr != nil || len(body) > 1<<20 || resp.StatusCode >= 500 ||
		resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusAccepted) {
		return unknownStockResponse(requestID)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		outErr := MapHTTPError(resp.StatusCode, requestID)
		if HTTPStatusRetryable(resp.StatusCode) {
			outErr.Retryable = true
		}
		retryAfter := ParseRetryAfter(resp.Header.Get("Retry-After"))
		if retryAfter > 0 && outErr.RateLimited {
			outErr.RetryAfter = int64(retryAfter.Seconds())
			if outErr.RetryAfter <= 0 {
				outErr.RetryAfter = 2
			}
		}
		c.logRequest(ctx, SafeRequestLog{
			Method:       method,
			RequestID:    requestID,
			ElapsedMs:    time.Since(started).Milliseconds(),
			PlatformCode: outErr.PlatformCode,
			Success:      false,
			ErrorCode:    outErr.Code,
		})
		c.recordAPIFailure(method, started, outErr)
		return outErr
	}

	env, err := parseEnvelope(body)
	if method == MethodSKUSyncStock && (err != nil || env.Code == "") {
		return unknownStockResponse(requestID)
	}
	if err != nil {
		var de *Error
		_ = errors.As(err, &de)
		c.logRequest(ctx, SafeRequestLog{
			Method:    method,
			ElapsedMs: time.Since(started).Milliseconds(),
			Success:   false,
			ErrorCode: codeOrUnknown(de),
		})
		c.recordAPIFailure(method, started, err)
		return err
	}
	if env.RequestID != "" {
		requestID = env.RequestID
	}
	platformCode = env.Code
	if !env.success() {
		outErr := MapPlatformError(env.Code, env.Message, requestID)
		if method == MethodSKUSyncStock {
			// The generic mapper uses message substrings. Do not let a
			// partial result or an incidental "rate" trigger another write.
			data, object := env.Data.(map[string]any)
			msg := strings.ToLower(env.Message)
			if env.Data != nil && (!object || len(data) > 0) || env.Raw["success"] == true ||
				outErr.AuthExpired && !strings.Contains(msg, "expired") && !strings.Contains(msg, "invalid token") && !strings.Contains(msg, "token invalid") ||
				outErr.RateLimited && !strings.Contains(msg, "rate limit") && !strings.Contains(msg, "frequency limit") && !strings.Contains(msg, "too many requests") {
				return unknownStockResponse(requestID)
			}
		}
		c.logRequest(ctx, SafeRequestLog{
			Method:       method,
			RequestID:    requestID,
			ElapsedMs:    time.Since(started).Milliseconds(),
			PlatformCode: platformCode,
			Success:      false,
			ErrorCode:    outErr.Code,
		})
		c.recordAPIFailure(method, started, outErr)
		return outErr
	}
	if method == MethodSKUSyncStock {
		data, ok := env.Data.(map[string]any)
		expected := map[string]string{
			"product_id": fmt.Sprint(params["product_id"]), "sku_id": fmt.Sprint(params["sku_id"]), "stock_num": fmt.Sprint(params["stock_num"]),
		}
		if resp.StatusCode != http.StatusOK || !ok || !platformp.InventoryEchoMatches(env.Raw, expected) || !platformp.InventoryEchoMatches(data, expected) {
			return unknownStockResponse(requestID)
		}
	}
	if err := env.decodeData(out); err != nil {
		var de *Error
		_ = errors.As(err, &de)
		c.logRequest(ctx, SafeRequestLog{
			Method:       method,
			RequestID:    requestID,
			ElapsedMs:    time.Since(started).Milliseconds(),
			PlatformCode: platformCode,
			Success:      false,
			ErrorCode:    codeOrUnknown(de),
		})
		c.recordAPIFailure(method, started, err)
		return err
	}
	c.logRequest(ctx, SafeRequestLog{
		Method:       method,
		RequestID:    requestID,
		ElapsedMs:    time.Since(started).Milliseconds(),
		PlatformCode: platformCode,
		Success:      true,
	})
	douyinmetrics.RecordAPIRequest(method, c.configEnvironment(), time.Since(started), douyinmetrics.APIRequestOutcome{Success: true})
	return nil
}

func normalizeParams(params map[string]any) map[string]any {
	if params == nil {
		return map[string]any{}
	}
	return params
}

func mapTransportError(err error) *Error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return NewError(CodeDouyinRequestTimeout, "douyin openapi request timeout", "", err.Error(), "")
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return NewError(CodeDouyinRequestTimeout, "douyin openapi request timeout", "", err.Error(), "")
	}
	return NewError(CodeUnknownDouyinError, "douyin openapi request failed", "", err.Error(), "")
}

func codeOrUnknown(e *Error) string {
	if e == nil || strings.TrimSpace(e.Code) == "" {
		return CodeUnknownDouyinError
	}
	return e.Code
}

func (c *Client) configEnvironment() string {
	if c == nil {
		return "production"
	}
	return strings.TrimSpace(c.Config.Environment)
}

func (c *Client) recordAPIFailure(method string, started time.Time, err error) {
	douyinmetrics.RecordAPIRequest(method, c.configEnvironment(), time.Since(started), apiRequestOutcomeFromError(err))
}

func apiRequestOutcomeFromError(err error) douyinmetrics.APIRequestOutcome {
	if err == nil {
		return douyinmetrics.APIRequestOutcome{Success: true}
	}
	out := douyinmetrics.APIRequestOutcome{ErrorCode: CodeUnknownDouyinError}
	var de *Error
	if AsError(err, &de) && de != nil {
		out.ErrorCode = de.Code
		out.Retryable = de.Retryable
		out.RateLimited = de.RateLimited
		out.Timeout = de.Code == CodeDouyinRequestTimeout
	}
	return out
}
