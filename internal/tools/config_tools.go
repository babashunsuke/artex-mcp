package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// settingKind is how a setting's string value is coerced before it is sent.
type settingKind int

const (
	kindBool settingKind = iota
	kindPosInt
)

// allowedSettings is the curated allowlist set_setting may change. Secrets
// (API keys), egress proxies and the Python interpreter path are deliberately
// excluded: they are credential- or SSRF- or command-execution-sensitive.
var allowedSettings = map[string]settingKind{
	"traffic_capture":            kindBool,
	"agent_traffic_binding":      kindBool,
	"llm_record":                 kindBool,
	"web_search_enabled":         kindBool,
	"task_concurrency_enabled":   kindBool,
	"llm_pool_enabled":           kindBool,
	"constraints_inject_planner": kindBool,
	"constraints_inject_worker":  kindBool,
	"noa_compaction":             kindBool,
	"notify_enabled":             kindBool,
	"workers":                    kindPosInt,
	"task_concurrency_limit":     kindPosInt,
}

// allowedSettingKeys is the sorted allowlist, for messages and the schema.
func allowedSettingKeys() []string {
	keys := make([]string, 0, len(allowedSettings))
	for k := range allowedSettings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

type setSettingIn struct {
	Key   string `json:"key" jsonschema:"the setting to change; one of the allowlisted keys"`
	Value string `json:"value" jsonschema:"the new value; for a boolean setting use true/false, for a count a positive integer"`
}

type agentVisibilityIn struct {
	Agent string   `json:"agent" jsonschema:"agent key, e.g. worker, planner, pentest, retester or auto"`
	MCP   []int64  `json:"mcp,omitempty" jsonschema:"MCP server ids visible to this agent; replaces the MCP set. Omit to leave MCP unchanged"`
	Skill []string `json:"skill,omitempty" jsonschema:"skill names visible to this agent; replaces the skill set. Omit to leave skills unchanged"`
}

func registerConfig(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "set_setting",
		Description: "Change one Artex server setting from a safe allowlist. NOT read-only. Allowed keys: " +
			strings.Join(allowedSettingKeys(), ", ") +
			". Boolean keys take true/false; count keys take a positive integer. " +
			"Secrets, proxies and the Python interpreter path are not changeable here.",
		Annotations: writeTool("Set setting"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setSettingIn) (*mcp.CallToolResult, any, error) {
		key := strings.TrimSpace(in.Key)
		kind, ok := allowedSettings[key]
		if !ok {
			return nil, nil, fmt.Errorf("key %q is not settable here; allowed: %s", key, strings.Join(allowedSettingKeys(), ", "))
		}
		val, err := coerceSetting(kind, in.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("value for %q: %w", key, err)
		}
		v, err := d.API.SendJSON(ctx, http.MethodPut, "/api/settings", map[string]any{key: val})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		m["_applied"] = map[string]any{key: val}
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "set_agent_mcp_visibility",
		Description: "Set which MCP servers and/or skills an agent can see. NOT read-only. " +
			"Only the dimension you pass is replaced; the other is read first and preserved.",
		Annotations: writeTool("Set agent visibility"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in agentVisibilityIn) (*mcp.CallToolResult, any, error) {
		key, err := seg("agent", in.Agent)
		if err != nil {
			return nil, nil, err
		}
		if in.MCP == nil && in.Skill == nil {
			return nil, nil, errors.New("pass mcp and/or skill to change; both omitted changes nothing")
		}
		// Read current visibility so an omitted dimension is preserved, not cleared.
		cur, err := d.API.GetJSON(ctx, "/api/agents/"+key+"/visibility", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		cm := asMap(cur)
		body := map[string]any{"mcp": nonNil(asSlice(cm["mcp"])), "skill": nonNil(asSlice(cm["skill"]))}
		if in.MCP != nil {
			ids := make([]any, 0, len(in.MCP))
			for _, id := range in.MCP {
				ids = append(ids, id)
			}
			body["mcp"] = ids
		}
		if in.Skill != nil {
			names := make([]any, 0, len(in.Skill))
			for _, n := range in.Skill {
				names = append(names, n)
			}
			body["skill"] = names
		}
		v, err := d.API.SendJSON(ctx, http.MethodPut, "/api/agents/"+key+"/visibility", body)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		m["_applied"] = body
		return d.jsonResult(m)
	})
}

// coerceSetting turns a string value into the typed value its setting expects.
func coerceSetting(kind settingKind, raw string) (any, error) {
	s := strings.TrimSpace(raw)
	switch kind {
	case kindBool:
		switch strings.ToLower(s) {
		case "true", "1", "on", "yes":
			return true, nil
		case "false", "0", "off", "no":
			return false, nil
		}
		return nil, fmt.Errorf("must be true or false, got %q", raw)
	case kindPosInt:
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("must be a positive integer, got %q", raw)
		}
		return n, nil
	}
	return nil, errors.New("unknown setting kind")
}

// asSlice returns v as a []any, or an empty slice.
func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}
