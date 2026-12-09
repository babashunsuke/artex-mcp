package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// findingListKeys are the FindingDTO fields kept in list_findings; evidence,
// report and traffic bindings are left for get_finding.
var findingListKeys = []string{
	"id", "name", "vulnclass", "severity", "status", "summary",
	"task_id", "task_description", "assets", "traffic_count", "report_stale", "ts",
}

// findingFilter mirrors the filter parameters Artex's findings endpoints share.
type findingFilter struct {
	Severity   string `json:"severity,omitempty" jsonschema:"one of: critical, high, medium or low"`
	Status     string `json:"status,omitempty" jsonschema:"pending, in_progress, confirmed, resolved, fixed, false_positive, ignored, duplicate or risk_accepted"`
	VulnClass  string `json:"vulnclass,omitempty" jsonschema:"vulnerability class, e.g. sqli or xss"`
	TaskID     string `json:"task_id,omitempty" jsonschema:"only findings of this task id (e.g. 2)"`
	Query      string `json:"q,omitempty" jsonschema:"keyword matched against name, type, summary, evidence and report"`
	Sort       string `json:"sort,omitempty" jsonschema:"severity or time"`
	AssetScope string `json:"asset_scope,omitempty" jsonschema:"asset tree node key (a:<id>, c:<id>, r:<domain> or __none__)"`
}

func (f findingFilter) query() client.Query {
	return client.Query{}.
		Str("severity", f.Severity).Str("status", f.Status).Str("vulnclass", f.VulnClass).
		Str("task_id", f.TaskID).Str("q", f.Query).Str("sort", f.Sort).Str("asset_scope", f.AssetScope)
}

type listFindingsIn struct {
	findingFilter
	Page  int `json:"page,omitempty" jsonschema:"page number starting at 1 (default 1)"`
	Limit int `json:"limit,omitempty" jsonschema:"findings per page (default 20, max 200)"`
}

type getFindingIn struct {
	ID          string `json:"id" jsonschema:"finding record id, the id field from list_findings (e.g. 2); not the node ids inside get_finding_lineage"`
	ContextTask string `json:"context_task,omitempty" jsonschema:"optional task id; reports whether the finding is inherited in that task"`
}

type findingIDIn struct {
	ID string `json:"id" jsonschema:"finding record id, the id field from list_findings (e.g. 2)"`
}

type exportIn struct {
	findingFilter
	Scope      string `json:"scope,omitempty" jsonschema:"all (default), filtered (use the filter fields) or selected (use ids)"`
	Format     string `json:"format,omitempty" jsonschema:"json (default), csv or md-single"`
	IDs        string `json:"ids,omitempty" jsonschema:"comma-separated finding ids, required when scope is selected"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"absolute path of a new local file to write the export to instead of returning it; an existing file is never overwritten"`
}

func registerFindings(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "list_findings",
		Description: "List vulnerabilities (findings) across all tasks, newest or most severe first, with filters and pagination. " +
			"Evidence and the full report are omitted; use get_finding for those.",
		Annotations: readOnly("List findings"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listFindingsIn) (*mcp.CallToolResult, any, error) {
		q := in.query().Int("page", clamp(in.Page, 1, 1<<30)).Int("limit", clamp(in.Limit, 20, 200))
		v, err := d.API.GetJSON(ctx, "/api/exploration/findings", q)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		m["items"] = shape.Maps(m["items"], func(f map[string]any) map[string]any {
			p := shape.Pick(f, findingListKeys...)
			shape.Field(p, "summary", 300)
			shape.Field(p, "task_description", 150)
			return p
		})
		fid := firstID(m, "items")
		hint(m, "Open one with get_finding(id) for the full report and PoC; trace how it was found with get_finding_lineage(id).",
			nextStep{"get_finding", map[string]any{"id": fid}},
			nextStep{"get_finding_lineage", map[string]any{"id": fid}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_finding",
		Description: "Get one finding in full: summary, evidence, Markdown report, affected assets and bound HTTP traffic.",
		Annotations: readOnly("Get finding"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getFindingIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/exploration/findings/"+id, client.Query{}.Str("context_task", in.ContextTask))
		if err != nil {
			return nil, nil, err
		}
		m := asMap(shape.Strings(v, 8000))
		hint(m, "How it was reached: get_finding_lineage(id). Bound HTTP exchanges are counted in traffic_count; browse captured traffic with list_traffic.",
			nextStep{"get_finding_lineage", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_finding_lineage",
		Description: "Get how a finding was reached: the chain of exploration nodes (intents) and edges that led to it.",
		Annotations: readOnly("Finding lineage"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in findingIDIn) (*mcp.CallToolResult, any, error) {
		id, err := seg("id", in.ID)
		if err != nil {
			return nil, nil, err
		}
		v, err := d.API.GetJSON(ctx, "/api/exploration/findings/"+id+"/lineage", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(shape.Strings(v, 1000))
		hint(m, "Note: the src/dst node ids in edges/nodes are exploration node ids, NOT finding record ids. To open the finding itself, pass its finding record id to get_finding.",
			nextStep{"get_finding", map[string]any{"id": id}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "finding_stats",
		Description: "Get aggregate finding counts (by severity, status and so on) across all tasks.",
		Annotations: readOnly("Finding stats"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/exploration/findings/stats", client.Query{})
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "Narrow to the findings themselves with list_findings(severity=…, status=…, task_id=…).")
		return d.jsonResult(m)
	})

	f := false
	mcp.AddTool(s, &mcp.Tool{
		Name: "export_findings",
		Description: "Export findings as json, csv or one combined Markdown file (md-single). " +
			"Large exports should use output_path so only the file path and size come back.",
		// Not read-only: with output_path it creates a local file.
		Annotations: &mcp.ToolAnnotations{Title: "Export findings", DestructiveHint: &f, OpenWorldHint: &f},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in exportIn) (*mcp.CallToolResult, any, error) {
		scope := strings.TrimSpace(in.Scope)
		if scope == "" {
			scope = "all"
		}
		format := strings.TrimSpace(in.Format)
		if format == "" {
			format = "json"
		}
		switch format {
		case "json", "csv", "md-single":
		default:
			return nil, nil, fmt.Errorf("format must be json, csv or md-single, got %q", format)
		}
		if in.OutputPath != "" && !filepath.IsAbs(in.OutputPath) {
			return nil, nil, errors.New("output_path must be an absolute path")
		}
		q := in.query().Str("scope", scope).Str("format", format).Str("ids", in.IDs)
		body, _, err := d.API.Get(ctx, "/api/exploration/findings/export", q)
		if err != nil {
			return nil, nil, err
		}
		if in.OutputPath == "" {
			return text(shape.Text(string(body), d.MaxChars)), nil, nil
		}
		if err := writeNewFile(in.OutputPath, body); err != nil {
			return nil, nil, err
		}
		return d.jsonResult(map[string]any{"path": in.OutputPath, "bytes": len(body), "format": format, "scope": scope})
	})
}

// writeNewFile creates path (mode 0600) and fails if it already exists.
func writeNewFile(path string, data []byte) error {
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("output_path %s already exists; choose a new file name", path)
		}
		return fmt.Errorf("create output_path: %w", err)
	}
	if _, err := fh.Write(data); err != nil {
		fh.Close()
		os.Remove(path)
		return fmt.Errorf("write output_path: %w", err)
	}
	return fh.Close()
}
