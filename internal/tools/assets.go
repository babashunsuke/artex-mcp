package tools

import (
	"context"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listAssetsIn struct {
	Type      string `json:"type,omitempty" jsonschema:"asset type: root_domain, ip, subdomain, app, service or endpoint"`
	TaskID    string `json:"task_id,omitempty" jsonschema:"only assets attached to this task"`
	CompanyID string `json:"company_id,omitempty" jsonschema:"only assets of this company"`
	DSL       string `json:"dsl,omitempty" jsonschema:"Artex asset search DSL expression, as typed in the Assets page search box"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum assets to return (default 50, max 500)"`
	Offset    int    `json:"offset,omitempty" jsonschema:"number of assets to skip (default 0)"`
}

// unfiltered reports whether Artex will fall back to its root_domain-only view.
func unfiltered(in listAssetsIn) bool {
	return strings.TrimSpace(in.Type) == "" && strings.TrimSpace(in.TaskID) == "" &&
		strings.TrimSpace(in.CompanyID) == "" && strings.TrimSpace(in.DSL) == ""
}

type assetCountsIn struct {
	TaskID string `json:"task_id,omitempty" jsonschema:"optional task id; empty counts all assets"`
}

func registerAssets(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "list_assets",
		Description: "List discovered assets (domains, IPs, services, web apps, endpoints) with filters and offset pagination. " +
			"Give type, task_id, company_id or dsl: with none of them Artex returns only root_domain assets. " +
			"Call asset_counts first to see which types exist.",
		Annotations: readOnly("List assets"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listAssetsIn) (*mcp.CallToolResult, any, error) {
		q := client.Query{}.Str("type", in.Type).Str("task_id", in.TaskID).Str("company_id", in.CompanyID).
			Str("dsl", in.DSL).Int("limit", clamp(in.Limit, 50, 500)).Int("offset", in.Offset)
		v, err := d.API.GetJSON(ctx, "/api/assets", q)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(shape.Strings(v, 500))
		if unfiltered(in) {
			m["note"] = "No filter was given, so Artex listed only root_domain assets. " +
				"Pass type (see asset_counts) or task_id to list other assets."
		}
		hint(m, "See which types exist with asset_counts; then narrow by type, task_id or dsl.",
			nextStep{"asset_counts", map[string]any{}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "asset_counts",
		Description: "Count discovered assets by type, overall or for one task.",
		Annotations: readOnly("Asset counts"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in assetCountsIn) (*mcp.CallToolResult, any, error) {
		v, err := d.API.GetJSON(ctx, "/api/assets/counts", client.Query{}.Str("task_id", in.TaskID))
		if err != nil {
			return nil, nil, err
		}
		m := asMap(v)
		hint(m, "List a type with list_assets(type=…); for one task use list_assets(task_id=…).")
		return d.jsonResult(m)
	})
}
