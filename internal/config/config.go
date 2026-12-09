// Package config reads artex-mcp settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Mode selects which tool groups are registered. Phase 1 implements only read.
const (
	ModeRead = "read"
)

// Config holds everything artex-mcp needs to reach the Artex server.
type Config struct {
	BaseURL  string        // ARTEX_URL
	Username string        // ARTEX_USERNAME (Artex accepts only "ARTEX")
	Password string        // ARTEX_PASSWORD or the contents of ARTEX_PASSWORD_FILE
	Timeout  time.Duration // ARTEX_TIMEOUT
	MaxChars int           // ARTEX_MAX_CHARS: upper bound on one tool result's text
	Mode     string        // ARTEX_MCP_MODE
}

// Defaults.
const (
	DefaultURL      = "http://127.0.0.1:8787"
	DefaultUsername = "ARTEX"
	DefaultTimeout  = 30 * time.Second
	DefaultMaxChars = 20000
	minMaxChars     = 1000
)

// Load reads the configuration. getenv and readFile are injected for tests;
// pass os.Getenv and os.ReadFile in production.
func Load(getenv func(string) string, readFile func(string) ([]byte, error)) (Config, error) {
	c := Config{
		BaseURL:  strings.TrimRight(strings.TrimSpace(getenv("ARTEX_URL")), "/"),
		Username: strings.TrimSpace(getenv("ARTEX_USERNAME")),
		Password: getenv("ARTEX_PASSWORD"),
		Timeout:  DefaultTimeout,
		MaxChars: DefaultMaxChars,
		Mode:     strings.TrimSpace(getenv("ARTEX_MCP_MODE")),
	}
	if c.BaseURL == "" {
		c.BaseURL = DefaultURL
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("ARTEX_URL must be an http(s) URL, got %q", c.BaseURL)
	}
	if c.Username == "" {
		c.Username = DefaultUsername
	}
	if c.Password == "" {
		if path := strings.TrimSpace(getenv("ARTEX_PASSWORD_FILE")); path != "" {
			b, err := readFile(path)
			if err != nil {
				return Config{}, fmt.Errorf("read ARTEX_PASSWORD_FILE: %w", err)
			}
			c.Password = strings.TrimRight(string(b), "\r\n")
		}
	}
	if c.Password == "" {
		return Config{}, errors.New("ARTEX_PASSWORD or ARTEX_PASSWORD_FILE is required")
	}
	if v := strings.TrimSpace(getenv("ARTEX_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("ARTEX_TIMEOUT must be a positive duration such as 30s, got %q", v)
		}
		c.Timeout = d
	}
	if v := strings.TrimSpace(getenv("ARTEX_MAX_CHARS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < minMaxChars {
			return Config{}, fmt.Errorf("ARTEX_MAX_CHARS must be an integer >= %d, got %q", minMaxChars, v)
		}
		c.MaxChars = n
	}
	if c.Mode == "" {
		c.Mode = ModeRead
	}
	if c.Mode != ModeRead {
		return Config{}, fmt.Errorf("ARTEX_MCP_MODE %q is not supported yet (only %q)", c.Mode, ModeRead)
	}
	return c, nil
}

// FromEnv loads the configuration from the process environment.
func FromEnv() (Config, error) { return Load(os.Getenv, os.ReadFile) }
