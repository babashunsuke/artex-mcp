package tools

import (
	"context"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listIntentsIn struct {
	Task string `json:"task,omitempty" jsonschema:"task id whose intents (exploration nodes) to list; empty means the currently active task"`
}

type getAgentIn struct {
	Key string `json:"key" jsonschema:"agent key, e.g. planner or worker (from list_agents)"`
}

type listDeliveriesIn struct {
	State     string `json:"state,omitempty" jsonschema:"filter by delivery state, e.g. sent / failed / pending"`
	EventKind string `json:"event_kind,omitempty" jsonschema:"filter by event kind"`
	ChannelID string `json:"channel_id,omitempty" jsonschema:"only deliveries of this notification channel id"`
	Page      int    `json:"page,omitempty" jsonschema:"page number starting at 1 (default 1)"`
	Size      int    `json:"size,omitempty" jsonschema:"deliveries per page (default 50, max 200)"`
}

// registerDiscovery adds the Phase 3a read-only coverage tools. They need no
// extra mode: like the rest of the read group they are always registered.
func registerDiscovery(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "list_intents",
		Description: "List a task's intents (the exploration-graph nodes the planner opened). " +
			"Use their ids with control_task / rerun_intent (control mode).",
		Annotations: readOnly("List intents"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listIntentsIn) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/exploration/intents", client.Query{}.Str("task", in.Task))
		if err != nil {
			return nil, nil, err
		}
		// The endpoint returns a bare array; wrap it so a hint can ride along.
		m := map[string]any{"intents": shape.Strings(v, 1000)}
		hint(m, "These are exploration-node ids, not finding ids. See a task's progress with get_task_coverage(id).")
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_traffic_hosts",
		Description: "List captured-traffic hosts with per-host request counts. Drill into exchanges with list_traffic / get_traffic_exchange.",
		Annotations: readOnly("List traffic hosts"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/traffic/hosts", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "Pick a host, then list its exchanges with list_traffic(host=...).")
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_agents",
		Description: "List the configured agents (planner, workers, main) with their keys. Inspect one with get_agent.",
		Annotations: readOnly("List agents"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/agents", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		// get_agent is keyed by the agent "key" field (planner, worker, …),
		// which is distinct from any numeric "id" the record may also carry.
		var key string
		if as := asSlice(m["agents"]); len(as) > 0 {
			if am, ok := as[0].(map[string]any); ok {
				key = idString(am["key"])
			}
		}
		hint(m, "Inspect one agent's configuration with get_agent(key).",
			nextStep{"get_agent", map[string]any{"key": key}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_agent",
		Description: "Get one agent's configuration (model binding, wrap-up and visibility settings).",
		Annotations: readOnly("Get agent"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getAgentIn) (*mcp.CallToolResult, any, error) {
		key, err := seg("key", in.Key)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/agents/"+key, client.Query{})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 2000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_notify_channels",
		Description: "List configured notification channels (email, webhook, Telegram, …). Secrets are returned masked by Artex.",
		Annotations: readOnly("List notify channels"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/notify/channels", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "See what was actually sent with list_notify_deliveries.")
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_notify_deliveries",
		Description: "List notification delivery attempts (newest first) with their state; filter by state, event_kind or channel_id.",
		Annotations: readOnly("List notify deliveries"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listDeliveriesIn) (*mcp.CallToolResult, any, error) {
		q := client.Query{}.Str("state", in.State).Str("event_kind", in.EventKind).Str("channel_id", in.ChannelID).
			IntAlways("page", max(in.Page, 1)).Int("page_size", clamp(in.Size, 50, 200))
		v, err := d.API.GetJSON(ctx, "/api/notify/deliveries", q)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 1000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "llm_pool_status",
		Description: "Show the LLM pool status: configured endpoints, health and in-flight load.",
		Annotations: readOnly("LLM pool status"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/llm/pool", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 1000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_llm_profiles",
		Description: "List the LLM profiles (model/provider presets) and which is active.",
		Annotations: readOnly("List LLM profiles"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/llm/profiles", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 1000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "llm_retry_policy",
		Description: "Show the LLM retry policy (attempts, backoff and which error classes are retried).",
		Annotations: readOnly("LLM retry policy"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/llm/retry-policy", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 1000))
	})
}
