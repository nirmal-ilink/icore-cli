package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func mcpSession(t *testing.T, opts mcpOptions) *mcp.ClientSession {
	return mcpSessionWith(t, opts, nil)
}

// humanSays is a client whose user answers every confirmation prompt with yes (or no).
func humanSays(yes bool, asked *[]string) *mcp.ClientOptions {
	return &mcp.ClientOptions{ElicitationHandler: func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		*asked = append(*asked, r.Params.Message)
		if !yes {
			return &mcp.ElicitResult{Action: "decline"}, nil
		}
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, nil
	}}
}

func mcpSessionWith(t *testing.T, opts mcpOptions, copts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, opts, io.Discard)
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "icore-test", Version: "0"}, copts)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	out := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		out[tool.Name] = tool
	}
	return out
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	return cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
}

func resultText(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// normJSON decodes any JSON-able value into plain maps and slices for comparison.
func normJSON(t *testing.T, v any) any {
	t.Helper()
	var b []byte
	switch x := v.(type) {
	case string:
		b = []byte(x)
	case []byte:
		b = x
	default:
		var err error
		if b, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	return out
}

func TestMCPToolTiers(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	read := toolNames(t, mcpSession(t, mcpOptions{}))
	write := toolNames(t, mcpSession(t, mcpOptions{allowWrite: true}))
	all := toolNames(t, mcpSession(t, mcpOptions{allowDestructive: true}))
	infos := mcpToolInfos(&App{}, mcpOptions{})
	if len(all) != len(infos) {
		t.Fatalf("destructive server lists %d tools, catalog has %d", len(all), len(infos))
	}
	for _, info := range infos {
		_, inRead := read[info.Name]
		_, inWrite := write[info.Name]
		if inRead != (info.Tier == "read") {
			t.Errorf("%s (%s): offered without --allow-write = %v", info.Name, info.Tier, inRead)
		}
		if inWrite != (info.Tier != "destructive") {
			t.Errorf("%s (%s): offered with --allow-write = %v", info.Name, info.Tier, inWrite)
		}
		tool := all[info.Name]
		a := tool.Annotations
		if a == nil || a.ReadOnlyHint != (info.Tier == "read") || a.DestructiveHint == nil || *a.DestructiveHint != (info.Tier == "destructive") {
			t.Errorf("%s: annotations do not match tier %s: %+v", info.Name, info.Tier, a)
		}
		if a != nil && (a.OpenWorldHint == nil || *a.OpenWorldHint) {
			t.Errorf("%s: openWorldHint should be false", info.Name)
		}
		if tool.OutputSchema == nil {
			t.Errorf("%s: no output schema", info.Name)
		}
		in := normJSON(t, tool.InputSchema).(map[string]any)
		if in["additionalProperties"] != false {
			t.Errorf("%s: input schema allows unknown arguments", info.Name)
		}
		if !strings.HasPrefix(info.Name, "icore_") || len(info.Description) < 20 {
			t.Errorf("%s: name or description too thin", info.Name)
		}
	}
	for _, never := range []string{"icore_create_connector", "icore_delete_connector"} {
		if _, ok := all[never]; ok {
			t.Errorf("%s must not be offered over MCP", never)
		}
	}
	// The safe resolve tool must not accept the master-changing decisions.
	enum := normJSON(t, write["icore_resolve_pair"].InputSchema).(map[string]any)["properties"].(map[string]any)["decision"].(map[string]any)["enum"]
	if !reflect.DeepEqual(enum, []any{"confirmed", "deferred", "skipped"}) {
		t.Errorf("write-tier resolve offers %v", enum)
	}
}

func mcpFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	extra := map[string]string{
		"/api/me": `{"apiVersion":1,"email":"steward@example.com","displayName":"Steward","role":"Steward","pages":["match-review"],"canReviewMatches":true,"flags":{},"platform":"databricks","appVersion":"1.2.3","requestId":"req-me"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, ok := extra[r.URL.Path]
		if !ok {
			body, ok = fixtures[r.URL.Path]
		}
		if !ok || r.Method != http.MethodGet {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"Not found"}`)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestMCPMatchesCLIJSON: every read tool returns the same data as the CLI's --json for
// the same request (lists: the items of the page). The SDK also validates each result
// against the tool's output schema, so a schema mismatch fails here.
func TestMCPMatchesCLIJSON(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	cs := mcpSession(t, mcpOptions{})
	cases := []struct {
		tool  string
		args  map[string]any
		cli   []string
		field string // compare this field of the tool result
	}{
		{"icore_get_connector", map[string]any{"connector_id": "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"}, []string{"connector", "get", "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"}, ""},
		{"icore_list_connectors", nil, []string{"connector", "list"}, "items"},
		{"icore_list_runs", nil, []string{"run", "list"}, "items"},
		{"icore_get_run", map[string]any{"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, []string{"run", "get", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, ""},
		{"icore_get_run_logs", map[string]any{"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, []string{"run", "logs", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, "lines"},
		{"icore_list_entities", nil, []string{"entity", "list"}, "items"},
		{"icore_get_entity", map[string]any{"entity_id": "92237bcf"}, []string{"entity", "get", "92237bcf"}, ""},
		{"icore_list_golden_records", map[string]any{"entity_id": "92237bcf"}, []string{"golden", "list", "--entity", "92237bcf"}, "items"},
		{"icore_get_golden_record", map[string]any{"entity_id": "92237bcf", "record_id": "76d6eafd"}, []string{"golden", "get", "76d6eafd", "--entity", "92237bcf"}, ""},
		{"icore_list_pairs", nil, []string{"pair", "list"}, "items"},
		{"icore_get_pair", map[string]any{"pair_id": "CRM-0061::CRM-0062"}, []string{"pair", "get", "CRM-0061::CRM-0062"}, ""},
		{"icore_get_pair_verdict", map[string]any{"pair_id": "CRM-0061::CRM-0062"}, []string{"pair", "verdict", "CRM-0061::CRM-0062"}, ""},
		{"icore_review_stats", nil, []string{"review", "stats"}, ""},
		{"icore_search_audit", nil, []string{"audit", "list"}, "items"},
		{"icore_list_domains", nil, []string{"domain", "list"}, "domains"},
		{"icore_get_metrics", map[string]any{"metrics": []any{"kpi-records"}}, []string{"metrics", "--metric", "kpi-records"}, ""},
	}
	for _, c := range cases {
		res, err := callTool(t, cs, c.tool, c.args)
		if err != nil {
			t.Errorf("%s: protocol error: %v", c.tool, err)
			continue
		}
		if res.IsError {
			t.Errorf("%s: tool error: %s", c.tool, resultText(res))
			continue
		}
		got := normJSON(t, res.StructuredContent)
		if text := normJSON(t, resultText(res)); !reflect.DeepEqual(text, got) {
			t.Errorf("%s: text content differs from structured content", c.tool)
		}
		if c.field != "" {
			got = got.(map[string]any)[c.field]
		}
		code, out, errOut := runWith(t, "", append(c.cli, "--json")...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", c.cli, code, errOut)
		}
		if want := normJSON(t, out); !reflect.DeepEqual(got, want) {
			t.Errorf("%s differs from icore %s --json\n got: %v\nwant: %v", c.tool, strings.Join(c.cli, " "), got, want)
		}
	}

	res, err := callTool(t, cs, "icore_whoami", nil)
	if err != nil || res.IsError {
		t.Fatalf("whoami: %v %s", err, resultText(res))
	}
	who := normJSON(t, res.StructuredContent).(map[string]any)
	if who["role"] != "Steward" || who["write_tools_enabled"] != false || who["destructive_tools_enabled"] != false || who["app_url"] != srv.URL {
		t.Errorf("whoami: %v", who)
	}
}

func TestMCPPagingAndErrors(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	cs := mcpSession(t, mcpOptions{})

	res, err := callTool(t, cs, "icore_list_connectors", map[string]any{"limit": 1})
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	page := normJSON(t, res.StructuredContent).(map[string]any)
	if page["total"] != 1.0 || page["page"] != 1.0 || page["limit"] != 1.0 || page["next_page"] != nil {
		t.Errorf("page: %v", page)
	}

	// iCORE's 404 becomes a tool error carrying the CLI's JSON error object.
	res, err = callTool(t, cs, "icore_get_entity", map[string]any{"entity_id": "missing"})
	if err != nil || !res.IsError {
		t.Fatalf("want a tool error, got %v %v", err, res)
	}
	e := normJSON(t, resultText(res)).(map[string]any)["error"].(map[string]any)
	if e["code"] != "not_found" || e["exit_code"] != 4.0 {
		t.Errorf("error: %v", e)
	}

	// Arguments outside the schema are refused before anything is sent.
	for name, args := range map[string]map[string]any{
		"icore_get_entity":        {"entity_id": "../etc"},
		"icore_list_pairs":        {"category": "everything"},
		"icore_list_runs":         {"limit": 1000},
		"icore_get_pair":          {"pair_id": "no-separator"},
		"icore_search_audit":      {"since": "yesterday"},
		"icore_get_run":           {"run_id": "r1", "extra": true},
		"icore_get_run_logs":      {"run_id": ".."},
		"icore_get_golden_record": {"entity_id": ".", "record_id": "x"},
	} {
		res, err := callTool(t, cs, name, args)
		if err == nil && (res == nil || !res.IsError) {
			t.Errorf("%s %v: accepted", name, args)
		}
	}

	// Tools the server was not started with do not exist.
	if res, err := callTool(t, cs, "icore_start_run", map[string]any{"connector_id": "c1"}); err == nil && !res.IsError {
		t.Error("icore_start_run ran on a read-only server")
	}
}

func TestMCPNotSignedIn(t *testing.T) {
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	t.Setenv("ICORE_APP_URL", "https://icore-1.azure.databricksapps.com")
	t.Setenv("ICORE_HOST", "https://adb-1.1.azuredatabricks.net")
	t.Setenv("ICORE_CREDENTIAL_STORE", "file")
	t.Setenv("ICORE_TOKEN", "")
	cs := mcpSession(t, mcpOptions{})
	res, err := callTool(t, cs, "icore_whoami", nil)
	if err != nil || !res.IsError {
		t.Fatalf("want a tool error: %v", err)
	}
	e := normJSON(t, resultText(res)).(map[string]any)["error"].(map[string]any)
	if e["code"] != "auth" || !strings.Contains(e["hint"].(string), "icore auth login") {
		t.Errorf("error: %v", e)
	}
}

// writeRecorder fakes iCORE's write endpoints and records what was sent.
type writeRecorder struct {
	mu        sync.Mutex
	calls     []string
	lastNotes string
	userAgent string
}

func (w *writeRecorder) add(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, s)
}

func (w *writeRecorder) list() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.calls...)
}

func writeServer(t *testing.T) (*httptest.Server, *writeRecorder) {
	t.Helper()
	rec := &writeRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/pipeline":
			rec.add("start " + body["connectionId"].(string))
			io.WriteString(w, `{"runId":"r9","jobRunId":42}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/pipeline/r1":
			rec.add("cancel r1")
			io.WriteString(w, `{"success":true,"alreadyTerminal":false}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/pipeline/r1":
			io.WriteString(w, `{"run":{"run_id":"r1","status":"running","connection_id":"c1","entity_name":"Smoke"},"stages":[]}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/resolve"):
			rec.mu.Lock()
			rec.lastNotes, _ = body["notes"].(string)
			rec.userAgent = r.Header.Get("User-Agent")
			rec.mu.Unlock()
			rec.add("resolve " + body["decision"].(string))
			io.WriteString(w, `{"pairId":"a::b","decision":"`+body["decision"].(string)+`","runId":"r1","queueItemId":null,"decisionId":"d1","supersededDecisionId":null}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/review-queue/bulk":
			rec.add("bulk " + body["action"].(string))
			switch body["action"] {
			case "preview":
				io.WriteString(w, `{"matched":3,"alreadyDecided":1,"maxItems":5000}`)
			case "apply":
				if body["expectedCount"] != 3.0 {
					w.WriteHeader(409)
					io.WriteString(w, `{"error":"count changed"}`)
					return
				}
				io.WriteString(w, `{"written":3,"superseded":1,"decision":"rejected","requestId":"q1"}`)
			}
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"Not found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func TestMCPWriteGuards(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)

	w := mcpSession(t, mcpOptions{allowWrite: true})
	if res, err := callTool(t, w, "icore_start_run", map[string]any{"connector_id": "c1", "stages": []any{"ingestion"}}); err != nil || res.IsError {
		t.Fatalf("start: %v %s", err, resultText(res))
	}
	if res, _ := callTool(t, w, "icore_start_run", map[string]any{"connector_id": "c1", "stages": []any{"publish"}}); res == nil || !res.IsError {
		t.Error("unknown stage accepted")
	}
	if res, err := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "confirmed"}); err != nil || res.IsError {
		t.Fatalf("resolve: %v %s", err, resultText(res))
	}
	if res, _ := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "rejected", "confirm": true}); res == nil || !res.IsError {
		t.Error("write tier recorded a rejected decision")
	}

	rec.mu.Lock()
	if rec.lastNotes != "[via icore mcp]" || !strings.HasSuffix(rec.userAgent, " (mcp)") {
		t.Errorf("agent calls are not marked: notes %q, user agent %q", rec.lastNotes, rec.userAgent)
	}
	rec.mu.Unlock()

	// A client that cannot ask its user gets no destructive call, confirm: true or not;
	// a user who says no stops it too. Neither reaches iCORE.
	var asked []string
	for name, copts := range map[string]*mcp.ClientOptions{"no prompt": nil, "user says no": humanSays(false, &asked)} {
		nd := mcpSessionWith(t, mcpOptions{allowDestructive: true}, copts)
		for _, call := range []struct {
			tool string
			args map[string]any
		}{
			{"icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged", "confirm": true}},
			{"icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}},
			{"icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}},
			{"icore_bulk_undo", map[string]any{"request_id": "q1", "run_id": "r1", "confirm": true}},
		} {
			if res, err := callTool(t, nd, call.tool, call.args); err == nil && !res.IsError {
				t.Errorf("%s: %s went through", name, call.tool)
			}
		}
	}
	if len(asked) != 4 {
		t.Errorf("the declining user was asked %d times, want 4", len(asked))
	}

	asked = nil
	d := mcpSessionWith(t, mcpOptions{allowDestructive: true}, humanSays(true, &asked))
	if res, _ := callTool(t, d, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged"}); res == nil || !res.IsError || !strings.Contains(resultText(res), "confirm: true") {
		t.Errorf("merged without confirm: %v", resultText(res))
	}
	if res, err := callTool(t, d, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("merged with confirm: %v %s", err, resultText(res))
	}
	for _, args := range []map[string]any{{"run_id": "r1"}, {"run_id": "r1", "confirm": false}} {
		if res, _ := callTool(t, d, "icore_cancel_run", args); res == nil || !res.IsError {
			t.Errorf("cancel %v accepted", args)
		}
	}
	if res, err := callTool(t, d, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("cancel: %v %s", err, resultText(res))
	}
	// Bulk: no scope, then a stale count (preview only, no apply), then the real thing.
	if res, _ := callTool(t, d, "icore_bulk_decision", map[string]any{"category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}); res == nil || !res.IsError {
		t.Error("bulk without a scope accepted")
	}
	res, _ := callTool(t, d, "icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 2, "confirm": true})
	if res == nil || !res.IsError || !strings.Contains(resultText(res), `"conflict"`) {
		t.Errorf("stale count: %s", resultText(res))
	}
	if res, err := callTool(t, d, "icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}); err != nil || res.IsError {
		t.Fatalf("bulk: %v %s", err, resultText(res))
	}

	// Bulk calls preview (a read) before asking and again after the answer, so the
	// count is re-checked once the user has answered. Refused calls never apply.
	want := []string{"start c1", "resolve confirmed", "bulk preview", "bulk preview", "bulk preview",
		"resolve merged", "cancel r1", "bulk preview", "bulk preview", "bulk preview", "bulk apply"}
	if got := rec.list(); !reflect.DeepEqual(got, want) {
		t.Errorf("iCORE saw %v\nwant %v", got, want)
	}
	if len(asked) != 3 || !strings.Contains(asked[2], `"rejected" on 3 match pairs`) {
		t.Errorf("the user was asked: %q", asked)
	}
}

func TestMCPWriteLimit(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)
	w := mcpSession(t, mcpOptions{allowWrite: true, writeLimit: 2})
	for i := 0; i < 3; i++ {
		res, err := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "skipped"})
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 && res.IsError {
			t.Fatalf("call %d: %s", i, resultText(res))
		}
		if i == 2 && (!res.IsError || !strings.Contains(resultText(res), `"retryable"`)) {
			t.Errorf("third write: %s", resultText(res))
		}
	}
	if n := len(rec.list()); n != 2 {
		t.Errorf("iCORE saw %d writes", n)
	}
	var b writeBudget
	b.limit = 1
	now := time.Now()
	if b.take(now) != nil || b.take(now.Add(time.Minute)) == nil || b.take(now.Add(writeWindow+time.Second)) != nil {
		t.Error("budget window")
	}
}

func TestMCPDomainScope(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	t.Setenv("ICORE_DOMAINS", "banking") // the fixtures are healthcare
	cs := mcpSession(t, mcpOptions{})
	for tool, args := range map[string]map[string]any{
		"icore_get_connector":       {"connector_id": "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"},
		"icore_get_entity":          {"entity_id": "92237bcf"},
		"icore_list_golden_records": {"entity_id": "92237bcf"},
		"icore_get_golden_record":   {"entity_id": "92237bcf", "record_id": "76d6eafd"},
		"icore_get_pair":            {"pair_id": "CRM-0061::CRM-0062"},
		"icore_get_pair_verdict":    {"pair_id": "CRM-0061::CRM-0062"},
		"icore_get_run":             {"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"},
	} {
		res, err := callTool(t, cs, tool, args)
		// The run's connector is not in the fixtures: refused as not found, which is
		// also what an unknown domain gets.
		if tool == "icore_get_run" && err == nil && res.IsError && strings.Contains(resultText(res), `"not_found"`) {
			continue
		}
		if err != nil || !res.IsError || !strings.Contains(resultText(res), "outside this server's domain scope") {
			t.Errorf("%s: %v %s", tool, err, resultText(res))
		}
	}
	t.Setenv("ICORE_DOMAINS", "healthcare")
	cs = mcpSession(t, mcpOptions{})
	if res, err := callTool(t, cs, "icore_get_entity", map[string]any{"entity_id": "92237bcf"}); err != nil || res.IsError {
		t.Errorf("in scope: %v %s", err, resultText(res))
	}
}

func TestMCPCleanResult(t *testing.T) {
	pat := "da" + "pi" + strings.Repeat("0a1b", 8)
	type rec struct {
		Name  string          `json:"name"`
		Extra json.RawMessage `json:"extra"`
	}
	in := rec{Name: "Saint" + string(rune(0x202e)) + "Luke" + string(rune(0xE0041)) + "s" + string(rune(0x200b)) + " token " + pat, Extra: json.RawMessage(`{"note":"ok` + string(rune(0x2028)) + `bye"}`)}
	out, err := cleanResult(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "SaintLukes token [REDACTED]" || string(out.Extra) != `{"note":"okbye"}` {
		t.Errorf("cleaned: %q %s", out.Name, out.Extra)
	}
	big := rec{Name: strings.Repeat("x", maxToolResult)}
	if _, err := cleanResult(big); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("oversized result: %v", err)
	}
}

func TestMCPHTTPGuard(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := mcpHTTPGuard("s3cret-token-0123456789abcdef0123", next)
	for _, c := range []struct {
		path, auth, origin string
		want               int
	}{
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "", 299},
		{"/mcp", "", "", 401},
		{"/mcp", "Bearer wrong", "", 401},
		{"/mcp", "bearer s3cret-token-0123456789abcdef0123", "", 401},
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "https://evil.example", 403},
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "null", 403},
		{"/other", "Bearer s3cret-token-0123456789abcdef0123", "", 404},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765"+c.path, nil)
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
	for addr, ok := range map[string]bool{"127.0.0.1:8765": true, "localhost:0": true, "[::1]:9": true,
		"0.0.0.0:8765": false, ":8765": false, "10.0.0.5:80": false, "example.com:80": false, "8765": false} {
		if _, err := loopbackAddr(addr); (err == nil) != ok {
			t.Errorf("loopbackAddr(%q) err=%v", addr, err)
		}
	}
	t.Setenv("ICORE_MCP_TOKEN", "short")
	if _, _, err := mcpHTTPToken(); err == nil {
		t.Error("short ICORE_MCP_TOKEN accepted")
	}
	t.Setenv("ICORE_MCP_TOKEN", "")
	a, _, _ := mcpHTTPToken()
	b, _, _ := mcpHTTPToken()
	if len(a) != 64 || a == b {
		t.Errorf("random tokens: %q %q", a, b)
	}
}

func TestMCPHTTPServesEndToEnd(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, mcpOptions{}, io.Discard)
	h := mcpHTTPGuard("test-token-0123456789abcdef0123456789", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	hs := httptest.NewServer(h)
	t.Cleanup(hs.Close)

	hc := &http.Client{Transport: headerRT{"Authorization": "Bearer test-token-0123456789abcdef0123456789"}}
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: hs.URL + "/mcp", HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_list_domains"})
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	if _, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: hs.URL + "/mcp"}, nil); err == nil {
		t.Error("connected without the token")
	}
}

type headerRT map[string]string

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPInstallJSONMerge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude_desktop_config.json")
	os.WriteFile(path, []byte(`{"globalShortcut":"Ctrl+Space","mcpServers":{"other":{"command":"x","args":["y"]}}}`), 0o600)
	l := mcpLaunch{Name: "icore", Command: "/usr/local/bin/icore", Args: []string{"mcp", "serve"}}

	var res mcpInstallResult
	if err := installJSONServer(path, l, true, false, &res); err != nil || !res.Changed {
		t.Fatalf("dry run: %v %+v", err, res)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "icore") {
		t.Fatal("dry run wrote the file")
	}
	res = mcpInstallResult{}
	if err := installJSONServer(path, l, false, false, &res); err != nil || !res.Changed || res.Backup == "" {
		t.Fatalf("install: %v %+v", err, res)
	}
	var doc map[string]any
	b, _ := os.ReadFile(path)
	json.Unmarshal(b, &doc)
	servers := doc["mcpServers"].(map[string]any)
	if doc["globalShortcut"] != "Ctrl+Space" || servers["other"] == nil || servers["icore"] == nil {
		t.Errorf("merge lost data: %s", b)
	}
	if old, _ := os.ReadFile(res.Backup); !strings.Contains(string(old), "other") || strings.Contains(string(old), "icore") {
		t.Errorf("backup: %s", old)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode changed to %v", fi.Mode().Perm())
		}
	}
	res = mcpInstallResult{}
	if err := installJSONServer(path, l, false, false, &res); err != nil || res.Changed {
		t.Errorf("second install should be a no-op: %v %+v", err, res)
	}
	l2 := l
	l2.Args = []string{"mcp", "serve", "--allow-write"}
	if err := installJSONServer(path, l2, false, false, &mcpInstallResult{}); asError(err).Code != ExitConflict {
		t.Errorf("different entry without --force: %v", err)
	}
	if err := installJSONServer(path, l2, false, true, &mcpInstallResult{}); err != nil {
		t.Errorf("--force: %v", err)
	}

	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"mcpServers": {`), 0o600)
	if err := installJSONServer(bad, l, false, false, &mcpInstallResult{}); err == nil {
		t.Error("invalid JSON was overwritten")
	}
	fresh := filepath.Join(dir, "new", "c.json")
	if err := installJSONServer(fresh, l, false, false, &mcpInstallResult{}); err != nil {
		t.Errorf("new file: %v", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.json")
		os.Symlink(path, link)
		if err := installJSONServer(link, l, false, true, &mcpInstallResult{}); err == nil {
			t.Error("wrote through a symlink")
		}
	}
}

func TestMCPInstallCodexAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	orig := "# my settings\nmodel = \"o4\"\n\n[mcp_servers.other]\ncommand = \"x\"\n"
	os.WriteFile(path, []byte(orig), 0o600)
	l := mcpLaunch{Name: "icore", Command: `C:\Program Files\icore\icore.exe`, Args: []string{"mcp", "serve"}}
	res := mcpInstallResult{}
	if err := installCodex(path, l, false, false, &res); err != nil || !res.Changed {
		t.Fatalf("%v %+v", err, res)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), orig) || !strings.Contains(string(b), "[mcp_servers.icore]\ncommand = \"C:\\\\Program Files\\\\icore\\\\icore.exe\"\nargs = [\"mcp\", \"serve\"]\n") {
		t.Errorf("file:\n%s", b)
	}
	if err := installCodex(path, l, false, false, &mcpInstallResult{}); err != nil {
		t.Errorf("same entry again: %v", err)
	}
	l.Args = append(l.Args, "--allow-write")
	if err := installCodex(path, l, false, true, &mcpInstallResult{}); asError(err).Code != ExitConflict {
		t.Errorf("existing table must not be rewritten: %v", err)
	}
}

func TestMCPClientSnippets(t *testing.T) {
	l := mcpLaunch{Name: "icore", Command: "/opt/homebrew/bin/icore", Args: []string{"mcp", "serve", "--profile", "it's"}}
	for _, c := range mcpClients {
		cfg, err := clientConfig(c.name, l)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(cfg.Snippet, "/opt/homebrew/bin/icore") || cfg.Docs == "" {
			t.Errorf("%s: %+v", c.name, cfg)
		}
		if strings.HasPrefix(cfg.Snippet, "{") {
			normJSON(t, cfg.Snippet)
		}
	}
	words := []string{"claude", "mcp", "add", "--", "/opt/homebrew/bin/icore", "--profile", "it's"}
	if got := shellJoin(words, false); got != `claude mcp add -- /opt/homebrew/bin/icore --profile 'it'\''s'` {
		t.Errorf("posix: %s", got)
	}
	if got := shellJoin(words, true); got != `claude mcp add -- /opt/homebrew/bin/icore --profile 'it''s'` {
		t.Errorf("powershell: %s", got)
	}
	if got := shellJoin([]string{`C:\Program Files\icore.exe`, "mcp"}, true); got != `& 'C:\Program Files\icore.exe' mcp` {
		t.Errorf("powershell quoted command: %s", got)
	}
	if _, err := clientConfig("notepad", l); err == nil {
		t.Error("unknown client accepted")
	}
	for _, n := range []string{"icore", "icore-prod", "a_b", "9x"} {
		if checkServerName(n) != nil {
			t.Errorf("%q rejected", n)
		}
	}
	for _, n := range []string{"", "a b", "x;rm", "../x", "-h", "_x", strings.Repeat("a", 65)} {
		if checkServerName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestMCPToolsJSONListsEveryTool(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	code, out, errOut := runWith(t, "", "mcp", "tools", "--json")
	if code != 0 {
		t.Fatal(errOut)
	}
	var infos []mcpToolInfo
	if err := json.Unmarshal([]byte(out), &infos); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	enabled := 0
	for _, i := range infos {
		names = append(names, i.Name)
		if i.Enabled {
			enabled++
		}
	}
	if !sort.SliceIsSorted(infos, func(a, b int) bool { return tierRank(infos[a].Tier) < tierRank(infos[b].Tier) }) || enabled != 18 || len(infos) != 25 {
		t.Errorf("%d tools, %d enabled: %v", len(infos), enabled, names)
	}
}

func TestMCPInstallJSONKeepsOrderAndValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	orig := `{"zeta":1,"big":12345678901234567890,"html":"<a&b>","mcpServers":{"other":{"command":"x"}},"alpha":true}`
	os.WriteFile(path, []byte(orig), 0o600)
	l := mcpLaunch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve"}}
	if err := installJSONServer(path, l, false, false, &mcpInstallResult{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	for _, want := range []string{"12345678901234567890", `"<a&b>"`} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %s:\n%s", want, got)
		}
	}
	order := []string{`"zeta"`, `"big"`, `"html"`, `"mcpServers"`, `"other"`, `"icore"`, `"alpha"`}
	last := -1
	for _, k := range order {
		i := strings.Index(got, k)
		if i < last {
			t.Errorf("key order changed at %s:\n%s", k, got)
		}
		last = i
	}
	nullFile := filepath.Join(t.TempDir(), "n.json")
	os.WriteFile(nullFile, []byte("null\n"), 0o600)
	if err := installJSONServer(nullFile, l, false, false, &mcpInstallResult{}); err != nil {
		t.Errorf("null document: %v", err)
	}
	for _, bad := range []string{`[1]`, `{"a":1} {"b":2}`, `{"mcpServers":[]}`} {
		f := filepath.Join(t.TempDir(), "b.json")
		os.WriteFile(f, []byte(bad), 0o600)
		if err := installJSONServer(f, l, false, false, &mcpInstallResult{}); err == nil {
			t.Errorf("%s was edited", bad)
		}
	}
}

func TestMCPInstallCodexFindsAnyForm(t *testing.T) {
	l := mcpLaunch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve"}}
	for _, existing := range []string{
		"[mcp_servers.icore] # mine\ncommand = \"other\"\n",
		"[ mcp_servers.icore ]\ncommand = \"other\"\n",
		"[mcp_servers]\nicore = { command = \"other\" }\n",
		"mcp_servers.icore.command = \"other\"\n",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(path, []byte(existing), 0o600)
		if err := installCodex(path, l, false, false, &mcpInstallResult{}); asError(err).Code != ExitConflict {
			t.Errorf("%q: %v", existing, err)
		}
		if b, _ := os.ReadFile(path); string(b) != existing {
			t.Errorf("%q was changed", existing)
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte("this is = = not toml"), 0o600)
	if err := installCodex(path, l, false, false, &mcpInstallResult{}); err == nil {
		t.Error("invalid TOML was edited")
	}
}

func TestMCPInstallPrunesBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.json")
	for i := 0; i < keepBackups+3; i++ {
		os.WriteFile(path, []byte(fmt.Sprintf(`{"n":%d}`, i)), 0o600)
		l := mcpLaunch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve", fmt.Sprint(i)}}
		if err := installJSONServer(path, l, false, true, &mcpInstallResult{}); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := filepath.Glob(path + ".bak-*")
	if len(m) != keepBackups {
		t.Errorf("%d backups kept, want %d", len(m), keepBackups)
	}
}

func TestMCPLaunchPinsProfile(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	code, out, errOut := runWith(t, "", "mcp", "config", "codex", "--json")
	if code != 0 || !strings.Contains(out, `--profile`) || !strings.Contains(out, `default`) {
		t.Errorf("exit %d %s %s", code, out, errOut)
	}
	if code, _, _ := runWith(t, "", "mcp", "serve", "--write-limit", "0"); code != ExitUsage {
		t.Errorf("--write-limit 0: exit %d", code)
	}
}

// TestMCPConfirmOnLegacyProtocol: before protocol 2026-07-28 the server asks inside
// the call (elicitation/create) instead of returning an input-required result.
func TestMCPConfirmOnLegacyProtocol(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)
	mcpProtocolVersions = []string{"2025-11-25"}
	t.Cleanup(func() { mcpProtocolVersions = nil })
	var asked []string
	d := mcpSessionWith(t, mcpOptions{allowDestructive: true}, humanSays(true, &asked))
	if res, err := callTool(t, d, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("cancel: %v %s", err, resultText(res))
	}
	no := mcpSessionWith(t, mcpOptions{allowDestructive: true}, humanSays(false, &asked))
	if res, err := callTool(t, no, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || !res.IsError {
		t.Fatalf("declined cancel: %v", err)
	}
	none := mcpSessionWith(t, mcpOptions{allowDestructive: true}, nil)
	if res, err := callTool(t, none, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || !res.IsError || !strings.Contains(resultText(res), "cannot ask you") {
		t.Fatalf("no prompt: %v %s", err, resultText(res))
	}
	if len(asked) != 2 || !reflect.DeepEqual(rec.list(), []string{"cancel r1"}) {
		t.Errorf("asked %q, iCORE saw %v", asked, rec.list())
	}
}

// TestMCPConfirmationIsBoundToTheCall: an answer counts once, for the exact call it
// was asked about, and only for a few minutes.
func TestMCPConfirmationIsBoundToTheCall(t *testing.T) {
	mk := func(args string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "icore_cancel_run", Arguments: json.RawMessage(args)}}
	}
	now := time.Now()
	st := newCallState(mk(`{"run_id":"r1","confirm":true}`), now)
	if err := spendCallState(mk(`{"run_id":"r2","confirm":true}`), st, now); err == nil {
		t.Error("an answer for r1 approved r2")
	}
	if err := spendCallState(mk(`{"confirm":true, "run_id":"r1"}`), st, now.Add(confirmTTL+time.Second)); err == nil {
		t.Error("an expired answer was accepted")
	}
	if err := spendCallState(mk(`{"confirm":true, "run_id":"r1"}`), st, now); err != nil {
		t.Errorf("the answer for this call (reformatted arguments): %v", err)
	}
	if err := spendCallState(mk(`{"run_id":"r1","confirm":true}`), st, now); err == nil {
		t.Error("an answer was used twice")
	}
	if err := spendCallState(mk(`{"run_id":"r1","confirm":true}`), "garbage", now); err == nil {
		t.Error("a forged state was accepted")
	}
}

func TestMCPScopedServerHidesOtherDomains(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	t.Setenv("ICORE_DOMAINS", "banking")
	cs := mcpSession(t, mcpOptions{})
	if res, err := callTool(t, cs, "icore_search_audit", nil); err != nil || !res.IsError {
		t.Error("a domain-scoped server returned the whole audit log")
	}
	res, err := callTool(t, cs, "icore_list_domains", nil)
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	if d := normJSON(t, res.StructuredContent).(map[string]any)["domains"].([]any); len(d) != 0 {
		t.Errorf("healthcare listed on a banking server: %v", d)
	}
}

func TestMCPWhoamiReportsConfirmPrompt(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	var asked []string
	for _, c := range []struct {
		copts *mcp.ClientOptions
		want  bool
	}{{nil, false}, {humanSays(true, &asked), true}} {
		cs := mcpSessionWith(t, mcpOptions{}, c.copts)
		res, err := callTool(t, cs, "icore_whoami", nil)
		if err != nil || res.IsError {
			t.Fatalf("%v %s", err, resultText(res))
		}
		if got := normJSON(t, res.StructuredContent).(map[string]any)["client_can_confirm"]; got != c.want {
			t.Errorf("client_can_confirm = %v, want %v", got, c.want)
		}
	}
}

func TestMCPLogsClientAndConfirmCapability(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	var log strings.Builder
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, mcpOptions{}, &log)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	var asked []string
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "probe-client", Version: "9.9"}, humanSays(true, &asked)).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs.Close()
	if !strings.Contains(log.String(), "probe-client 9.9 connected") || !strings.Contains(log.String(), "confirmation prompt: yes") {
		t.Errorf("log: %q", log.String())
	}
}
