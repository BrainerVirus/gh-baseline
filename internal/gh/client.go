// Package gh talks to the GitHub REST and GraphQL APIs as one pinned account.
package gh

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client calls one GitHub host with one account's token.
type Client struct {
	host    string
	api     string // REST base, ending in /
	web     string // web base (for wiki git probes), ending in /
	token   string
	http    *http.Client
	agent   string
	retries int
}

// Options configures a Client. APIBase and WebBase exist for tests; empty
// means the host's real endpoints.
type Options struct {
	Host      string
	Token     string
	APIBase   string
	WebBase   string
	UserAgent string
	HTTP      *http.Client
}

// HTTPError is a non-2xx response.
type HTTPError struct {
	Method, Path string
	Status       int
	Message      string
}

func (e *HTTPError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Status, msg)
}

// StatusOf returns the HTTP status of err, or 0.
func StatusOf(err error) int {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status
	}
	return 0
}

// New builds a Client.
func New(o Options) *Client {
	host := o.Host
	if host == "" {
		host = "github.com"
	}
	api, web := o.APIBase, o.WebBase
	if api == "" {
		if host == "github.com" {
			api = "https://api.github.com/"
		} else {
			api = "https://" + host + "/api/v3/"
		}
	}
	if web == "" {
		web = "https://" + host + "/"
	}
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	agent := o.UserAgent
	if agent == "" {
		agent = "gh-baseline"
	}
	return &Client{host: host, api: withSlash(api), web: withSlash(web), token: o.Token, http: hc, agent: agent, retries: 2}
}

func withSlash(s string) string {
	if strings.HasSuffix(s, "/") {
		return s
	}
	return s + "/"
}

// Host is the GitHub host this client calls.
func (c *Client) Host() string { return c.host }

// REST sends method to path (relative to the API base) with body encoded as
// JSON when not nil, and decodes a JSON response into out when not nil.
// 204 and 205 decode nothing. Server errors and rate limits are retried twice.
func (c *Client) REST(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("encoding %s %s: %w", method, path, err)
		}
	}
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		retry, err := c.do(ctx, method, path, payload, out)
		if err == nil || !retry {
			return err
		}
		lastErr = err
	}
	return lastErr
}

func (c *Client) do(ctx context.Context, method, path string, payload []byte, out any) (bool, error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+strings.TrimPrefix(path, "/"), rd)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Authorization", "Bearer "+c.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return true, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return true, fmt.Errorf("%s %s: reading the response: %w", method, path, err)
	}
	if resp.StatusCode >= 300 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &msg)
		herr := &HTTPError{Method: method, Path: path, Status: resp.StatusCode, Message: msg.Message}
		retry := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode == http.StatusForbidden && strings.Contains(strings.ToLower(msg.Message), "rate limit"))
		return retry, herr
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusResetContent || len(data) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("%s %s: decoding the response: %w", method, path, err)
	}
	return false, nil
}

// GraphQL runs query with variables and decodes "data" into out. GraphQL
// errors (such as a missing token scope) come back as an error.
func (c *Client) GraphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.REST(ctx, http.MethodPost, "graphql", map[string]any{"query": query, "variables": vars}, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return fmt.Errorf("graphql: %s", resp.Errors[0].Message)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(resp.Data, out)
}

// WikiHasPages reports whether owner/name's wiki git repository exists, which
// GitHub creates with the first page. It asks the git smart-HTTP endpoint
// with this client's token, so it never uses a stored credential.
func (c *Client) WikiHasPages(ctx context.Context, owner, name string) (bool, error) {
	u := fmt.Sprintf("%s%s/%s.wiki.git/info/refs?service=git-upload-pack", c.web, owner, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+c.token)))
	resp, err := c.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("probing the wiki of %s/%s: %w", owner, name, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusOK:
		return true, nil
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("probing the wiki of %s/%s: HTTP %d", owner, name, resp.StatusCode)
	}
}
