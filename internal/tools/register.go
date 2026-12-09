// Package tools defines the MCP tools artex-mcp exposes.
//
// Phase 1 registers only the read group: every tool here issues GET requests
// against Artex and never changes its state.
package tools

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/local/artex-mcp/internal/client"
	"github.com/local/artex-mcp/internal/config"
	"github.com/local/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// API is what the tools need from the Artex client (an interface for tests).
type API interface {
	GetJSON(ctx context.Context, path string, q client.Query) (any, error)
	Get(ctx context.Context, path string, q client.Query) ([]byte, string, error)
}

// Deps carries the shared state every tool handler uses.
type Deps struct {
	API      API
	MaxChars int // cap on one result's text
}

// Register adds the tool groups enabled by mode to s.
func Register(s *mcp.Server, d *Deps, mode string) error {
	switch mode {
	case config.ModeRead:
		registerTasks(s, d)
		registerFindings(s, d)
		registerAssets(s, d)
		registerTraffic(s, d)
		registerRecords(s, d)
		return nil
	default:
		return fmt.Errorf("unknown mode %q", mode)
	}
}

// readOnly is the annotation set for tools that only GET from Artex.
func readOnly(title string) *mcp.ToolAnnotations {
	f := false
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &f}
}

// text wraps s as a successful tool result.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// jsonResult renders v as capped JSON text.
func (d *Deps) jsonResult(v any) (*mcp.CallToolResult, any, error) {
	return text(shape.JSON(v, d.MaxChars)), nil, nil
}

// clamp bounds n to [1, max], using def when n <= 0.
func clamp(n, def, max int) int {
	if n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// seg escapes one path segment and rejects blanks.
func seg(name, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return url.PathEscape(v), nil
}

// asMap returns v as an object, or an empty one.
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
