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

// registerAdmin adds the Phase 3c admin tools (admin mode): operational
// backend actions that introduce no new secrets. Creating secret-bearing
// objects (notify channels, LLM profiles, custom tools) is intentionally not
// here; those pass credentials through the client and need explicit sign-off.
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
}
