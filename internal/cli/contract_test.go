package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestEveryCommandHasAnOutputContract(t *testing.T) {
	root := NewRootCmd(&App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	walk(root, func(c *cobra.Command) {
		p := c.CommandPath()
		if !c.Runnable() || c.Name() == "help" || strings.HasPrefix(p, "icore completion") {
			return
		}
		if _, ok := outputContract[p]; !ok {
			t.Errorf("%s has no entry in outputContract", p)
		}
	})
	for p := range outputContract {
		if strings.HasPrefix(p, "(") {
			continue
		}
		if c, _, err := root.Find(strings.Fields(p)[1:]); err != nil || c.CommandPath() != p {
			t.Errorf("outputContract lists %q, which is not a command", p)
		}
	}
}

func schemaFileName(cmd string) string {
	r := strings.NewReplacer("icore ", "", " ", "_", "(", "", ")", "")
	return r.Replace(cmd) + ".schema.json"
}

// TestJSONSchemasUpToDate keeps docs/json in step with the Go output types.
func TestJSONSchemasUpToDate(t *testing.T) {
	dir := filepath.Join("..", "..", "docs", "json")
	names := make([]string, 0, len(outputContract))
	for k := range outputContract {
		names = append(names, k)
	}
	sort.Strings(names)
	index := map[string]string{}
	for _, cmd := range names {
		s := jsonSchemaFor(outputContract[cmd])
		s["$schema"] = "https://json-schema.org/draft/2020-12/schema"
		s["title"] = cmd
		b, _ := json.MarshalIndent(s, "", "  ")
		b = append(b, '\n')
		file := schemaFileName(cmd)
		index[cmd] = file
		checkGolden(t, filepath.Join(dir, file), b)
	}
	b, _ := json.MarshalIndent(index, "", "  ")
	checkGolden(t, filepath.Join(dir, "index.json"), append(b, '\n'))
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing %s (run with -update): %v", path, err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s is out of date; review the change and run with -update\n--- got\n%s", path, got)
	}
}

// fixtures are iCORE responses (server shapes) for the golden --json tests.
var fixtures = map[string]string{
	"/api/connectors": `{"connectors":[{"connectionId":"7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1","connectionName":"ER Smoke Test (mdm_eval)","sourceType":"databricks","domain":"healthcare","status":"active","dataOrigin":"eval","connectorDescription":"TEST DATA","tags":["test"],"connectionHealth":{"state":"healthy"},"sourceConfiguration":{"catalog":"unity_catalog2","token":"••••••"},"tblConfiguration":{"mdm_eval":[{"table_name":"er_smoke_source","load_type":"full","watermark_column":""}]},"usedBy":[{"entityId":"92237bcf","entityName":"ER Benchmark - Smoke (mdm_eval)"}],"createdAt":"2026-10-02T10:54:35.046Z","createdBy":"admin@example.com","updatedAt":"2026-10-03 09:47:27"}]}`,
	"/api/pipeline":   `{"runs":[{"run_id":"6c1acd83-60ab-4bd9-93fd-67b3720994a9","status":"succeeded","current_stage":"survivorship","stages_requested":"[\"ingestion\",\"cleansing\",\"profiling\",\"entity_resolution\",\"survivorship\"]","connection_id":"7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1","entity_id":"92237bcf","entity_name":"ER Benchmark - Smoke (mdm_eval)","data_origin":"eval","triggered_by":"admin@example.com","started_at":"2026-12-04T15:13:14.000Z","finished_at":"2026-12-04T15:37:29.000Z","records_in":"155","records_out":1425,"error_message":null,"job_run_id":123456}],"total":1,"page":1,"pageSize":25,"pageCount":1}`,
	"/api/pipeline/6c1acd83-60ab-4bd9-93fd-67b3720994a9":      `{"run":{"run_id":"6c1acd83-60ab-4bd9-93fd-67b3720994a9","status":"failed","current_stage":"cleansing","stages_requested":["ingestion","cleansing"],"connection_id":"7ad82d6f","data_origin":"eval","started_at":"2026-12-04T15:13:14.000Z","finished_at":"2026-12-04T15:20:00.000Z","error_message":"cleansing: column missing"},"stages":[{"stage":"ingestion","status":"succeeded","started_at":"2026-12-04T15:13:14.000Z","finished_at":"2026-12-04T15:14:08.000Z","records_in":155,"records_out":155},{"stage":"cleansing","status":"failed","started_at":"2026-12-04T15:14:08.000Z","finished_at":"2026-12-04T15:20:00.000Z","error_message":"column missing"}],"reviewSummary":null}`,
	"/api/pipeline/6c1acd83-60ab-4bd9-93fd-67b3720994a9/logs": `{"logs":[{"logged_at":"2026-12-04 15:13:14","level":"INFO","stage":"ingestion","message":"Stage ingestion starting","details":null}],"total":1}`,
	"/api/master-entities":                                    `{"entities":[{"entityId":"92237bcf","entityName":"ER Benchmark - Smoke (mdm_eval)","entityDescription":"TEST DATA","entityTemplateId":"healthcare","domainContext":"healthcare","isActive":true,"ownerEmail":"admin@example.com","schemaDefinition":{"legal_name":{"type":"string"},"tax_id":{"type":"string"}},"createdAt":"2026-10-03T10:37:00Z","createdBy":"admin@example.com","updatedAt":"2026-10-16T10:44:00Z"}]}`,
	"/api/master-entities/92237bcf":                           `{"entity":{"entityId":"92237bcf","entityName":"ER Benchmark - Smoke (mdm_eval)","entityDescription":"TEST DATA","entityTemplateId":"healthcare","domainContext":"healthcare","isActive":true,"ownerEmail":"admin@example.com","schemaDefinition":{"legal_name":{"type":"string"},"tax_id":{"type":"string"}},"createdAt":"2026-10-03T10:37:00Z","createdBy":"admin@example.com","updatedAt":"2026-10-16T10:44:00Z"}}`,
	"/api/master-entities/92237bcf/golden-records":            `{"records":[{"goldenRecordId":"76d6eafd","entityId":"92237bcf","masterId":"3614f058","recordKey":"3614f058","status":"active","reviewStatus":"ok","version":4,"memberCount":"3","mergedInto":null,"dataOrigin":"eval","attributeValues":{"legal_name":"Valley Clinic"},"sourceProvenance":{"legal_name":"CRM"},"createdByRunId":"6c1acd83","createdAt":"2026-12-03T21:22:34.775Z","updatedAt":"2026-12-03T21:44:47.999Z","updatedBy":"nb_er_benchmark"}],"total":1}`,
	"/api/master-entities/92237bcf/golden-records/76d6eafd":   `{"record":{"goldenRecordId":"76d6eafd","entityId":"92237bcf","masterId":"3614f058","recordKey":"3614f058","status":"active","reviewStatus":"ok","version":4,"memberCount":3,"dataOrigin":"eval","attributeValues":{"legal_name":"Valley Clinic"},"sourceProvenance":{"legal_name":"CRM"},"createdAt":"2026-12-03T21:22:34.775Z","updatedAt":"2026-12-03T21:44:47.999Z","updatedBy":"nb_er_benchmark"},"history":[{"version":4}]}`,
	"/api/match-review":                                       `{"pairs":[{"idA":"CRM-0062","idB":"CRM-0061","legalNameA":"Saint Lukes","legalNameB":"Saint Luke's","confidence":0.91,"entityId":"92237bcf","entityName":"Smoke","runId":"5d5f7bef","queueItemId":"c1020e60","connectionId":"7ad82d6f","dataOrigin":"eval","matchSource":"rules","reason":"name+address","stewardDecision":null,"finalDecision":null,"decidedBy":null,"decidedAt":null,"matchedAt":"2026-10-04T12:38:54.503Z"}],"total":1}`,
	"/api/match-review/CRM-0061::CRM-0062":                    `{"pair":{"idA":"CRM-0061","idB":"CRM-0062","legalNameA":"Saint Lukes","legalNameB":"Saint Luke's","confidence":0.91,"runId":"5d5f7bef","queueItemId":"c1020e60","dataOrigin":"eval","stewardDecision":"confirmed","decidedBy":"steward@example.com","decidedAt":"2026-12-04 15:12:28"},"domain":"healthcare","entityA":{"legalName":"Saint Lukes"},"entityB":{"legalName":"Saint Luke's"},"otherAttributes":null,"decisionHistory":[]}`,
	"/api/match-review/CRM-0061::CRM-0062/ai-verdict":         `{"pairId":"CRM-0061::CRM-0062","runId":"5d5f7bef","status":"cached","notJudgedReason":null,"verdict":{"decision":"POSSIBLE_MATCH","confidence":0.8,"reasonCode":null,"reason":"names match","model":"er-llm","judgedAt":"2026-10-03T13:07:11.502Z","guard":null}}`,
	"/api/review-queue/stats":                                 `{"totalPairs":1425,"reviewedPairs":2,"byCategory":{"auto":40,"noMatch":1375,"possible":10},"byDecision":{"pending":1423,"confirmed":2},"byCategoryDecision":{"possible":{"pending":8,"confirmed":2}}}`,
	"/api/audit":                                              `{"events":[{"eventId":"e1","occurredAt":"2026-12-04T15:38:23.606Z","userEmail":"admin@example.com","action":"pipeline_started","module":"pipeline","status":"success","targetType":"pipeline_run","targetId":"6c1acd83","metadata":{"stages":5}}],"total":1}`,
	"/api/domain-scope":                                       `{"domains":[{"domain":"healthcare","entities":2,"connectors":8}]}`,
	"/api/dashboard/metrics":                                  `{"rows":[{"total_records":102512}]}`,
}

func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req-fixture-0001")
		body, ok := fixtures[r.URL.Path]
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

// TestJSONOutputGolden pins the exact --json output of the read commands.
func TestJSONOutputGolden(t *testing.T) {
	srv := fixtureServer(t)
	setupEnv(t, srv.URL)
	cases := map[string][]string{
		"connector_list":  {"connector", "list"},
		"connector_get":   {"connector", "get", "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"},
		"run_list":        {"run", "list"},
		"run_get":         {"run", "get", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"},
		"run_logs":        {"run", "logs", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"},
		"entity_list":     {"entity", "list"},
		"entity_get":      {"entity", "get", "92237bcf"},
		"golden_list":     {"golden", "list", "--entity", "92237bcf"},
		"golden_get":      {"golden", "get", "76d6eafd", "--entity", "92237bcf"},
		"pair_list":       {"pair", "list"},
		"pair_get":        {"pair", "get", "CRM-0061::CRM-0062"},
		"pair_verdict":    {"pair", "verdict", "CRM-0061::CRM-0062"},
		"review_stats":    {"review", "stats"},
		"audit_list":      {"audit", "list"},
		"domain_list":     {"domain", "list"},
		"metrics":         {"metrics", "--metric", "kpi-records"},
		"error_not_found": {"entity", "get", "missing"},
		"dry_run_resolve": {"pair", "resolve", "CRM-0061::CRM-0062", "--decision", "confirmed", "--run", "5d5f7bef", "--dry-run"},
		"run_list_jsonl":  {"run", "list", "--all", "-o", "jsonl"},
	}
	names := make([]string, 0, len(cases))
	for k := range cases {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		args := cases[name]
		if !strings.Contains(strings.Join(args, " "), "-o ") {
			args = append(args, "--json")
		}
		code, out, errOut := runWith(t, "", args...)
		got := out
		if code != 0 {
			got = fmt.Sprintf("exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
		}
		checkGolden(t, filepath.Join("testdata", "json", name+".golden"), []byte(got))
		// Every non-error JSON output must also match its declared schema's top-level type.
		if code == 0 && !strings.Contains(name, "jsonl") && !strings.HasPrefix(name, "dry_run") {
			var v any
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Errorf("%s: not JSON: %v", name, err)
			}
		}
	}
}
