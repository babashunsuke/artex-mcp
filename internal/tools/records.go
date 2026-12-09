package tools

import (
	"context"
	"errors"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var errIDRequired = errors.New("id is required")

var errNoFields = errors.New("pass at least one field to change")

type listCommandsIn struct {
	Task        string `json:"task,omitempty" jsonschema:"only commands of this task id"`
	Query       string `json:"q,omitempty" jsonschema:"keyword matched against the command and its output"`
	Page        int    `json:"page,omitempty" jsonschema:"page number starting at 0 (default 0)"`
	Size        int    `json:"size,omitempty" jsonschema:"commands per page (default 20, max 100)"`
	OutputChars int    `json:"output_chars,omitempty" jsonschema:"cap on each command's output (default 500, max 20000)"`
}

type listActivityIn struct {
	Task    string `json:"task,omitempty" jsonschema:"task id; empty means the currently active task"`
	Session string `json:"session,omitempty" jsonschema:"main (default, current main-agent segment), main:<n>, plan (the planner) or intent:<id> (one worker)"`
	Before  string `json:"before,omitempty" jsonschema:"cursor: return events older than this seq (use earliest_cursor from the previous page)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"events to return (default 50, max 200)"`
}

type listLLMRecordsIn struct {
	Task    string `json:"task,omitempty" jsonschema:"only calls of this task id"`
	Model   string `json:"model,omitempty" jsonschema:"only calls to this model"`
	Session string `json:"session,omitempty" jsonschema:"only calls of this session id"`
	Page    int    `json:"page,omitempty" jsonschema:"page number starting at 0 (default 0)"`
	Size    int    `json:"size,omitempty" jsonschema:"records per page (default 20, max 100)"`
}

type llmRecordIn struct {
	ID string `json:"id" jsonschema:"LLM call record id (the id field from list_llm_records)"`
}

// emptyItems reports whether an activity history page has no events.
func emptyItems(m map[string]any) bool {
	items, _ := m["items"].([]any)
	return len(items) == 0
}

func registerRecords(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_commands",
		Description: "List tool commands the agents executed (scanner and shell invocations) with their output, newest first.",
		Annotations: readOnly("List commands"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listCommandsIn) (*mcp.CallToolResult, any, error) {
		q := client.Query{}.Str("task", in.Task).Str("q", in.Query).
			IntAlways("page", max(in.Page, 0)).Int("size", clamp(in.Size, 20, 100))
		v, err := d.API.GetJSON(ctx, "/api/commands", q)
		if err != nil {
			return nil, nil, err
		}
		limit := clamp(in.OutputChars, 500, 20000)
		m := asMap(v)
		m["commands"] = shape.Maps(m["commands"], func(c map[string]any) map[string]any {
			shape.Field(c, "command", 2000)
			shape.Field(c, "output", limit)
			return c
		})
		hint(m, "Output is capped; raise output_chars, filter with q, or scope with task to see more.")
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_activity",
		Description: "List a task's activity timeline (agent messages, tool calls and results) for one session, newest page first; page back with before. " +
			"The default 'main' segment is empty for autonomous planner-driven tasks; when no session is given and 'main' is empty, this falls back to 'plan'.",
		Annotations: readOnly("List activity"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listActivityIn) (*mcp.CallToolResult, any, error) {
		limit := clamp(in.Limit, 50, 200)
		sess := in.Session
		if sess == "" {
			sess = "main"
		}
		v, err := d.API.GetJSON(ctx, "/api/exploration/activity/history",
			client.Query{}.Str("task", in.Task).Str("session", sess).Str("before", in.Before).Int("limit", limit))
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		// Autonomous tasks run under the planner and worker sessions, leaving the
		// default "main" segment empty. When the caller did not choose a session
		// and the first page of "main" is empty, fall back to the planner so the
		// tool returns something useful instead of a bare empty list.
		if in.Session == "" && in.Before == "" && emptyItems(m) {
			alt, altErr := d.API.GetJSON(ctx, "/api/exploration/activity/history",
				client.Query{}.Str("task", in.Task).Str("session", "plan").Int("limit", limit))
			if altErr == nil && !emptyItems(asMap(alt)) {
				m = asMap(alt)
				sess = "plan"
				m["note"] = "session 'main' was empty; showing 'plan' (the planner). Pass session (plan, main:<n>, intent:<id>) to choose one."
			}
		}
		m["session"] = sess
		return d.jsonResult(shape.Strings(m, 500))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_llm_records",
		Description: "List LLM calls the agents made (model, tokens, latency, status). Prompts and responses are omitted; use get_llm_record.",
		Annotations: readOnly("List LLM records"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listLLMRecordsIn) (*mcp.CallToolResult, any, error) {
		q := client.Query{}.Str("task", in.Task).Str("model", in.Model).Str("session", in.Session).
			IntAlways("page", max(in.Page, 0)).Int("size", clamp(in.Size, 20, 100))
		v, err := d.API.GetJSON(ctx, "/api/llm/records", q)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		m["records"] = shape.Maps(m["records"], func(r map[string]any) map[string]any {
			r = shape.Omit(r, "request_body", "response_body", "raw_request", "raw_response")
			shape.Field(r, "error", 500)
			return r
		})
		rid := firstID(m, "records")
		hint(m, "Read one call's full request and response with get_llm_record(id).",
			nextStep{"get_llm_record", map[string]any{"id": rid}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_llm_record",
		Description: "Get one LLM call in full, including the request and response bodies (long strings are truncated).",
		Annotations: readOnly("Get LLM record"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in llmRecordIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/llm/records/"+id, client.Query{})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 8000))
	})
}
