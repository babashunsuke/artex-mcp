package tools

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type createTaskIn struct {
	Description     string `json:"description" jsonschema:"what to test, in free text; becomes the task description"`
	Goal            string `json:"goal" jsonschema:"the objective; include verifying and reporting findings, not only detecting, so the planner files findings"`
	Name            string `json:"name,omitempty" jsonschema:"optional short task name"`
	SeedFirstIntent bool   `json:"seed_first_intent,omitempty" jsonschema:"dispatch one seed intent immediately instead of waiting for the first planner round"`
	DryRun          bool   `json:"dry_run,omitempty" jsonschema:"when true, do not create anything; return the exact payload that would be POSTed"`
}

type controlTaskIn struct {
	ID     string `json:"id" jsonschema:"task id (the id field from list_tasks)"`
	Action string `json:"action" jsonschema:"pause or resume"`
}

type setActiveIn struct {
	ID string `json:"id" jsonschema:"task id to make the active task"`
}

type addGoalIn struct {
	ID        string `json:"id" jsonschema:"task id"`
	Text      string `json:"text" jsonschema:"the goal to add; a finished task revives to pursue it"`
	VulnClass string `json:"vulnclass,omitempty" jsonschema:"optional vulnerability class, e.g. sqli"`
}

type addConstraintIn struct {
	ID   string `json:"id" jsonschema:"task id"`
	Text string `json:"text" jsonschema:"the constraint to add, e.g. do not touch host X"`
	Kind string `json:"kind,omitempty" jsonschema:"optional constraint kind"`
}

type rerunIntentIn struct {
	ID       string `json:"id" jsonschema:"task id"`
	IntentID string `json:"intent_id" jsonschema:"the intent (worker) id to reopen and rerun"`
}

type taskRefIn struct {
	ID string `json:"id" jsonschema:"task id"`
}

type workerMessageIn struct {
	ID       string `json:"id" jsonschema:"task id"`
	IntentID string `json:"intent_id" jsonschema:"the intent (worker) id to message"`
	Message  string `json:"message" jsonschema:"the instruction to inject into the running worker"`
}

func registerControl(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "create_task",
		Description: "Create and launch a new penetration-test task. NOT read-only: it starts autonomous agents. " +
			"Call once with dry_run:true first to review the payload, then again with dry_run:false to create it.",
		Annotations: writeTool("Create task"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createTaskIn) (*mcp.CallToolResult, any, error) {
		desc := strings.TrimSpace(in.Description)
		goal := strings.TrimSpace(in.Goal)
		if desc == "" || goal == "" {
			return nil, nil, errors.New("both description and goal are required")
		}
		payload := map[string]any{"description": desc, "goal": goal}
		if n := strings.TrimSpace(in.Name); n != "" {
			payload["name"] = n
		}
		if in.SeedFirstIntent {
			payload["seed_first_intent"] = true
		}
		if in.DryRun {
			return d.jsonResult(map[string]any{
				"dry_run": true,
				"method":  "POST",
				"path":    "/api/tasks",
				"payload": payload,
				"_hint":   "This is a preview; nothing was created. Call create_task again with dry_run:false to create it.",
			})
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks", payload)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "Watch it with get_task(id) and list_activity(task=id); steer it with add_goal or control_task.",
			nextStep{"get_task", map[string]any{"id": idString(m["id"])}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "control_task",
		Description: "Pause or resume a task's autonomous execution. NOT read-only.",
		Annotations: writeTool("Control task"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in controlTaskIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		action := strings.TrimSpace(in.Action)
		if action != "pause" && action != "resume" {
			return nil, nil, errors.New(`action must be "pause" or "resume"`)
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/control", map[string]any{"action": action})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_active_task",
		Description: "Make a task the active task (and start its engine). NOT read-only.",
		Annotations: writeTool("Set active task"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setActiveIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/active", map[string]any{"id": id})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "add_goal",
		Description: "Add a goal to a task, steering what it pursues; a finished task revives to work on it. NOT read-only.",
		Annotations: writeTool("Add goal"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addGoalIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			return nil, nil, errors.New("text is required")
		}
		body := map[string]any{"text": text}
		if vc := strings.TrimSpace(in.VulnClass); vc != "" {
			body["vulnclass"] = vc
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/goals", body)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "Follow progress with get_task(id).", nextStep{"get_task", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_constraint",
		Description: "Add a constraint to a task, bounding what it may do (e.g. keep off a host). NOT read-only.",
		Annotations: writeTool("Add constraint"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addConstraintIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			return nil, nil, errors.New("text is required")
		}
		body := map[string]any{"text": text}
		if k := strings.TrimSpace(in.Kind); k != "" {
			body["kind"] = k
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/constraints", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "rerun_intent",
		Description: "Reopen and rerun one intent (worker) that is blocked, exhausted or stopped. NOT read-only.",
		Annotations: writeTool("Rerun intent"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in rerunIntentIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		iid, err := seg("intent_id", in.IntentID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/intents/"+iid+"/rerun", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "rerun_blocked",
		Description: "Reopen every blocked intent of a task at once (useful when the planner suppressed finding reports). NOT read-only.",
		Annotations: writeTool("Rerun blocked intents"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in taskRefIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/intents/rerun-blocked", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "send_worker_message",
		Description: "Inject an instruction into a running worker (intent). NOT read-only.",
		Annotations: writeTool("Send worker message"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in workerMessageIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		iid, err := seg("intent_id", in.IntentID)
		if err != nil {
			return nil, nil, err
		}
		msg := strings.TrimSpace(in.Message)
		if msg == "" {
			return nil, nil, errors.New("message is required")
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/tasks/"+id+"/intents/"+iid+"/messages", map[string]any{"message": msg})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})
}
