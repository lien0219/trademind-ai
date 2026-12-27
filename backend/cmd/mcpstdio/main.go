// Command mcp-stdio connects a local newline-delimited MCP client to TradeMind's
// stateless JSON endpoint. It never opens a listener or reads the server .env.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	endpoint, token := os.Getenv("TRADEMIND_MCP_URL"), os.Getenv("TRADEMIND_MCP_TOKEN")
	if !validURL(endpoint) || !strings.HasPrefix(token, "tm1_") || len(token) != 47 {
		fmt.Fprintln(os.Stderr, "Set TRADEMIND_MCP_URL (HTTPS or loopback) and TRADEMIND_MCP_TOKEN in the MCP client")
		os.Exit(2)
	}
	client := &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if err := relay(client, endpoint, token, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "MCP transport closed; verify server URL, grant and request size")
		os.Exit(1)
	}
}

func validURL(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "/api/mcp" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}

func relay(client *http.Client, endpoint, token string, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), 65537)
	version := ""
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var message struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
		}
		if json.Unmarshal(line, &message) != nil || message.Method == "" {
			return errors.New("invalid request")
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(line))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		if version != "" {
			req.Header.Set("MCP-Protocol-Version", version)
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		res.Body.Close()
		if err != nil {
			return err
		}
		if len(message.ID) == 0 {
			continue
		}
		var buf bytes.Buffer
		if res.StatusCode != 200 || json.Compact(&buf, data) != nil {
			if err := json.NewEncoder(out).Encode(map[string]any{"jsonrpc": "2.0", "id": message.ID, "error": map[string]any{"code": -32000, "message": fmt.Sprintf("TradeMind MCP HTTP %d", res.StatusCode)}}); err != nil {
				return err
			}
			continue
		}
		if message.Method == "initialize" {
			var init struct {
				Result struct {
					ProtocolVersion string `json:"protocolVersion"`
				} `json:"result"`
			}
			if err := json.Unmarshal(data, &init); err != nil {
				return err
			}
			version = init.Result.ProtocolVersion
		}
		if _, err = fmt.Fprintln(out, buf.String()); err != nil {
			return err
		}
	}
	return scanner.Err()
}
