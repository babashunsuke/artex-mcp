package tools

import (
	"context"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// taskListKeys are the TaskDTO fields kept in list_tasks.
var taskListKeys = []string{
	"id", "name", "description", "goal", "status", "paused", "queued",
	"category_name", "created_at", "completed_at", "last_activity_unix",
	"goals_total", "goals_met", "in_flight", "findings", "tokens",
	"active_llm_profile_id", "llm_failover_state",
}

type healthIn struct {
	Task string `json:"task,omitempty" jsonschema:"optional task id"`
}

type listTasksIn struct {
	Status string `json:"status,omitempty" jsonschema:"only tasks with this status: created, running, paused, done or failed"`
	Query  string `json:"q,omitempty" jsonschema:"case-insensitive keyword matched against name, description and goal"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum tasks to return (default 50, max 500)"`
}

type taskIDIn struct {
	ID string `json:"id" jsonschema:"task id (the id field from list_tasks)"`
}

type coverageIn struct {
	ID      string `json:"id" jsonschema:"task id"`
	AssetID string `json:"asset_id,omitempty" jsonschema:"optional asset id to narrow the coverage to one asset"`
}

type reportIn struct {
	Task string `json:"task,omitempty" jsonschema:"task id; empty means the currently active task"`
}

func registerTasks(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "health",
		Description: "Check that the Artex server is reachable and report its version.",
		Annotations: readOnly("Artex health"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in healthIn) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/health", client.Query{}.Str("task", in.Task))
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(v)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_tasks",
		Description: "List penetration-test tasks with status, goal progress, finding counts by severity and token usage. " +
			"Use get_task for one task's full record.",
		Annotations: readOnly("List tasks"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listTasksIn) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/tasks", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		all, _ := m["tasks"].([]any)
		limit := clamp(in.Limit, 50, 500)
		kw := strings.ToLower(strings.TrimSpace(in.Query))
		var out []any
		matched := 0
		for _, x := range all {
			t, ok := x.(map[string]any)
			if !ok {
				continue
			}
			if in.Status != "" && !strings.EqualFold(str(t["status"]), in.Status) {
				continue
			}
			if kw != "" && !strings.Contains(strings.ToLower(str(t["name"])+" "+str(t["description"])+" "+str(t["goal"])), kw) {
				continue
			}
			matched++
			if len(out) >= limit {
				continue
			}
			p := shape.Pick(t, taskListKeys...)
			shape.Field(p, "description", 300)
			shape.Field(p, "goal", 300)
			out = append(out, p)
		}
		res := map[string]any{
			"active_task_id": m["active"],
			"total":          len(all),
			"matched":        matched,
			"returned":       len(out),
			"tasks":          nonNil(out),
		}
		tid := firstID(res, "tasks")
		hint(res, "Drill into one with get_task(id). Its vulnerabilities: list_findings(task_id=<id>).",
			nextStep{"get_task", map[string]any{"id": tid}},
			nextStep{"list_findings", map[string]any{"task_id": tid}})
		return d.jsonResult(res)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_task",
		Description: "Get one task's full record: description, goal, status, timing, goal progress, findings by severity, LLM profiles and related tasks.",
		Annotations: readOnly("Get task"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in taskIDIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/tasks/"+id, client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		// GET /api/tasks/{id} returns the bare task row; Artex only computes the
		// aggregate metrics (findings by severity, token usage, goal progress) on
		// the list endpoint, so they come back as zeros here. Backfill them from
		// the list so get_task delivers what its description promises.
		mergeTaskMetrics(ctx, d, id, m)
		hint(m, "Vulnerabilities: list_findings(task_id=<id>). Timeline: list_activity(task=<id>). Commands run: list_commands(task=<id>).",
			nextStep{"list_findings", map[string]any{"task_id": id}},
			nextStep{"list_activity", map[string]any{"task": id}},
			nextStep{"list_commands", map[string]any{"task": id}})
		return d.jsonResult(shape.Strings(m, 4000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_task_coverage",
		Description: "Get a task's test coverage: how many assets of each type were explored versus discovered.",
		Annotations: readOnly("Task coverage"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in coverageIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/tasks/"+id+"/coverage", client.Query{}.Str("asset_id", in.AssetID))
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(shape.Strings(v, 1000))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_report",
		Description: "Get the Markdown report of a task: title, goal, asset counts and its findings.",
		Annotations: readOnly("Task report"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in reportIn) (*mcp.CallToolResult, any, error) {
		body, _, err := d.API.Get(ctx, "/api/report", client.Query{}.Str("task", in.Task))
		if err != nil {
			return nil, nil, err
		}
		return text(shape.Text(string(body), d.MaxChars)), nil, nil
	})
}

// taskMetricKeys are the aggregate fields that GET /api/tasks/{id} leaves at
// zero and that mergeTaskMetrics backfills from the list endpoint.
var taskMetricKeys = []string{
	"findings", "tokens", "goals_total", "goals_met", "in_flight", "last_activity_unix",
}

// mergeTaskMetrics overlays dst with the aggregate metrics the list endpoint
// computes for the task with the given id. Best-effort: on any error, or if the
// id is not in the list, dst is left unchanged.
func mergeTaskMetrics(ctx context.Context, d *Deps, id string, dst map[string]any) {
	v, err := d.API.GetJSON(ctx, "/api/tasks", client.Query{})
	if err != nil {
		return
	}
	all, _ := asMap(v)["tasks"].([]any)
	for _, x := range all {
		t, ok := x.(map[string]any)
		if !ok || str(t["id"]) != id {
			continue
		}
		for _, k := range taskMetricKeys {
			if val, ok := t[k]; ok {
				dst[k] = val
			}
		}
		return
	}
}

// str returns v as a string ("" for non-strings).
func str(v any) string {
	s, _ := v.(string)
	return s
}

// nonNil turns a nil slice into an empty one so it renders as [] not null.
func nonNil(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
