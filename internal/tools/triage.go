package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// findingStatuses are the status values Artex accepts on a finding.
var findingStatuses = map[string]bool{
	"pending": true, "in_progress": true, "confirmed": true, "resolved": true,
	"fixed": true, "false_positive": true, "ignored": true, "duplicate": true,
	"risk_accepted": true,
}

// findingSeverities are the severity values Artex accepts on a finding.
var findingSeverities = map[string]bool{"critical": true, "high": true, "medium": true, "low": true}

type updateFindingIn struct {
	ID        string `json:"id" jsonschema:"finding record id, the id field from list_findings"`
	Status    string `json:"status,omitempty" jsonschema:"new status: pending, in_progress, confirmed, resolved, fixed, false_positive, ignored, duplicate or risk_accepted"`
	Severity  string `json:"severity,omitempty" jsonschema:"new severity: critical, high, medium or low"`
	Name      string `json:"name,omitempty" jsonschema:"new finding name"`
	VulnClass string `json:"vulnclass,omitempty" jsonschema:"new vulnerability class"`
}

type retestIn struct {
	ID    string `json:"id" jsonschema:"finding record id to retest"`
	Notes string `json:"notes,omitempty" jsonschema:"optional notes for the retest run"`
}

type deepenIn struct {
	ID          string `json:"id" jsonschema:"finding record id to investigate further"`
	Description string `json:"description" jsonschema:"what additional investigation to carry out"`
}

func registerTriage(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "update_finding",
		Description: "Change a finding's status, severity, name or vulnclass. NOT read-only. " +
			"Pass at least one field; status is the usual triage action (e.g. confirmed, false_positive, risk_accepted).",
		Annotations: writeTool("Update finding"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateFindingIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		body := map[string]any{}
		if st := strings.TrimSpace(in.Status); st != "" {
			if !findingStatuses[st] {
				return nil, nil, fmt.Errorf("status %q is not valid", st)
			}
			body["status"] = st
		}
		if sv := strings.TrimSpace(in.Severity); sv != "" {
			if !findingSeverities[sv] {
				return nil, nil, fmt.Errorf("severity %q is not valid", sv)
			}
			body["severity"] = sv
		}
		if n := strings.TrimSpace(in.Name); n != "" {
			body["name"] = n
		}
		if vc := strings.TrimSpace(in.VulnClass); vc != "" {
			body["vulnclass"] = vc
		}
		if len(body) == 0 {
			return nil, nil, errors.New("provide at least one of status, severity, name or vulnclass")
		}
		v, err := d.API.SendJSON(ctx, http.MethodPatch, "/api/exploration/findings/"+id, body)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		m["_applied"] = body
		hint(m, "Review the updated finding with get_finding(id).", nextStep{"get_finding", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "request_finding_retest",
		Description: "Start a retest run for a finding, to check whether it still reproduces. NOT read-only.",
		Annotations: writeTool("Request finding retest"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in retestIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		body := map[string]any{}
		if n := strings.TrimSpace(in.Notes); n != "" {
			body["notes"] = n
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/exploration/findings/"+id+"/retests", body)
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deepen_finding",
		Description: "Launch further investigation of a finding along the given direction. NOT read-only.",
		Annotations: writeTool("Deepen finding"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deepenIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		desc := strings.TrimSpace(in.Description)
		if desc == "" {
			return nil, nil, errors.New("description is required")
		}
		v, err := d.API.SendJSON(ctx, http.MethodPost, "/api/exploration/findings/"+id+"/deepen", map[string]any{"description": desc})
		if err != nil {
			return nil, nil, err
		}
		return d.jsonResult(asMap(v))
	})
}
