package tools

import (
	"context"
	"strings"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/shape"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listTrafficIn struct {
	Host   string `json:"host,omitempty" jsonschema:"only requests to this host"`
	Method string `json:"method,omitempty" jsonschema:"HTTP method, e.g. GET or POST"`
	Path   string `json:"path,omitempty" jsonschema:"substring of the request path"`
	Status string `json:"status,omitempty" jsonschema:"response status code, e.g. 200 or 500"`
	Query  string `json:"q,omitempty" jsonschema:"keyword matched against the URL"`
	Body   string `json:"body,omitempty" jsonschema:"keyword matched against request and response bodies"`
	Sort   string `json:"sort,omitempty" jsonschema:"column to sort by"`
	Order  string `json:"order,omitempty" jsonschema:"asc or desc"`
	Page   int    `json:"page,omitempty" jsonschema:"page number starting at 0 (default 0)"`
	Size   int    `json:"size,omitempty" jsonschema:"exchanges per page (default 50, max 200)"`
}

type exchangeIn struct {
	ID           string `json:"id" jsonschema:"exchange id (the id field from list_traffic)"`
	MaxBodyChars int    `json:"max_body_chars,omitempty" jsonschema:"cap on each of the raw request and response (default 4000, max 50000)"`
}

func registerTraffic(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_traffic",
		Description: "List HTTP exchanges captured through Artex's proxy while testing (method, URL, status, sizes). Use get_traffic_exchange for the raw request and response.",
		Annotations: readOnly("List traffic"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listTrafficIn) (*mcp.CallToolResult, any, error) {
		q := client.Query{}.Str("host", in.Host).Str("method", in.Method).Str("path", in.Path).
			Str("status", in.Status).Str("q", in.Query).Str("body", in.Body).
			Str("sort", in.Sort).Str("order", in.Order).
			IntAlways("page", max(in.Page, 0)).Int("size", clamp(in.Size, 50, 200))
		v, err := d.API.GetJSON(ctx, "/api/traffic", q)
		if err != nil {
			return nil, nil, err
		}
		m := asMap(shape.Strings(v, 300))
		eid := firstID(m, "exchanges")
		hint(m, "Read the raw request and response of one with get_traffic_exchange(id).",
			nextStep{"get_traffic_exchange", map[string]any{"id": eid}})
		return d.jsonResult(m)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_traffic_exchange",
		Description: "Get one captured HTTP exchange as raw request and response text (headers and body), each truncated to max_body_chars.",
		Annotations: readOnly("Get traffic exchange"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in exchangeIn) (*mcp.CallToolResult, any, error) {
		id := strings.TrimSpace(in.ID)
		if id == "" {
			return nil, nil, errIDRequired
		}
		v, err := d.API.GetJSON(ctx, "/api/traffic/exchange", client.Query{}.Str("id", id))
		if err != nil {
			return nil, nil, err
		}
		limit := clamp(in.MaxBodyChars, 4000, 50000)
		m := asMap(v)
		shape.Field(m, "req", limit)
		shape.Field(m, "resp", limit)
		return d.jsonResult(m)
	})
}
