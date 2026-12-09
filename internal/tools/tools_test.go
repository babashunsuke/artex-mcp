package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/artex-mcp/internal/client"
	"github.com/local/artex-mcp/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeArtex serves canned JSON per path and records each request's query.
type fakeArtex struct {
	mu      sync.Mutex
	queries map[string]string
}

func (f *fakeArtex) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries[r.URL.Path] = r.URL.RawQuery
}

func (f *fakeArtex) query(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[path]
}

var long = strings.Repeat("A", 10000)

func newSession(t *testing.T) (*fakeArtex, *mcp.ClientSession) {
	t.Helper()
	f := &fakeArtex{queries: map[string]string{}}
	canned := map[string]string{
		"/api/tasks": `{"active":"2","tasks":[
			{"id":"1","name":"alpha","status":"done","description":"web app","goal":"find sqli","tokens":{"input":1},"source_task_ids":[]},
			{"id":"2","name":"beta","status":"running","description":"api","goal":"auth bypass","findings":{"critical":2,"high":1,"medium":0,"low":0},"tokens":{"input":5000,"output":200},"goals_total":1,"goals_met":0,"in_flight":3,"last_activity_unix":111}]}`,
		"/api/tasks/2": `{"id":"2","name":"beta","status":"running","goal":"auth bypass","findings":{"critical":0,"high":0,"medium":0,"low":0},"tokens":{"input":0,"output":0},"goals_total":0,"goals_met":0,"in_flight":0,"last_activity_unix":0}`,
		"/api/exploration/findings":        `{"items":[{"id":"10","name":"SQLi","severity":"high","summary":"s","evidence":"` + long + `","report":"r","traffic_bindings":[]}],"total":1,"page":1,"page_size":20}`,
		"/api/exploration/findings/export": `[{"id":"10"}]`,
		"/api/traffic/exchange":            `{"req":"GET / HTTP/1.1\r\n\r\n","resp":"HTTP/1.1 200 OK\r\n\r\n` + long + `"}`,
		"/api/llm/records":                 `{"records":[{"id":1,"model":"m","request_body":"secret prompt","response_body":"x"}],"total":1}`,
		"/api/report":                      "# Report\n",
		"/api/assets":                      `{"assets":[],"count":0,"total":0}`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"token":"tok"}`))
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		f.record(r)
		// activity history varies by session: "main" is empty, "plan" has events.
		if r.URL.Path == "/api/exploration/activity/history" {
			if r.URL.Query().Get("session") == "plan" {
				_, _ = w.Write([]byte(`{"items":[{"seq":1,"kind":"thinking","worker":"planner","summary":"planning"}],"snapshot_cursor":1,"has_more":false}`))
			} else {
				_, _ = w.Write([]byte(`{"items":[],"snapshot_cursor":0,"has_more":false}`))
			}
			return
		}
		body, ok := canned[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		_, _ = w.Write([]byte(body))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c, err := client.New(srv.URL, "ARTEX", "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "artex-mcp-test"}, nil)
	if err := Register(s, &Deps{API: c, MaxChars: 20000}, config.ModeRead); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return f, cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

func TestAllToolsAreListedAndReadOnly(t *testing.T) {
	_, cs := newSession(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 18 {
		t.Fatalf("tools = %d, want 18", len(res.Tools))
	}
	for _, tool := range res.Tools {
		if tool.Name == "export_findings" {
			continue
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
}

func TestListTasksFiltersAndProjects(t *testing.T) {
	_, cs := newSession(t)
	out, isErr := call(t, cs, "list_tasks", map[string]any{"status": "running"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"beta"`) || strings.Contains(out, `"alpha"`) || !strings.Contains(out, `"matched": 1`) {
		t.Fatalf("out = %s", out)
	}
	if strings.Contains(out, "source_task_ids") {
		t.Fatalf("unprojected field leaked: %s", out)
	}
}

func TestListFindingsPassesFiltersAndDropsEvidence(t *testing.T) {
	f, cs := newSession(t)
	out, isErr := call(t, cs, "list_findings", map[string]any{"severity": "high", "task_id": "1", "limit": 500})
	if isErr {
		t.Fatal(out)
	}
	if got := f.query("/api/exploration/findings"); got != "limit=200&page=1&severity=high&task_id=1" {
		t.Fatalf("query = %q", got)
	}
	if strings.Contains(out, "evidence") || strings.Contains(out, "traffic_bindings") || !strings.Contains(out, "SQLi") {
		t.Fatalf("out = %s", out)
	}
}

func TestTrafficExchangeIsTruncated(t *testing.T) {
	_, cs := newSession(t)
	out, _ := call(t, cs, "get_traffic_exchange", map[string]any{"id": "abc", "max_body_chars": 100})
	if !strings.Contains(out, "[truncated: showing 100 of") || len(out) > 2000 {
		t.Fatalf("len=%d out=%s", len(out), out)
	}
}

func TestLLMRecordListOmitsBodies(t *testing.T) {
	_, cs := newSession(t)
	out, _ := call(t, cs, "list_llm_records", nil)
	if strings.Contains(out, "secret prompt") {
		t.Fatalf("request body leaked into list: %s", out)
	}
}

func TestExportWritesNewFileOnly(t *testing.T) {
	f, cs := newSession(t)
	path := filepath.Join(t.TempDir(), "out.json")
	out, isErr := call(t, cs, "export_findings", map[string]any{"output_path": path})
	if isErr {
		t.Fatal(out)
	}
	if got := f.query("/api/exploration/findings/export"); got != "format=json&scope=all" {
		t.Fatalf("query = %q", got)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != `[{"id":"10"}]` {
		t.Fatalf("file = %q err=%v", b, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", fi.Mode())
	}
	out, isErr = call(t, cs, "export_findings", map[string]any{"output_path": path})
	if !isErr || !strings.Contains(out, "already exists") {
		t.Fatalf("overwrite not refused: %s", out)
	}
	if _, isErr = call(t, cs, "export_findings", map[string]any{"output_path": "rel.json"}); !isErr {
		t.Fatal("relative path accepted")
	}
	if _, isErr = call(t, cs, "export_findings", map[string]any{"format": "md-zip"}); !isErr {
		t.Fatal("md-zip accepted")
	}
}

func TestAPIErrorsBecomeToolErrors(t *testing.T) {
	_, cs := newSession(t)
	out, isErr := call(t, cs, "get_task", map[string]any{"id": "999"})
	if !isErr || !strings.Contains(out, "HTTP 404") {
		t.Fatalf("isErr=%v out=%s", isErr, out)
	}
}

func TestReportIsMarkdown(t *testing.T) {
	_, cs := newSession(t)
	if out, _ := call(t, cs, "get_report", map[string]any{"task": "1"}); out != "# Report\n" {
		t.Fatalf("out = %q", out)
	}
}

func TestListAssetsWarnsWhenUnfiltered(t *testing.T) {
	_, cs := newSession(t)
	out, _ := call(t, cs, "list_assets", nil)
	if !strings.Contains(out, "only root_domain") {
		t.Fatalf("missing note: %s", out)
	}
	out, _ = call(t, cs, "list_assets", map[string]any{"type": "ip"})
	if strings.Contains(out, "only root_domain") {
		t.Fatalf("note shown with a filter: %s", out)
	}
}

func TestGetTaskBackfillsMetricsFromList(t *testing.T) {
	_, cs := newSession(t)
	// GET /api/tasks/2 returns zeros for the aggregate metrics; get_task must
	// backfill them from the list endpoint so the record is not misleading.
	out, isErr := call(t, cs, "get_task", map[string]any{"id": "2"})
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{`"critical": 2`, `"input": 5000`, `"goals_total": 1`, `"in_flight": 3`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in merged task: %s", want, out)
		}
	}
}

func TestListActivityFallsBackToPlanWhenMainEmpty(t *testing.T) {
	_, cs := newSession(t)
	// No session given and "main" is empty → fall back to the planner.
	out, isErr := call(t, cs, "list_activity", map[string]any{"task": "2"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, "planning") || !strings.Contains(out, `"session": "plan"`) || !strings.Contains(out, "note") {
		t.Fatalf("expected plan fallback: %s", out)
	}
	// An explicit session is honored as-is, with no fallback note.
	out, isErr = call(t, cs, "list_activity", map[string]any{"task": "2", "session": "main"})
	if isErr {
		t.Fatal(out)
	}
	if strings.Contains(out, "note") || strings.Contains(out, "planning") || !strings.Contains(out, `"session": "main"`) {
		t.Fatalf("explicit main should not fall back: %s", out)
	}
}
