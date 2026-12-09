package tools

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// purgeAllPhrase is the exact confirm value delete_all_traffic requires, since
// it has no id to echo back.
const purgeAllPhrase = "DELETE ALL TRAFFIC"

type deleteByIDIn struct {
	ID      string `json:"id" jsonschema:"the id of the item to delete"`
	Confirm string `json:"confirm" jsonschema:"must exactly equal id; a safety echo so a delete is never accidental"`
}

type deleteLLMRecordsIn struct {
	Task    string `json:"task" jsonschema:"task id whose LLM records to purge"`
	Confirm string `json:"confirm" jsonschema:"must exactly equal task"`
}

type purgeAllIn struct {
	Confirm string `json:"confirm" jsonschema:"must be the exact phrase: DELETE ALL TRAFFIC"`
}

// confirmMatch is the second destructive gate: the confirm argument must equal
// the target exactly.
func confirmMatch(target, confirm string) error {
	if strings.TrimSpace(confirm) != target {
		return fmt.Errorf("confirm must exactly equal %q to proceed; got %q", target, strings.TrimSpace(confirm))
	}
	return nil
}

func registerDestructive(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "delete_task",
		Description: "Permanently delete a task and its data. DESTRUCTIVE and irreversible. " +
			"Requires confirm == the task id.",
		Annotations: destructiveTool("Delete task"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deleteByIDIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		if err := confirmMatch(id, in.Confirm); err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodDelete, "/api/tasks/"+id, nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "delete_finding",
		Description: "Permanently delete one finding. DESTRUCTIVE and irreversible. " +
			"Requires confirm == the finding id. Prefer update_finding (e.g. status false_positive) over deleting.",
		Annotations: destructiveTool("Delete finding"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deleteByIDIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		if err := confirmMatch(id, in.Confirm); err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodDelete, "/api/exploration/findings/"+id, nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "delete_llm_records",
		Description: "Purge all recorded LLM calls of one task. DESTRUCTIVE and irreversible. " +
			"Requires confirm == the task id.",
		Annotations: destructiveTool("Delete LLM records"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deleteLLMRecordsIn) (*mcp.CallToolResult, any, error) {
		task, err := seg("task", in.Task)
		if err != nil {
			return nil, nil, err
		}
		if err := confirmMatch(task, in.Confirm); err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSONQuery(ctx, http.MethodDelete, "/api/llm/records", client.Query{}.Str("task", task), nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "delete_all_traffic",
		Description: "Purge ALL captured HTTP traffic across every task. DESTRUCTIVE and irreversible. " +
			"Requires confirm to be the exact phrase: DELETE ALL TRAFFIC.",
		Annotations: destructiveTool("Delete all traffic"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in purgeAllIn) (*mcp.CallToolResult, any, error) {
		if err := confirmMatch(purgeAllPhrase, in.Confirm); err != nil {
			return nil, nil, err
		}
		v, err := d.API.SendJSON(ctx, http.MethodDelete, "/api/traffic/all", nil)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})
}
