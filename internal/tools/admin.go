package tools

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type idOnlyIn struct {
	ID string `json:"id" jsonschema:"the target id"`
}

type setActiveProfileIn struct {
	ID int64 `json:"id" jsonschema:"LLM profile id to activate (from list_llm_profiles)"`
}

type testLLMIn struct {
	ProfileID int64  `json:"profile_id" jsonschema:"stored LLM profile id to test (from list_llm_profiles); its saved API key is reused"`
	Model     string `json:"model,omitempty" jsonschema:"optional model override for the test call"`
}

type setTaskLLMIn struct {
	Task          string  `json:"task" jsonschema:"task id to bind"`
	ProfileIDs    []int64 `json:"profile_ids" jsonschema:"LLM profile ids available to the task (from list_llm_profiles)"`
	ActiveProfile int64   `json:"active_profile_id,omitempty" jsonschema:"which of profile_ids is active; 0 leaves Artex's default choice"`
}

type addNotifyChannelIn struct {
	Name       string         `json:"name" jsonschema:"display name for the channel"`
	Kind       string         `json:"kind" jsonschema:"channel kind: email, webhook, telegram, dingtalk, feishu or wecom"`
	Config     map[string]any `json:"config" jsonschema:"kind-specific settings (e.g. webhook url, SMTP host, bot token). Secrets are stored and returned masked"`
	Enabled    *bool          `json:"enabled,omitempty" jsonschema:"whether the channel is active (default true)"`
	Mode       string         `json:"mode,omitempty" jsonschema:"delivery mode; leave empty for the default"`
	RatePerMin int            `json:"rate_per_min,omitempty" jsonschema:"max notifications per minute; 0 uses the kind default"`
}

type updateNotifyChannelIn struct {
	ID         string         `json:"id" jsonschema:"channel id to update (from list_notify_channels)"`
	Name       string         `json:"name,omitempty" jsonschema:"new name"`
	Config     map[string]any `json:"config,omitempty" jsonschema:"replacement kind-specific settings"`
	Enabled    *bool          `json:"enabled,omitempty" jsonschema:"enable or disable the channel"`
	Mode       string         `json:"mode,omitempty" jsonschema:"new delivery mode"`
	RatePerMin int            `json:"rate_per_min,omitempty" jsonschema:"new per-minute rate"`
}

type addLLMProfileIn struct {
	Name           string `json:"name" jsonschema:"profile name"`
	BaseURL        string `json:"base_url" jsonschema:"OpenAI-compatible base URL, e.g. http://host:8080/v1"`
	Model          string `json:"model" jsonschema:"model id to request"`
	APIKey         string `json:"api_key,omitempty" jsonschema:"API key for the endpoint; stored and returned masked"`
	ContextWindowK int    `json:"context_window_k,omitempty" jsonschema:"context window in thousands of tokens; 0 leaves the default"`
	Streaming      *bool  `json:"streaming,omitempty" jsonschema:"whether to stream responses (default true)"`
}

type addCustomToolIn struct {
	Key         string         `json:"key" jsonschema:"tool key: starts with a lowercase letter, then lowercase letters, digits or underscores"`
	Description string         `json:"description" jsonschema:"what the tool does (shown to the agent)"`
	Kind        string         `json:"kind" jsonschema:"command, script, http or shell"`
	Schema      map[string]any `json:"schema,omitempty" jsonschema:"JSON Schema of the tool's parameters (required for http tools)"`
	Exec        map[string]any `json:"exec" jsonschema:"kind-specific execution spec (e.g. command line, script body, or http request)"`
	Agents      []string       `json:"agents,omitempty" jsonschema:"agent keys that may use the tool; empty means all"`
	Enabled     *bool          `json:"enabled,omitempty" jsonschema:"whether the tool is active (default true)"`
	Deferred    bool           `json:"deferred,omitempty" jsonschema:"register the tool as deferred (loaded on demand)"`
}

func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// registerAdmin adds the Phase 3c admin tools (admin mode): operational backend
// actions, plus the secret-bearing creators for notify channels, LLM profiles
// and custom tools. Secrets are accepted in plaintext on input and are stored
// and returned masked by Artex, mirroring set_setting.
func registerAdmin(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "test_notify_channel",
		Description: "Send a test notification through an existing channel to verify it works.",
		Annotations: writeTool("Test notify channel"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in idOnlyIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/notify/channels/"+id+"/test", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "retry_delivery",
		Description: "Retry a failed notification delivery (find ids with list_notify_deliveries).",
		Annotations: writeTool("Retry delivery"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in idOnlyIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/notify/deliveries/"+id+"/retry", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_active_llm_profile",
		Description: "Make an existing LLM profile the active one. List profiles with list_llm_profiles.",
		Annotations: writeTool("Set active LLM profile"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setActiveProfileIn) (*mcp.CallToolResult, any, error) {
		if in.ID == 0 {
			return nil, nil, errIDRequired
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/llm/profiles/active", map[string]any{"id": in.ID})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "Confirm the active profile with list_llm_profiles.")
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "test_llm",
		Description: "Test connectivity to a stored LLM profile (its saved API key is reused; no secret is passed).",
		Annotations: writeTool("Test LLM"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in testLLMIn) (*mcp.CallToolResult, any, error) {
		if in.ProfileID == 0 {
			return nil, nil, errIDRequired
		}
		body := map[string]any{"profile_id": in.ProfileID}
		if in.Model != "" {
			body["model"] = in.Model
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/llm/test", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_task_llm",
		Description: "Bind a task to one or more existing LLM profiles and optionally pick the active one.",
		Annotations: writeTool("Set task LLM"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setTaskLLMIn) (*mcp.CallToolResult, any, error) {
		task, err := seg("task", in.Task)
		if err != nil {
			return nil, nil, err
		}
		if len(in.ProfileIDs) == 0 {
			return nil, nil, errIDRequired
		}
		body := map[string]any{"llm_profile_ids": in.ProfileIDs}
		if in.ActiveProfile != 0 {
			body["active_llm_profile_id"] = in.ActiveProfile
		}
		v, err := d.API.SendJSON(ctx, http.MethodPut, "/api/tasks/"+task+"/llm", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "add_notify_channel",
		Description: "Create a notification channel. Secrets in config (tokens, passwords) are stored and " +
			"returned masked. Verify it afterward with test_notify_channel.",
		Annotations: writeTool("Add notify channel"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addNotifyChannelIn) (*mcp.CallToolResult, any, error) {
		name, err := seg("name", in.Name)
		if err != nil {
			return nil, nil, err
		}
		kind, err := seg("kind", in.Kind)
		if err != nil {
			return nil, nil, err
		}
		body := map[string]any{"name": name, "kind": kind, "enabled": boolOr(in.Enabled, true)}
		if in.Config != nil {
			body["config"] = in.Config
		}
		if in.Mode != "" {
			body["mode"] = in.Mode
		}
		if in.RatePerMin != 0 {
			body["rate_per_min"] = in.RatePerMin
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/notify/channels", body)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		id := idString(m["id"])
		hint(m, "Send a test notification with test_notify_channel(id).",
			nextStep{"test_notify_channel", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_notify_channel",
		Description: "Update an existing notification channel. Only the fields you pass change; secrets stay masked.",
		Annotations: writeTool("Update notify channel"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateNotifyChannelIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		body := map[string]any{}
		if in.Name != "" {
			body["name"] = in.Name
		}
		if in.Config != nil {
			body["config"] = in.Config
		}
		if in.Enabled != nil {
			body["enabled"] = *in.Enabled
		}
		if in.Mode != "" {
			body["mode"] = in.Mode
		}
		if in.RatePerMin != 0 {
			body["rate_per_min"] = in.RatePerMin
		}
		if len(body) == 0 {
			return nil, nil, errNoFields
		}
		v, err := d.API.SendJSON(ctx, http.MethodPatch, "/api/notify/channels/"+id, body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "add_llm_profile",
		Description: "Create an OpenAI-compatible LLM profile. The api_key is stored and never returned in full. " +
			"Activate it with set_active_llm_profile or bind it to a task with set_task_llm.",
		Annotations: writeTool("Add LLM profile"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addLLMProfileIn) (*mcp.CallToolResult, any, error) {
		name, err := seg("name", in.Name)
		if err != nil {
			return nil, nil, err
		}
		base, err := seg("base_url", in.BaseURL)
		if err != nil {
			return nil, nil, err
		}
		model, err := seg("model", in.Model)
		if err != nil {
			return nil, nil, err
		}
		// Artex stores OpenAI-compatible profiles; it normalizes max_tokens_field
		// itself, so we only send format and leave that field to the server.
		body := map[string]any{
			"name": name, "base_url": base, "model": model, "format": "openai",
		}
		if in.APIKey != "" {
			body["api_key"] = in.APIKey
		}
		if in.ContextWindowK != 0 {
			body["context_window_k"] = in.ContextWindowK
		}
		if in.Streaming != nil {
			body["streaming"] = *in.Streaming
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/llm/profiles", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_custom_tool",
		Description: "Register a custom tool (command/script/http/shell) that Artex's agents can call.",
		Annotations: writeTool("Add custom tool"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addCustomToolIn) (*mcp.CallToolResult, any, error) {
		key, err := seg("key", in.Key)
		if err != nil {
			return nil, nil, err
		}
		kind, err := seg("kind", in.Kind)
		if err != nil {
			return nil, nil, err
		}
		if in.Exec == nil {
			return nil, nil, errNoFields
		}
		body := map[string]any{
			"key": key, "kind": kind, "description": in.Description,
			"exec": in.Exec, "enabled": boolOr(in.Enabled, true), "deferred": in.Deferred,
		}
		if in.Schema != nil {
			body["schema"] = in.Schema
		}
		if len(in.Agents) > 0 {
			body["agents"] = in.Agents
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tools/custom", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})
}
