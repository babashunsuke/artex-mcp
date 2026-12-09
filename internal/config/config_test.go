package config

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func noFile(string) ([]byte, error) { return nil, errors.New("no file") }

func TestDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"ARTEX_PASSWORD": "pw"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != DefaultURL || c.Username != "ARTEX" || c.Timeout != 30*time.Second || c.MaxChars != 20000 || c.Mode != ModeRead {
		t.Fatalf("defaults = %+v", c)
	}
}

func TestPasswordFile(t *testing.T) {
	c, err := Load(env(map[string]string{"ARTEX_PASSWORD_FILE": "/p"}), func(string) ([]byte, error) { return []byte("secret\n"), nil })
	if err != nil || c.Password != "secret" {
		t.Fatalf("c=%+v err=%v", c, err)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"ARTEX_PASSWORD":  {},
		"ARTEX_URL":       {"ARTEX_PASSWORD": "pw", "ARTEX_URL": "ftp://x"},
		"ARTEX_TIMEOUT":   {"ARTEX_PASSWORD": "pw", "ARTEX_TIMEOUT": "soon"},
		"ARTEX_MAX_CHARS": {"ARTEX_PASSWORD": "pw", "ARTEX_MAX_CHARS": "10"},
		"ARTEX_MCP_MODE":  {"ARTEX_PASSWORD": "pw", "ARTEX_MCP_MODE": "control"},
	}
	for want, e := range cases {
		if _, err := Load(env(e), noFile); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", want, err)
		}
	}
}
