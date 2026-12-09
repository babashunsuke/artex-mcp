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

// Mode selects which tool groups are registered. read is always on; control
// adds the task-control write tools (Phase 2a); config adds the settings and
// agent-visibility write tools (Phase 2b).
const (
	ModeRead     = "read"
	ModeControl  = "control"
	ModeConfig   = "config"
	ModeTriage   = "triage"
	ModeConverse = "converse"
	ModeAdmin    = "admin"
)

// knownModes are the tool groups ARTEX_MCP_MODE may name.
var knownModes = map[string]bool{ModeRead: true, ModeControl: true, ModeConfig: true, ModeTriage: true, ModeConverse: true, ModeAdmin: true}

// Config holds everything artex-mcp needs to reach the Artex server.
type Config struct {
	BaseURL  string        // ARTEX_URL
	Username string        // ARTEX_USERNAME (Artex accepts only "ARTEX")
	Password string        // ARTEX_PASSWORD or the contents of ARTEX_PASSWORD_FILE
	Timeout  time.Duration // ARTEX_TIMEOUT
	MaxChars int           // ARTEX_MAX_CHARS: upper bound on one tool result's text
	Modes    []string      // ARTEX_MCP_MODE: read is always present

	// AllowDestructive is the first of the destructive double gate: when false,
	// the delete/purge tools are not registered at all. The second gate is each
	// such tool's confirm argument, which must match its target.
	AllowDestructive bool // ARTEX_ALLOW_DESTRUCTIVE
}

// HasMode reports whether group m is enabled.
func (c Config) HasMode(m string) bool {
	for _, x := range c.Modes {
		if x == m {
			return true
		}
	}
	return false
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
	modes, err := parseModes(getenv("ARTEX_MCP_MODE"))
	if err != nil {
		return Config{}, err
	}
	c.Modes = modes
	c.AllowDestructive = truthy(getenv("ARTEX_ALLOW_DESTRUCTIVE"))
	return c, nil
}

// truthy reports whether an env flag is set to an affirmative value.
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// parseModes splits ARTEX_MCP_MODE (comma-separated), always includes read,
// dedupes, rejects unknown names, and returns a stable order (read first).
func parseModes(raw string) ([]string, error) {
	set := map[string]bool{ModeRead: true}
	for _, p := range strings.Split(raw, ",") {
		m := strings.ToLower(strings.TrimSpace(p))
		if m == "" {
			continue
		}
		if !knownModes[m] {
			return nil, fmt.Errorf("ARTEX_MCP_MODE %q is not a known mode (read, control, config, triage)", m)
		}
		set[m] = true
	}
	out := []string{ModeRead}
	for _, m := range []string{ModeControl, ModeConfig, ModeTriage, ModeConverse, ModeAdmin} {
		if set[m] {
			out = append(out, m)
		}
	}
	return out, nil
}

// FromEnv loads the configuration from the process environment.
func FromEnv() (Config, error) { return Load(os.Getenv, os.ReadFile) }
