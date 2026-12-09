package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babashunsuke/artex-mcp/internal/client"
	"github.com/babashunsuke/artex-mcp/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeArtex serves canned JSON per path and records each request's query and,
// for writes, the request body keyed by "METHOD path".
type fakeArtex struct {
	mu      sync.Mutex
	queries map[string]string
	bodies  map[string]string
}

func (f *fakeArtex) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries[r.URL.Path] = r.URL.RawQuery
}

func (f *fakeArtex) recordBody(r *http.Request, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies[r.Method+" "+r.URL.Path] = body
}

func (f *fakeArtex) query(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[path]
}

func (f *fakeArtex) body(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[key]
}

var long = strings.Repeat("A", 10000)

func newSession(t *testing.T, extraModes ...string) (*fakeArtex, *mcp.ClientSession) {
	t.Helper()
	f := &fakeArtex{queries: map[string]string{}, bodies: map[string]string{}}
	// canned write responses, keyed by "METHOD path".
	writeResp := map[string]string{
		"POST /api/tasks":                           `{"id":"9","name":"x","status":"created"}`,
		"POST /api/tasks/9/control":                 `{"id":"9","status":"paused"}`,
		"POST /api/active":                          `{"active":"9"}`,
		"POST /api/tasks/9/goals":                   `{"id":"9","goals_total":1}`,
		"POST /api/tasks/9/intents/rerun-blocked":   `{"reopened":2}`,
		"POST /api/tasks/9/intents/7/rerun":         `{"reopened":true}`,
		"PUT /api/settings":                         `{"traffic_capture":true}`,
		"PUT /api/agents/worker/visibility":         `{"mcp":[1,2],"skill":["recon"]}`,
		"PATCH /api/exploration/findings/10":        `{"id":"10","status":"confirmed"}`,
		"POST /api/exploration/findings/10/retests": `{"retest_id":1,"status":"queued"}`,
		"DELETE /api/tasks/9":                       `{"deleted":true,"id":9}`,
		"DELETE /api/exploration/findings/10":       `{"deleted":true,"id":10}`,
		"DELETE /api/llm/records":                   `{"deleted":5}`,
		"DELETE /api/traffic/all":                   `{"deleted":100,"reclaimed":1234}`,
		"DELETE /api/conversations/c1":              `{"deleted":true,"id":"c1"}`,
		"DELETE /api/notify/channels/3":             `{"deleted":true,"id":"3"}`,
		"DELETE /api/llm/profiles/2":                `{"deleted":true,"id":"2"}`,
		"DELETE /api/tools/custom/myscan":           `{"deleted":true,"key":"myscan"}`,
		"POST /api/conversations":                   `{"id":"c1","agent_key":"mainagent","title":"chat"}`,
		"POST /api/conversations/c1/messages":       `{"status":"running"}`,
		"POST /api/conversations/c1/stop":           `{"status":"stopping"}`,
		"POST /api/notify/channels/1/test":          `{"ok":true,"sent":true}`,
		"POST /api/notify/deliveries/7/retry":       `{"ok":true}`,
		"POST /api/llm/profiles/active":             `{"ok":true}`,
		"POST /api/llm/test":                        `{"ok":true,"latency_ms":42}`,
		"PUT /api/tasks/2/llm":                      `{"ok":true,"active_llm_profile_id":5}`,
		"POST /api/notify/channels":                 `{"id":"3","name":"ci","kind":"webhook","config":{"url":"***"}}`,
		"PATCH /api/notify/channels/3":              `{"id":"3","enabled":false}`,
		"POST /api/llm/profiles":                    `{"id":2}`,
		"POST /api/tools/custom":                    `{"key":"myscan"}`,
	}
	canned := map[string]string{
		"/api/tasks": `{"active":"2","tasks":[
			{"id":"1","name":"alpha","status":"done","description":"web app","goal":"find sqli","tokens":{"input":1},"source_task_ids":[]},
			{"id":"2","name":"beta","status":"running","description":"api","goal":"auth bypass","findings":{"critical":2,"high":1,"medium":0,"low":0},"tokens":{"input":5000,"output":200},"goals_total":1,"goals_met":0,"in_flight":3,"last_activity_unix":111}]}`,
		"/api/tasks/2":                         `{"id":"2","name":"beta","status":"running","goal":"auth bypass","findings":{"critical":0,"high":0,"medium":0,"low":0},"tokens":{"input":0,"output":0},"goals_total":0,"goals_met":0,"in_flight":0,"last_activity_unix":0}`,
		"/api/exploration/findings":            `{"items":[{"id":"10","name":"SQLi","severity":"high","summary":"s","evidence":"` + long + `","report":"r","traffic_bindings":[]}],"total":1,"page":1,"page_size":20}`,
		"/api/exploration/findings/10":         `{"id":"10","name":"SQLi","severity":"high","summary":"s","report":"r","traffic_count":0}`,
		"/api/exploration/findings/10/lineage": `{"nodes":[{"id":"99","type":"finding"}],"edges":[]}`,
		"/api/exploration/findings/export":     `[{"id":"10"}]`,
		"/api/traffic/exchange":                `{"req":"GET / HTTP/1.1\r\n\r\n","resp":"HTTP/1.1 200 OK\r\n\r\n` + long + `"}`,
		"/api/llm/records":                     `{"records":[{"id":1,"model":"m","request_body":"secret prompt","response_body":"x"}],"total":1}`,
		"/api/report":                          "# Report\n",
		"/api/assets":                          `{"assets":[],"count":0,"total":0}`,
		"/api/agents/worker/visibility":        `{"mcp":[5],"skill":["recon","web"]}`,
		"/api/exploration/intents":             `[{"id":"42","type":"intent","status":"open"}]`,
		"/api/traffic/hosts":                   `{"hosts":[{"host":"example.com","count":3}]}`,
		"/api/agents":                          `{"agents":[{"key":"worker","label":"Worker"},{"key":"planner","label":"Planner"}]}`,
		"/api/agents/worker":                   `{"key":"worker","model":"m","visibility":{"mcp":[5]}}`,
		"/api/notify/channels":                 `{"channels":[{"id":"1","kind":"email"}]}`,
		"/api/notify/deliveries":               `{"deliveries":[{"id":"7","state":"sent"}],"total":1,"page":1,"page_size":50}`,
		"/api/llm/pool":                        `{"endpoints":[{"name":"local","healthy":true}],"in_flight":0}`,
		"/api/llm/profiles":                    `{"profiles":[{"id":"p1","name":"default","active":true}]}`,
		"/api/llm/retry-policy":                `{"max_attempts":3,"backoff":"exponential"}`,
		"/api/conversations":                   `{"conversations":[{"id":"c1","title":"chat","agent_key":"mainagent"}]}`,
		"/api/conversations/c1/messages":       `{"items":[{"seq":1,"text":"hi"}],"cursor":"5","running":false,"hasMore":false}`,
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
	writeHandler := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		f.record(r)
		raw, _ := io.ReadAll(r.Body)
		f.recordBody(r, string(raw))
		if resp, ok := writeResp[r.Method+" "+r.URL.Path]; ok {
			_, _ = w.Write([]byte(resp))
			return
		}
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}
	for _, m := range []string{"POST ", "PUT ", "PATCH ", "DELETE "} {
		mux.HandleFunc(m+"/api/", writeHandler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c, err := client.New(srv.URL, "ARTEX", "pw", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "artex-mcp-test"}, nil)
	// "destructive" is a test pseudo-mode: it sets the AllowDestructive flag
	// rather than a real mode.
	modes := []string{config.ModeRead}
	allowDestructive := false
	for _, m := range extraModes {
		if m == "destructive" {
			allowDestructive = true
			continue
		}
		modes = append(modes, m)
	}
	if err := Register(s, &Deps{API: c, MaxChars: 20000, AllowDestructive: allowDestructive}, modes); err != nil {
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
	if len(res.Tools) != 27 {
		t.Fatalf("tools = %d, want 27", len(res.Tools))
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

func TestResultsCarryNextStepHints(t *testing.T) {
	_, cs := newSession(t)
	// list_findings offers get_finding on the first item, as prose and _next.
	out, _ := call(t, cs, "list_findings", nil)
	for _, want := range []string{`"_hint"`, `"_next"`, `"tool": "get_finding"`, `"id": "10"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("list_findings missing %q: %s", want, out)
		}
	}
	// lineage warns that its node ids are not finding record ids, and points back.
	out, _ = call(t, cs, "get_finding_lineage", map[string]any{"id": "10"})
	if !strings.Contains(out, "NOT finding record ids") || !strings.Contains(out, `"tool": "get_finding"`) {
		t.Fatalf("lineage hint missing: %s", out)
	}
	// list_tasks points to get_task with a concrete id.
	out, _ = call(t, cs, "list_tasks", nil)
	if !strings.Contains(out, `"tool": "get_task"`) {
		t.Fatalf("list_tasks next-step missing: %s", out)
	}
}

func TestHintDropsStepWithEmptyIDAndRendersNumberID(t *testing.T) {
	// An empty list yields no id, so the only step is dropped and no _next is set,
	// but the prose hint still rides along.
	m := map[string]any{"items": []any{}}
	if got := firstID(m, "items"); got != "" {
		t.Fatalf("firstID on empty list = %q", got)
	}
	hint(m, "p", nextStep{"get_finding", map[string]any{"id": firstID(m, "items")}})
	if _, ok := m["_next"]; ok {
		t.Fatalf("_next should be absent when the only step has an empty id: %v", m)
	}
	if m["_hint"] != "p" {
		t.Fatalf("prose hint missing: %v", m)
	}
	// A JSON-number id (as GetJSON decodes it) renders as a string.
	m2 := map[string]any{"records": []any{map[string]any{"id": json.Number("60")}}}
	if got := firstID(m2, "records"); got != "60" {
		t.Fatalf("firstID json.Number = %q", got)
	}
}

func TestControlToolsGatedByMode(t *testing.T) {
	// read-only (default): no write tools, still 18.
	_, cs := newSession(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 27 {
		t.Fatalf("read mode tools = %d, want 27", len(res.Tools))
	}
	for _, tool := range res.Tools {
		if tool.Name == "create_task" {
			t.Fatal("create_task must not appear without control mode")
		}
	}
	// control mode: adds the 8 write tools (26 total), and they are not read-only.
	_, cs = newSession(t, config.ModeControl)
	res, err = cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 35 {
		t.Fatalf("control mode tools = %d, want 35", len(res.Tools))
	}
	found := false
	for _, tool := range res.Tools {
		if tool.Name == "create_task" {
			found = true
			if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
				t.Fatal("create_task must not be marked read-only")
			}
		}
	}
	if !found {
		t.Fatal("create_task missing in control mode")
	}
}

func TestCreateTaskDryRunDoesNotSend(t *testing.T) {
	f, cs := newSession(t, config.ModeControl)
	out, isErr := call(t, cs, "create_task", map[string]any{
		"description": "web check", "goal": "verify and report", "dry_run": true,
	})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"dry_run": true`) || !strings.Contains(out, `"payload"`) {
		t.Fatalf("dry run should preview the payload: %s", out)
	}
	if f.body("POST /api/tasks") != "" {
		t.Fatalf("dry run must not POST, but body was recorded: %q", f.body("POST /api/tasks"))
	}
}

func TestCreateTaskSendsPayload(t *testing.T) {
	f, cs := newSession(t, config.ModeControl)
	out, isErr := call(t, cs, "create_task", map[string]any{
		"description": "web check", "goal": "verify and report",
	})
	if isErr {
		t.Fatal(out)
	}
	sent := f.body("POST /api/tasks")
	if !strings.Contains(sent, `"description":"web check"`) || !strings.Contains(sent, `"goal":"verify and report"`) {
		t.Fatalf("payload not sent as expected: %q", sent)
	}
	if !strings.Contains(out, `"id": "9"`) {
		t.Fatalf("created task id missing: %s", out)
	}
	// missing goal is rejected before any request.
	if _, isErr := call(t, cs, "create_task", map[string]any{"description": "x"}); !isErr {
		t.Fatal("create_task without goal should error")
	}
}

func TestControlTaskValidatesAction(t *testing.T) {
	f, cs := newSession(t, config.ModeControl)
	if _, isErr := call(t, cs, "control_task", map[string]any{"id": "9", "action": "stop"}); !isErr {
		t.Fatal(`action "stop" should be rejected`)
	}
	out, isErr := call(t, cs, "control_task", map[string]any{"id": "9", "action": "pause"})
	if isErr {
		t.Fatal(out)
	}
	if f.body("POST /api/tasks/9/control") != `{"action":"pause"}` {
		t.Fatalf("control body = %q", f.body("POST /api/tasks/9/control"))
	}
	if !strings.Contains(out, `"status": "paused"`) {
		t.Fatalf("control result = %s", out)
	}
}

func TestRerunBlockedPostsNoBody(t *testing.T) {
	f, cs := newSession(t, config.ModeControl)
	out, isErr := call(t, cs, "rerun_blocked", map[string]any{"id": "9"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"reopened": 2`) {
		t.Fatalf("rerun_blocked result = %s", out)
	}
	if got := f.body("POST /api/tasks/9/intents/rerun-blocked"); got != "" {
		t.Fatalf("rerun_blocked should send no body, got %q", got)
	}
}

func TestConfigModeGatingAndCount(t *testing.T) {
	// config mode adds 2 tools (26 + 2 = 28) on top of read+control-less baseline.
	_, cs := newSession(t, config.ModeConfig)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 29 { // 27 read + 2 config
		t.Fatalf("read+config tools = %d, want 29", len(res.Tools))
	}
	// all together: 18 read + 8 control + 2 config = 28.
	_, cs = newSession(t, config.ModeControl, config.ModeConfig)
	res, _ = cs.ListTools(context.Background(), nil)
	if len(res.Tools) != 37 {
		t.Fatalf("read+control+config tools = %d, want 37", len(res.Tools))
	}
}

func TestSetSettingAllowlistAndCoercion(t *testing.T) {
	f, cs := newSession(t, config.ModeConfig)
	// a non-allowlisted key is refused before any request.
	if _, isErr := call(t, cs, "set_setting", map[string]any{"key": "brave_search_api_key", "value": "x"}); !isErr {
		t.Fatal("secret key should be refused")
	}
	// a bool key coerces true and is sent typed (not as a string).
	out, isErr := call(t, cs, "set_setting", map[string]any{"key": "traffic_capture", "value": "true"})
	if isErr {
		t.Fatal(out)
	}
	if f.body("PUT /api/settings") != `{"traffic_capture":true}` {
		t.Fatalf("settings body = %q", f.body("PUT /api/settings"))
	}
	// a bad boolean value is rejected.
	if _, isErr := call(t, cs, "set_setting", map[string]any{"key": "llm_record", "value": "maybe"}); !isErr {
		t.Fatal("non-boolean value should be rejected")
	}
	// a count key coerces to an int.
	if _, isErr := call(t, cs, "set_setting", map[string]any{"key": "workers", "value": "4"}); isErr {
		t.Fatal("positive int should be accepted")
	}
	if f.body("PUT /api/settings") != `{"workers":4}` {
		t.Fatalf("workers body = %q", f.body("PUT /api/settings"))
	}
}

func TestSetAgentVisibilityMergesOmittedDimension(t *testing.T) {
	f, cs := newSession(t, config.ModeConfig)
	// only mcp is passed; the current skill set must be preserved, not cleared.
	out, isErr := call(t, cs, "set_agent_mcp_visibility", map[string]any{"agent": "worker", "mcp": []any{1, 2}})
	if isErr {
		t.Fatal(out)
	}
	sent := f.body("PUT /api/agents/worker/visibility")
	if !strings.Contains(sent, `"mcp":[1,2]`) {
		t.Fatalf("mcp not set: %q", sent)
	}
	if !strings.Contains(sent, `"skill":["recon","web"]`) {
		t.Fatalf("existing skills not preserved: %q", sent)
	}
	// passing neither is refused.
	if _, isErr := call(t, cs, "set_agent_mcp_visibility", map[string]any{"agent": "worker"}); !isErr {
		t.Fatal("omitting both dimensions should error")
	}
}

func TestTriageModeGatingAndCount(t *testing.T) {
	_, cs := newSession(t, config.ModeTriage)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 30 { // 27 read + 3 triage
		t.Fatalf("read+triage tools = %d, want 30", len(res.Tools))
	}
	// everything: 18 + 8 control + 2 config + 3 triage = 31.
	_, cs = newSession(t, config.ModeControl, config.ModeConfig, config.ModeTriage)
	res, _ = cs.ListTools(context.Background(), nil)
	if len(res.Tools) != 40 {
		t.Fatalf("all modes tools = %d, want 40", len(res.Tools))
	}
}

func TestUpdateFindingValidatesAndSends(t *testing.T) {
	f, cs := newSession(t, config.ModeTriage)
	// an invalid status is rejected before any request.
	if _, isErr := call(t, cs, "update_finding", map[string]any{"id": "10", "status": "bogus"}); !isErr {
		t.Fatal("invalid status should be rejected")
	}
	// no fields at all is rejected.
	if _, isErr := call(t, cs, "update_finding", map[string]any{"id": "10"}); !isErr {
		t.Fatal("update with no fields should be rejected")
	}
	// a valid status is PATCHed.
	out, isErr := call(t, cs, "update_finding", map[string]any{"id": "10", "status": "confirmed"})
	if isErr {
		t.Fatal(out)
	}
	if f.body("PATCH /api/exploration/findings/10") != `{"status":"confirmed"}` {
		t.Fatalf("patch body = %q", f.body("PATCH /api/exploration/findings/10"))
	}
	if !strings.Contains(out, `"tool": "get_finding"`) {
		t.Fatalf("missing next-step hint: %s", out)
	}
}

func TestRequestRetestOmitsEmptyNotes(t *testing.T) {
	f, cs := newSession(t, config.ModeTriage)
	out, isErr := call(t, cs, "request_finding_retest", map[string]any{"id": "10"})
	if isErr {
		t.Fatal(out)
	}
	if got := f.body("POST /api/exploration/findings/10/retests"); got != `{}` {
		t.Fatalf("retest body = %q, want {}", got)
	}
	if !strings.Contains(out, `"status": "queued"`) {
		t.Fatalf("retest result = %s", out)
	}
}

func TestDestructiveGatedByFlag(t *testing.T) {
	// Without the flag, delete tools are absent even in every write mode.
	_, cs := newSession(t, config.ModeControl, config.ModeConfig, config.ModeTriage)
	res, _ := cs.ListTools(context.Background(), nil)
	for _, tool := range res.Tools {
		if strings.HasPrefix(tool.Name, "delete_") {
			t.Fatalf("%s must not appear without ARTEX_ALLOW_DESTRUCTIVE", tool.Name)
		}
	}
	// With the flag, the 4 delete/purge tools appear and are flagged destructive.
	_, cs = newSession(t, "destructive")
	res, _ = cs.ListTools(context.Background(), nil)
	if len(res.Tools) != 35 { // 27 read + 8 destructive
		t.Fatalf("read+destructive tools = %d, want 35", len(res.Tools))
	}
	for _, tool := range res.Tools {
		if tool.Name == "delete_task" {
			if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Fatal("delete_task must carry DestructiveHint")
			}
		}
	}
}

func TestDestructiveRequiresConfirm(t *testing.T) {
	f, cs := newSession(t, "destructive")
	// wrong confirm → refused, nothing sent.
	if _, isErr := call(t, cs, "delete_task", map[string]any{"id": "9", "confirm": "nope"}); !isErr {
		t.Fatal("delete_task with wrong confirm should be refused")
	}
	if f.body("DELETE /api/tasks/9") != "" {
		t.Fatal("no DELETE should have been sent on a failed confirm")
	}
	// matching confirm → sent.
	out, isErr := call(t, cs, "delete_task", map[string]any{"id": "9", "confirm": "9"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"deleted": true`) {
		t.Fatalf("delete_task result = %s", out)
	}
}

func TestDeleteLLMRecordsSendsTaskQuery(t *testing.T) {
	f, cs := newSession(t, "destructive")
	out, isErr := call(t, cs, "delete_llm_records", map[string]any{"task": "9", "confirm": "9"})
	if isErr {
		t.Fatal(out)
	}
	if f.query("/api/llm/records") != "task=9" {
		t.Fatalf("llm purge query = %q, want task=9", f.query("/api/llm/records"))
	}
	if !strings.Contains(out, `"deleted": 5`) {
		t.Fatalf("llm purge result = %s", out)
	}
}

func TestDeleteAllTrafficRequiresPhrase(t *testing.T) {
	f, cs := newSession(t, "destructive")
	if _, isErr := call(t, cs, "delete_all_traffic", map[string]any{"confirm": "9"}); !isErr {
		t.Fatal("delete_all_traffic needs the exact phrase")
	}
	if f.body("DELETE /api/traffic/all") != "" {
		t.Fatal("no purge should be sent on a wrong phrase")
	}
	out, isErr := call(t, cs, "delete_all_traffic", map[string]any{"confirm": "DELETE ALL TRAFFIC"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"deleted": 100`) {
		t.Fatalf("purge result = %s", out)
	}
}

func TestDiscoveryToolsReadMode(t *testing.T) {
	f, cs := newSession(t) // read only

	// list_intents wraps the bare array and flags the id space.
	out, isErr := call(t, cs, "list_intents", map[string]any{"task": "2"})
	if isErr {
		t.Fatal(out)
	}
	if f.query("/api/exploration/intents") != "task=2" {
		t.Fatalf("intents query = %q", f.query("/api/exploration/intents"))
	}
	if !strings.Contains(out, `"intents"`) || !strings.Contains(out, "exploration-node ids") {
		t.Fatalf("list_intents out = %s", out)
	}

	// list_agents suggests get_agent with a concrete key.
	out, isErr = call(t, cs, "list_agents", nil)
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"tool": "get_agent"`) || !strings.Contains(out, `"key": "worker"`) {
		t.Fatalf("list_agents next-step = %s", out)
	}

	// get_agent requires a key.
	if _, isErr := call(t, cs, "get_agent", map[string]any{}); !isErr {
		t.Fatal("get_agent without key should error")
	}
	out, isErr = call(t, cs, "get_agent", map[string]any{"key": "worker"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"key": "worker"`) {
		t.Fatalf("get_agent out = %s", out)
	}

	// the remaining read tools return their payloads.
	for _, tc := range []struct{ tool, want string }{
		{"list_traffic_hosts", "example.com"},
		{"list_notify_channels", "email"},
		{"list_notify_deliveries", "sent"},
		{"llm_pool_status", "endpoints"},
		{"list_llm_profiles", "default"},
		{"llm_retry_policy", "max_attempts"},
	} {
		out, isErr := call(t, cs, tc.tool, nil)
		if isErr {
			t.Fatalf("%s: %s", tc.tool, out)
		}
		if !strings.Contains(out, tc.want) {
			t.Fatalf("%s out missing %q: %s", tc.tool, tc.want, out)
		}
	}
}

func TestDeliveriesDefaultPaging(t *testing.T) {
	f, cs := newSession(t)
	if out, isErr := call(t, cs, "list_notify_deliveries", map[string]any{"state": "failed"}); isErr {
		t.Fatal(out)
	}
	q := f.query("/api/notify/deliveries")
	if !strings.Contains(q, "state=failed") || !strings.Contains(q, "page=1") || !strings.Contains(q, "page_size=50") {
		t.Fatalf("deliveries query = %q", q)
	}
}

func TestConverseModeGatingAndTools(t *testing.T) {
	_, cs := newSession(t, config.ModeConverse)
	res, _ := cs.ListTools(context.Background(), nil)
	if len(res.Tools) != 32 { // 27 read + 5 converse
		t.Fatalf("read+converse tools = %d, want 32", len(res.Tools))
	}

	// list_conversations suggests get_conversation with a concrete id.
	out, isErr := call(t, cs, "list_conversations", nil)
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"tool": "get_conversation"`) || !strings.Contains(out, `"id": "c1"`) {
		t.Fatalf("list_conversations next-step = %s", out)
	}
}

func TestStartConversationValidatesAndSends(t *testing.T) {
	f, cs := newSession(t, config.ModeConverse)

	// agent_key is required.
	if _, isErr := call(t, cs, "start_conversation", map[string]any{}); !isErr {
		t.Fatal("start_conversation without agent_key should error")
	}
	// title/profile are optional and omitted from the body when zero.
	out, isErr := call(t, cs, "start_conversation", map[string]any{"agent_key": "mainagent"})
	if isErr {
		t.Fatal(out)
	}
	if f.body("POST /api/conversations") != `{"agent_key":"mainagent"}` {
		t.Fatalf("create body = %q", f.body("POST /api/conversations"))
	}
	if !strings.Contains(out, `"tool": "send_conversation_message"`) {
		t.Fatalf("start_conversation next-step = %s", out)
	}
}

func TestSendAndStopConversation(t *testing.T) {
	f, cs := newSession(t, config.ModeConverse)

	// message is required.
	if _, isErr := call(t, cs, "send_conversation_message", map[string]any{"id": "c1"}); !isErr {
		t.Fatal("send without message should error")
	}
	out, isErr := call(t, cs, "send_conversation_message", map[string]any{"id": "c1", "message": "hello"})
	if isErr {
		t.Fatal(out)
	}
	if f.body("POST /api/conversations/c1/messages") != `{"message":"hello"}` {
		t.Fatalf("message body = %q", f.body("POST /api/conversations/c1/messages"))
	}
	if !strings.Contains(out, `"running"`) {
		t.Fatalf("send result = %s", out)
	}

	// get_conversation passes a clamped limit.
	if out, isErr := call(t, cs, "get_conversation", map[string]any{"id": "c1"}); isErr {
		t.Fatal(out)
	}
	if q := f.query("/api/conversations/c1/messages"); !strings.Contains(q, "limit=200") {
		t.Fatalf("messages query = %q", q)
	}

	// stop posts with no body.
	if out, isErr := call(t, cs, "stop_conversation", map[string]any{"id": "c1"}); isErr {
		t.Fatal(out)
	}
	if !strings.Contains(f.body("POST /api/conversations/c1/stop"), "") {
		t.Fatal("stop should have been called")
	}
}

func TestAdminModeGatingAndTools(t *testing.T) {
	_, cs := newSession(t, config.ModeAdmin)
	res, _ := cs.ListTools(context.Background(), nil)
	if len(res.Tools) != 36 { // 27 read + 9 admin
		t.Fatalf("read+admin tools = %d, want 36", len(res.Tools))
	}

	f, cs := newSession(t, config.ModeAdmin)

	// test_notify_channel needs an id and posts to the test subroute.
	if _, isErr := call(t, cs, "test_notify_channel", map[string]any{}); !isErr {
		t.Fatal("test_notify_channel without id should error")
	}
	if out, isErr := call(t, cs, "test_notify_channel", map[string]any{"id": "1"}); isErr {
		t.Fatal(out)
	}

	// set_active_llm_profile rejects a zero id and sends {"id":N}.
	if _, isErr := call(t, cs, "set_active_llm_profile", map[string]any{}); !isErr {
		t.Fatal("set_active_llm_profile without id should error")
	}
	if out, isErr := call(t, cs, "set_active_llm_profile", map[string]any{"id": 5}); isErr {
		t.Fatal(out)
	}
	if f.body("POST /api/llm/profiles/active") != `{"id":5}` {
		t.Fatalf("activate body = %q", f.body("POST /api/llm/profiles/active"))
	}

	// test_llm reuses the stored profile; only profile_id is sent when no model.
	if out, isErr := call(t, cs, "test_llm", map[string]any{"profile_id": 5}); isErr {
		t.Fatal(out)
	}
	if f.body("POST /api/llm/test") != `{"profile_id":5}` {
		t.Fatalf("test_llm body = %q", f.body("POST /api/llm/test"))
	}
}

func TestSetTaskLLMBody(t *testing.T) {
	f, cs := newSession(t, config.ModeAdmin)
	if _, isErr := call(t, cs, "set_task_llm", map[string]any{"task": "2"}); !isErr {
		t.Fatal("set_task_llm without profile_ids should error")
	}
	if out, isErr := call(t, cs, "set_task_llm", map[string]any{"task": "2", "profile_ids": []any{5, 6}, "active_profile_id": 5}); isErr {
		t.Fatal(out)
	}
	if f.body("PUT /api/tasks/2/llm") != `{"active_llm_profile_id":5,"llm_profile_ids":[5,6]}` {
		t.Fatalf("set_task_llm body = %q", f.body("PUT /api/tasks/2/llm"))
	}
}

func TestAddNotifyChannelValidatesAndSends(t *testing.T) {
	f, cs := newSession(t, config.ModeAdmin)
	if _, isErr := call(t, cs, "add_notify_channel", map[string]any{"kind": "webhook"}); !isErr {
		t.Fatal("add_notify_channel without name should error")
	}
	out, isErr := call(t, cs, "add_notify_channel", map[string]any{
		"name": "ci", "kind": "webhook", "config": map[string]any{"url": "https://h/x"},
	})
	if isErr {
		t.Fatal(out)
	}
	b := f.body("POST /api/notify/channels")
	if !strings.Contains(b, `"name":"ci"`) || !strings.Contains(b, `"kind":"webhook"`) ||
		!strings.Contains(b, `"enabled":true`) || !strings.Contains(b, `"url":"https://h/x"`) {
		t.Fatalf("create body = %q", b)
	}
	if !strings.Contains(out, `"tool": "test_notify_channel"`) {
		t.Fatalf("missing next step: %s", out)
	}
}

func TestUpdateNotifyChannelRequiresField(t *testing.T) {
	f, cs := newSession(t, config.ModeAdmin)
	if _, isErr := call(t, cs, "update_notify_channel", map[string]any{"id": "3"}); !isErr {
		t.Fatal("update with no fields should error")
	}
	if out, isErr := call(t, cs, "update_notify_channel", map[string]any{"id": "3", "enabled": false}); isErr {
		t.Fatal(out)
	}
	if f.body("PATCH /api/notify/channels/3") != `{"enabled":false}` {
		t.Fatalf("patch body = %q", f.body("PATCH /api/notify/channels/3"))
	}
}

func TestAddLLMProfileBody(t *testing.T) {
	f, cs := newSession(t, config.ModeAdmin)
	if _, isErr := call(t, cs, "add_llm_profile", map[string]any{"name": "p", "model": "m"}); !isErr {
		t.Fatal("add_llm_profile without base_url should error")
	}
	out, isErr := call(t, cs, "add_llm_profile", map[string]any{
		"name": "p", "base_url": "http://h/v1", "model": "m", "api_key": "sk-123",
	})
	if isErr {
		t.Fatal(out)
	}
	b := f.body("POST /api/llm/profiles")
	if !strings.Contains(b, `"format":"openai"`) || !strings.Contains(b, `"api_key":"sk-123"`) {
		t.Fatalf("profile body = %q", b)
	}
	if strings.Contains(b, "max_tokens_field") {
		t.Fatalf("max_tokens_field should be left to the server: %q", b)
	}
}

func TestAddCustomToolRequiresExec(t *testing.T) {
	f, cs := newSession(t, config.ModeAdmin)
	if _, isErr := call(t, cs, "add_custom_tool", map[string]any{"key": "myscan", "kind": "command"}); !isErr {
		t.Fatal("add_custom_tool without exec should error")
	}
	out, isErr := call(t, cs, "add_custom_tool", map[string]any{
		"key": "myscan", "kind": "command", "description": "run x",
		"exec": map[string]any{"command": "echo hi"},
	})
	if isErr {
		t.Fatal(out)
	}
	b := f.body("POST /api/tools/custom")
	if !strings.Contains(b, `"key":"myscan"`) || !strings.Contains(b, `"command":"echo hi"`) || !strings.Contains(b, `"enabled":true`) {
		t.Fatalf("custom tool body = %q", b)
	}
}

func TestResources(t *testing.T) {
	_, cs := newSession(t) // resources need no mode
	ctx := context.Background()

	lr, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range lr.Resources {
		got[r.URI] = true
	}
	for _, want := range []string{"artex://report", "artex://findings", "artex://tasks"} {
		if !got[want] {
			t.Fatalf("missing resource %s (have %v)", want, got)
		}
	}

	lt, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lt.ResourceTemplates) == 0 || lt.ResourceTemplates[0].URITemplate != "artex://findings/{id}" {
		t.Fatalf("missing finding template: %+v", lt.ResourceTemplates)
	}

	// static resource returns the report markdown.
	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "artex://report"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rr.Contents) != 1 || !strings.Contains(rr.Contents[0].Text, "# Report") {
		t.Fatalf("report resource = %+v", rr.Contents)
	}

	// templated resource resolves {id} to a single finding.
	fr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "artex://findings/10"})
	if err != nil {
		t.Fatal(err)
	}
	if fr.Contents[0].MIMEType != "application/json" || !strings.Contains(fr.Contents[0].Text, `"id": "10"`) {
		t.Fatalf("finding resource = %+v", fr.Contents)
	}
}

func TestPrompts(t *testing.T) {
	_, cs := newSession(t)
	ctx := context.Background()

	lp, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range lp.Prompts {
		names[p.Name] = true
	}
	for _, want := range []string{"triage_findings", "summarize_report", "investigate_finding"} {
		if !names[want] {
			t.Fatalf("missing prompt %s (have %v)", want, names)
		}
	}

	// investigate_finding inlines the id into its steps.
	gp, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "investigate_finding", Arguments: map[string]string{"id": "10"}})
	if err != nil {
		t.Fatal(err)
	}
	tc, ok := gp.Messages[0].Content.(*mcp.TextContent)
	if !ok || !strings.Contains(tc.Text, "get_finding(10)") {
		t.Fatalf("investigate prompt = %+v", gp.Messages)
	}

	// triage_findings reflects the task scope argument.
	gp, err = cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "triage_findings", Arguments: map[string]string{"task": "2"}})
	if err != nil {
		t.Fatal(err)
	}
	tc, _ = gp.Messages[0].Content.(*mcp.TextContent)
	if !strings.Contains(tc.Text, "for task 2") || !strings.Contains(tc.Text, "(task=2)") {
		t.Fatalf("triage prompt = %q", tc.Text)
	}
}

func TestDeleteObjectsDoubleGate(t *testing.T) {
	// without the flag, none of the new deletes exist.
	_, cs := newSession(t, config.ModeConverse, config.ModeAdmin)
	res, _ := cs.ListTools(context.Background(), nil)
	for _, tool := range res.Tools {
		switch tool.Name {
		case "delete_conversation", "delete_notify_channel", "delete_llm_profile", "delete_custom_tool":
			t.Fatalf("%s must not appear without ARTEX_ALLOW_DESTRUCTIVE", tool.Name)
		}
	}

	f, cs := newSession(t, "destructive")

	// id-based delete: wrong confirm refused, matching confirm sent.
	if _, isErr := call(t, cs, "delete_conversation", map[string]any{"id": "c1", "confirm": "no"}); !isErr {
		t.Fatal("delete_conversation wrong confirm should be refused")
	}
	if f.body("DELETE /api/conversations/c1") != "" {
		t.Fatal("nothing should be sent on a failed confirm")
	}
	if out, isErr := call(t, cs, "delete_conversation", map[string]any{"id": "c1", "confirm": "c1"}); isErr {
		t.Fatal(out)
	}

	// key-based delete: confirm must equal the key.
	if _, isErr := call(t, cs, "delete_custom_tool", map[string]any{"key": "myscan", "confirm": "nope"}); !isErr {
		t.Fatal("delete_custom_tool wrong confirm should be refused")
	}
	out, isErr := call(t, cs, "delete_custom_tool", map[string]any{"key": "myscan", "confirm": "myscan"})
	if isErr {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"deleted": true`) {
		t.Fatalf("delete_custom_tool result = %s", out)
	}
}
