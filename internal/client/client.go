// Package client is a small read-oriented client for the Artex REST API.
//
// It logs in lazily with the admin credentials, keeps the JWT in memory only,
// and re-logs in once when a request comes back 401 (the token expired or the
// password was changed, which invalidates every issued token).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxBodyBytes caps how much of one response is read into memory.
const maxBodyBytes = 64 << 20

// APIError is a non-2xx answer from Artex.
type APIError struct {
	Method  string
	Path    string
	Status  int
	Message string // Artex's {"error": "..."} text, or the raw body
}

func (e *APIError) Error() string {
	return fmt.Sprintf("artex %s %s: HTTP %d: %s", e.Method, e.Path, e.Status, e.Message)
}

// IsStatus reports whether err is an APIError with the given HTTP status.
func IsStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

// Client talks to one Artex server.
type Client struct {
	base     *url.URL
	username string
	password string
	http     *http.Client

	mu    sync.Mutex
	token string
}

// New returns a client for baseURL (e.g. http://127.0.0.1:8787).
func New(baseURL, username, password string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("parse base URL: %w", err)
	}
	return &Client{
		base:     u,
		username: username,
		password: password,
		http:     &http.Client{Timeout: timeout},
	}, nil
}

// Query builds URL query values, skipping empty strings and non-positive ints
// so unset tool arguments never reach Artex.
type Query url.Values

// Str sets key when v is not blank.
func (q Query) Str(key, v string) Query {
	if v = strings.TrimSpace(v); v != "" {
		url.Values(q).Set(key, v)
	}
	return q
}

// Int sets key when v > 0.
func (q Query) Int(key string, v int) Query {
	if v > 0 {
		url.Values(q).Set(key, strconv.Itoa(v))
	}
	return q
}

// IntAlways sets key even when v is 0 (for 0-based page numbers).
func (q Query) IntAlways(key string, v int) Query {
	url.Values(q).Set(key, strconv.Itoa(v))
	return q
}

// GetJSON GETs path and decodes the JSON body into a generic value
// (map[string]any / []any / json.Number ...).
func (c *Client) GetJSON(ctx context.Context, path string, q Query) (any, error) {
	body, _, err := c.Get(ctx, path, q)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // keep 64-bit ids exact
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("artex GET %s: decode JSON: %w", path, err)
	}
	return v, nil
}

// Get GETs path and returns the raw body and content type.
func (c *Client) Get(ctx context.Context, path string, q Query) ([]byte, string, error) {
	return c.authed(ctx, http.MethodGet, path, q, nil)
}

// SendJSON sends method (POST/PUT/PATCH/DELETE) to path with an optional JSON
// body and decodes the JSON response. An empty 2xx body returns {"ok":true};
// a non-JSON 2xx body is returned under "response". It re-logs in once on 401,
// exactly like the read path.
func (c *Client) SendJSON(ctx context.Context, method, path string, body any) (any, error) {
	return c.SendJSONQuery(ctx, method, path, nil, body)
}

// SendJSONQuery is SendJSON with URL query parameters (for endpoints that take
// the target in the query string, e.g. DELETE /api/llm/records?task=...).
func (c *Client) SendJSONQuery(ctx context.Context, method, path string, q Query, body any) (any, error) {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("artex %s %s: encode body: %w", method, path, err)
		}
	}
	raw, _, err := c.authed(ctx, method, path, q, payload)
	if err != nil {
		return nil, err
	}
	if raw = bytes.TrimSpace(raw); len(raw) == 0 {
		return map[string]any{"ok": true}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep 64-bit ids exact
	var v any
	if err := dec.Decode(&v); err != nil {
		return map[string]any{"ok": true, "response": string(raw)}, nil
	}
	return v, nil
}

// Login forces a fresh login (used by -check and tests).
func (c *Client) Login(ctx context.Context) error {
	_, err := c.login(ctx, "")
	return err
}

func (c *Client) authed(ctx context.Context, method, path string, q Query, payload []byte) ([]byte, string, error) {
	tok, err := c.currentToken(ctx)
	if err != nil {
		return nil, "", err
	}
	body, ctype, err := c.do(ctx, method, path, q, payload, tok)
	if IsStatus(err, http.StatusUnauthorized) {
		if tok, err = c.login(ctx, tok); err != nil {
			return nil, "", err
		}
		body, ctype, err = c.do(ctx, method, path, q, payload, tok)
	}
	return body, ctype, err
}

func (c *Client) currentToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	tok := c.token
	c.mu.Unlock()
	if tok != "" {
		return tok, nil
	}
	return c.login(ctx, "")
}

// login obtains a new token. stale is the token that just failed: when another
// goroutine has already replaced it, that newer token is reused instead of
// logging in again (Artex rate-limits failed logins per client).
func (c *Client) login(ctx context.Context, stale string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.token != stale {
		return c.token, nil
	}
	payload, _ := json.Marshal(map[string]string{"username": c.username, "password": c.password})
	body, _, err := c.do(ctx, http.MethodPost, "/api/auth/login", nil, payload, "")
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) {
			return "", fmt.Errorf("artex login failed (HTTP %d: %s); check ARTEX_USERNAME / ARTEX_PASSWORD", ae.Status, ae.Message)
		}
		return "", fmt.Errorf("artex login failed: %w", err)
	}
	var res struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &res); err != nil || res.Token == "" {
		return "", errors.New("artex login failed: no token in response")
	}
	c.token = res.Token
	return c.token, nil
}

func (c *Client) do(ctx context.Context, method, path string, q Query, payload []byte, token string) ([]byte, string, error) {
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	if len(q) > 0 {
		u.RawQuery = url.Values(q).Encode()
	}
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("artex %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("artex %s %s: read body: %w", method, path, err)
	}
	if len(body) > maxBodyBytes {
		return nil, "", fmt.Errorf("artex %s %s: response larger than %d bytes", method, path, maxBodyBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", &APIError{Method: method, Path: path, Status: resp.StatusCode, Message: errorMessage(body)}
	}
	return body, resp.Header.Get("Content-Type"), nil
}

// errorMessage extracts Artex's {"error": "..."} text, falling back to the body.
func errorMessage(body []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		return e.Error
	}
	s := strings.TrimSpace(string(body))
	if len(s) > 500 {
		s = s[:500] + "..."
	}
	return s
}
