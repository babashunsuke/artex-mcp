// Package tools defines the MCP tools artex-mcp exposes.
//
// Phase 1 registers only the read group: every tool here issues GET requests
// against Artex and never changes its state.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/config"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// API is what the tools need from the Artex client (an interface for tests).
type API interface {
	GetJSON(ctx context.Context, path string, q client.Query) (any, error)
	Get(ctx context.Context, path string, q client.Query) ([]byte, string, error)
	SendJSON(ctx context.Context, method, path string, body any) (any, error)
	SendJSONQuery(ctx context.Context, method, path string, q client.Query, body any) (any, error)
}

// Deps carries the shared state every tool handler uses.
type Deps struct {
	API              API
	MaxChars         int  // cap on one result's text
	AllowDestructive bool // register the delete/purge tools (first destructive gate)
}

// Register adds the tool groups named in modes to s. read is always registered;
// control adds the Phase 2a task-control write tools.
func Register(s *mcp.Server, d *Deps, modes []string) error {
	has := func(m string) bool {
		for _, x := range modes {
			if x == m {
				return true
			}
		}
		return false
	}
	if len(modes) == 0 || !has(config.ModeRead) {
		return fmt.Errorf("mode set %v must include %q", modes, config.ModeRead)
	}
	registerTasks(s, d)
	registerFindings(s, d)
	registerAssets(s, d)
	registerTraffic(s, d)
	registerRecords(s, d)
	registerDiscovery(s, d)
	registerResources(s, d)
	registerPrompts(s)
	if has(config.ModeControl) {
		registerControl(s, d)
	}
	if has(config.ModeConfig) {
		registerConfig(s, d)
	}
	if has(config.ModeTriage) {
		registerTriage(s, d)
	}
	if has(config.ModeConverse) {
		registerConverse(s, d)
	}
	if has(config.ModeAdmin) {
		registerAdmin(s, d)
	}
	// Destructive tools are gated by their own flag, not a mode, and each also
	// requires a matching confirm argument at call time (the second gate).
	if d.AllowDestructive {
		registerDestructive(s, d)
	}
	return nil
}

// readOnly is the annotation set for tools that only GET from Artex.
func readOnly(title string) *mcp.ToolAnnotations {
	f := false
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &f}
}

// writeTool is the annotation set for tools that change Artex state. They are
// never idempotent by default and are not read-only.
func writeTool(title string) *mcp.ToolAnnotations {
	f := false
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: false, OpenWorldHint: &f}
}

// destructiveTool annotates a tool that deletes or purges data: not read-only,
// and flagged destructive so capable clients warn before running it.
func destructiveTool(title string) *mcp.ToolAnnotations {
	f, tr := false, true
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: false, DestructiveHint: &tr, OpenWorldHint: &f}
}

// text wraps s as a successful tool result.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// jsonResult renders v as capped JSON text.
func (d *Deps) jsonResult(v any) (*mcp.CallToolResult, any, error) {
	return text(shape.JSON(v, d.MaxChars)), nil, nil
}

// nextStep is one machine-readable suggestion in a result's "_next" list: the
// tool to call next and the argument to call it with. Clients that compose
// tool calls in code (e.g. pi's Codemode) can branch on it; prose-only models
// read the sibling "_hint" string instead.
type nextStep struct {
	Tool string
	Arg  map[string]any
}

// hint attaches navigation guidance to a result map: a human-readable "_hint"
// (for models that only read prose) and a machine-readable "_next" list of
// {tool, arg} objects. A step with an empty tool, or whose argument carries an
// empty-string id, is dropped so no dangling call is ever suggested.
func hint(m map[string]any, prose string, steps ...nextStep) map[string]any {
	if prose != "" {
		m["_hint"] = prose
	}
	var arr []any
	for _, s := range steps {
		if s.Tool == "" || hasEmptyArg(s.Arg) {
			continue
		}
		arr = append(arr, map[string]any{"tool": s.Tool, "arg": s.Arg})
	}
	if len(arr) > 0 {
		m["_next"] = arr
	}
	return m
}

// hasEmptyArg reports whether any argument value is an empty string, so a step
// built from a missing id is not offered.
func hasEmptyArg(arg map[string]any) bool {
	for _, v := range arg {
		if s, ok := v.(string); ok && s == "" {
			return true
		}
	}
	return false
}

// firstID returns the id of the first element of m[key] (a list of objects) as
// a string, or "" when the list is empty or the id is missing.
func firstID(m map[string]any, key string) string {
	items, _ := m[key].([]any)
	if len(items) == 0 {
		return ""
	}
	first, _ := items[0].(map[string]any)
	return idString(first["id"])
}

// idString renders an id that may arrive as a string or a JSON number.
func idString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatInt(int64(t), 10)
	}
	return ""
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
