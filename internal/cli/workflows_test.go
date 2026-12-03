package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// wfRoute is one response of the workflow stub. status 0 means 200.
type wfRoute struct {
	status int
	body   string
}

// wfFake is an AIDF stub that picks a response by "METHOD path" and records requests in order.
type wfFake struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []wfReq
}

type wfReq struct {
	key   string
	query url.Values
	body  string
}

func newWFFake(t *testing.T, routes map[string]wfRoute) *wfFake {
	t.Helper()
	f := &wfFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-key" {
			http.Error(w, `{"statusCode":401}`, http.StatusUnauthorized)
			return
		}
		key := r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, wfReq{key, r.URL.Query(), string(b)})
		f.mu.Unlock()
		rt, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if rt.status != 0 {
			w.WriteHeader(rt.status)
		}
		_, _ = w.Write([]byte(rt.body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *wfFake) last(key string) *wfReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.reqs) - 1; i >= 0; i-- {
		if f.reqs[i].key == key {
			return &f.reqs[i]
		}
	}
	return nil
}

func runWF(t *testing.T, f *wfFake, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, "", append(args, "--base-url", f.URL, "--project", "P1")...)
}

func specFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../api/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const activeFlowBody = `{"activeFlowId":"3f0c-flow","flow":{"id":"3f0c-flow","name":"분류 플로우","description":null,"updatedAt":"2026-11-16T01:00:00Z","isActive":true}}`

func TestFlowDescribeYAML(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/active-flow": {body: activeFlowBody},
		"GET /api/v1/external/flows/3f0c-flow/spec":    {body: specFixture(t, "flow_spec.json")},
	})
	r := runWF(t, f, "flow", "describe")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	for _, want := range []string{
		"spec_version: 1\n",
		"revision: 7\n",
		"manual: false\n",
		"  - {id: DataInputTrigger-PMshS, stage: data_input}\n",
		"  - {id: ReviewCompleteTrigger-s1mFe, stage: review, from: DocuClassify-N6JEd.category_cat_tq9pb3i1_result}\n",
		"    inputs: {chunks: Chunker-c.search_chunks, embedding: TitanEmbeddings-e}\n",
		"    options: {host: db.internal, password: {$masked: true}}\n",
		"    from: [AnalyzeResultTransform-1, AnalyzeResultTransform-2.pages]\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("YAML lacks %q:\n%s", want, r.stdout)
		}
	}
	order := []string{"DataInputTrigger-PMshS", "AnalyzeDocument-m0cN3", "DocuClassify-N6JEd", "ReviewCompleteTrigger-s1mFe", "Chunker-c", "KGPipeline-k", "VectorLoader-v", "LLMQuery-q"}
	at := -1
	for _, id := range order {
		i := strings.Index(r.stdout, "id: "+id)
		if i <= at {
			t.Fatalf("stage order differs from the server order (%s):\n%s", id, r.stdout)
		}
		at = i
	}
}

func TestFlowDescribeJSONIsServerBody(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/3f0c-flow/spec": {body: specFixture(t, "flow_spec.json")},
	})
	r := runWF(t, f, "flow", "describe", "3f0c-flow", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	var got, want any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("not JSON: %v %q", err, r.stdout)
	}
	_ = json.Unmarshal([]byte(specFixture(t, "flow_spec.json")), &want)
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(want)
	if string(gb) != string(wb) {
		t.Errorf("--json should be the server body as is:\n%s", r.stdout)
	}
	if f.last("GET /api/v1/external/projects/P1/active-flow") != nil {
		t.Error("with a flowId it must not look up the active flow")
	}
}

func TestFlowDescribeManualIsNotError(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/3f0c-flow/spec": {body: specFixture(t, "flow_spec_manual.json")},
	})
	r := runWF(t, f, "flow", "describe", "3f0c-flow")
	if r.code != ExitOK || !strings.Contains(r.stdout, "manual: true") || !strings.Contains(r.stdout, "code: unsupported_block") || !strings.Contains(r.stderr, "manual") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

func TestFlowDescribeNoActiveFlow(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/active-flow": {body: `{"activeFlowId":null,"flow":null}`},
	})
	r := runWF(t, f, "flow", "describe", "--json")
	if r.code != ExitUsage || !strings.Contains(r.stderr, `"code":"no_active_flow"`) {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestFlowActiveAndActivate(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/active-flow": {body: activeFlowBody},
		"PATCH /api/v1/projects/P1/active-flow":        {body: `{"activeFlowId":"f-2"}`},
	})
	r := runWF(t, f, "flow", "active")
	if r.code != ExitOK || r.stdout != "3f0c-flow\t분류 플로우\n" {
		t.Fatalf("active: exit=%d stdout=%q", r.code, r.stdout)
	}
	r = runWF(t, f, "flow", "active", "--json")
	if !strings.Contains(r.stdout, `"active_flow_id":"3f0c-flow"`) || !strings.Contains(r.stdout, `"is_active":true`) {
		t.Errorf("active --json: %q", r.stdout)
	}

	r = runWF(t, f, "flow", "activate", "f-2")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != "f-2" || !strings.Contains(r.stderr, "newly arriving documents") {
		t.Fatalf("activate: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if req := f.last("PATCH /api/v1/projects/P1/active-flow"); req == nil || req.body != `{"flowId":"f-2"}` {
		t.Errorf("PATCH body: %+v", req)
	}

	r = runWF(t, f, "flow", "activate", "../etc")
	if r.code != ExitUsage {
		t.Errorf("an invalid flowId should be a usage error: exit=%d", r.code)
	}
}

func TestFlowActiveNone(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/active-flow": {body: `{"activeFlowId":null,"flow":null}`},
	})
	r := runWF(t, f, "flow", "active")
	if r.code != ExitOK || r.stdout != "" || !strings.Contains(r.stderr, "no active flow") || !strings.Contains(r.stderr, "aidf flow use parse") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

func TestFlowActivateErrorExitCodes(t *testing.T) {
	cases := []struct {
		status int
		body   string
		exit   int
		code   string
	}{
		{400, `{"statusCode":400,"errorCode":"ACTIVE_FLOW_NOT_EXECUTABLE"}`, ExitUsage, "active_flow_not_executable"},
		{403, `{"statusCode":403}`, ExitError, "permission_denied"},
		{404, `{"statusCode":404}`, ExitError, "api_error"},
		{401, `{"statusCode":401}`, ExitAuth, "auth"},
		{503, `{"code":"WORKFLOW_UNAVAILABLE"}`, ExitError, "workflow_unavailable"},
	}
	for _, tc := range cases {
		f := newWFFake(t, map[string]wfRoute{"PATCH /api/v1/projects/P1/active-flow": {status: tc.status, body: tc.body}})
		r := runWF(t, f, "flow", "activate", "f-2", "--json")
		if r.code != tc.exit || !strings.Contains(r.stderr, `"code":"`+tc.code+`"`) {
			t.Errorf("%d %s: exit=%d stderr=%q", tc.status, tc.body, r.code, r.stderr)
		}
	}
}

// The server answers the same 404 for a flow that does not exist and one you cannot see. The server's message is not passed through.
func TestFlowSpecNotFoundExitsOne(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/f-x/spec": {status: 404, body: `{"statusCode":404,"message":"Project not found","error":"Not Found"}`},
	})
	r := runWF(t, f, "flow", "describe", "f-x")
	if r.code != ExitError || !strings.Contains(r.stderr, "the flow does not exist") || strings.Contains(r.stderr, "Project not found") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestFlowTracesQueryFlags(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/f-1/traces": {body: `{"traces":[{"id":"7c1d","name":"run","status":"error","startTime":"2026-11-16T01:00:00Z","totalLatencyMs":5120,"totalTokens":0,"flowId":"f-1","fileName":"계약서.pdf"}],"total":1,"pages":1,"canViewFull":false}`},
	})
	r := runWF(t, f, "flow", "traces", "f-1", "--page", "2", "--size", "50", "--status", "error", "--since", "2026-11-01T00:00:00Z", "--until", "2026-11-02T00:00:00Z")
	if r.code != ExitOK || !strings.Contains(r.stdout, "7c1d") || !strings.Contains(r.stdout, "계약서.pdf") || !strings.Contains(r.stderr, "only your own runs") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	q := f.last("GET /api/v1/external/flows/f-1/traces").query
	want := url.Values{"page": {"2"}, "size": {"50"}, "status": {"error"}, "startTime": {"2026-11-01T00:00:00Z"}, "endTime": {"2026-11-02T00:00:00Z"}}
	if q.Encode() != want.Encode() {
		t.Errorf("query: %v", q)
	}

	before := time.Now().Add(-24 * time.Hour).Add(-time.Minute)
	runWF(t, f, "flow", "traces", "f-1", "--since", "24h")
	got, err := time.Parse(time.RFC3339, f.last("GET /api/v1/external/flows/f-1/traces").query.Get("startTime"))
	if err != nil || got.Before(before) || got.After(time.Now().Add(-23*time.Hour)) {
		t.Errorf("--since 24h should be the time 24 hours ago: %v %v", got, err)
	}

	r = runWF(t, f, "flow", "traces", "f-1", "--json")
	if !strings.HasPrefix(r.stdout, `{"traces":[{"id":"7c1d"`) {
		t.Errorf("--json should be the server body as is: %q", r.stdout)
	}
}

func TestFlowTracesBadQueryIsUsageError(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/f-1/traces": {status: 400, body: `{"statusCode":400}`},
	})
	for _, args := range [][]string{
		{"flow", "traces", "f-1", "--status", "failed"},
		{"flow", "traces", "f-1", "--size", "101"},
		{"flow", "traces", "f-1", "--since", "yesterday"},
	} {
		if r := runWF(t, f, args...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
}

func TestFlowTraceSpansAndNodes(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/flows/f-1/traces/7c1d":       {body: `{"id":"7c1d","status":"error","spans":[{"name":"분석","status":"error","latencyMs":812}]}`},
		"GET /api/v1/external/flows/f-1/traces/7c1d/nodes": {body: `{"traceId":"7c1d","flowId":"f-1","flowVersionId":"v","status":"error","canViewFull":true,"nodes":[{"nodeId":"AnalyzeDocument-m0cN3","name":"분석","status":"error","latencyMs":812,"tokenUsage":null,"error":"boom\nline2","result":null,"truncated":false}]}`},
	})
	r := runWF(t, f, "flow", "trace", "f-1", "7c1d")
	if r.code != ExitOK || !strings.Contains(r.stdout, "분석") || !strings.Contains(r.stdout, "812") {
		t.Fatalf("spans: exit=%d stdout=%q", r.code, r.stdout)
	}
	r = runWF(t, f, "flow", "trace", "f-1", "7c1d", "--node", "AnalyzeDocument-m0cN3")
	if r.code != ExitOK || !strings.Contains(r.stdout, "AnalyzeDocument-m0cN3") || !strings.Contains(r.stdout, "boom line2") {
		t.Fatalf("nodes: exit=%d stdout=%q", r.code, r.stdout)
	}
	if q := f.last("GET /api/v1/external/flows/f-1/traces/7c1d/nodes").query.Get("nodeId"); q != "AnalyzeDocument-m0cN3" {
		t.Errorf("nodeId query: %q", q)
	}
}

func TestRunsPagingAndJSON(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/runs": {body: `{"activeFlowId":"f-1","items":[{"documentUuid":"550e","projectDocumentId":11,"name":"계약서.pdf","status":"running","flowId":"f-1","lastRunAt":"t1"},{"documentUuid":"661f","projectDocumentId":12,"name":"영수증.pdf","status":"queued","flowId":null,"lastRunAt":"t2"}],"nextCursor":"c2","hasMore":true,"totalCount":5}`},
	})
	r := runWF(t, f, "runs", "--limit", "2", "--cursor", "c1")
	if r.code != ExitOK || !strings.Contains(r.stdout, "550e") || !strings.Contains(r.stdout, "queued") || !strings.Contains(r.stderr, "--cursor c2") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	q := f.last("GET /api/v1/external/projects/P1/runs").query
	if q.Get("limit") != "2" || q.Get("cursor") != "c1" {
		t.Errorf("query: %v", q)
	}
	r = runWF(t, f, "runs", "--json")
	var got struct {
		Items []struct {
			DocumentUUID string  `json:"document_uuid"`
			FlowID       *string `json:"flow_id"`
		} `json:"items"`
		NextCursor string `json:"next_cursor"`
		TotalCount int    `json:"total_count"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || len(got.Items) != 2 || got.Items[1].FlowID != nil || got.NextCursor != "c2" || got.TotalCount != 5 {
		t.Errorf("runs --json: %v %q", err, r.stdout)
	}
	if r := runWF(t, f, "runs", "--limit", "201"); r.code != ExitUsage {
		t.Errorf("--limit 201 should be a usage error: exit=%d", r.code)
	}
}

func TestFlowListAndStages(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/flows": {body: `{"flows":[{"id":"3f0c-flow","name":"분류 플로우","description":null,"updatedAt":"t","isActive":true}]}`},
		"GET /api/v1/external/flow-stages":       {body: specFixture(t, "flow_stages.json")},
	})
	r := runWF(t, f, "flow", "list")
	if r.code != ExitOK || !strings.Contains(r.stdout, "3f0c-flow") || !strings.Contains(r.stdout, "*") {
		t.Fatalf("list: exit=%d stdout=%q", r.code, r.stdout)
	}
	r = runWF(t, f, "flow", "stages")
	if r.code != ExitOK || !strings.Contains(r.stdout, "chunks,search_chunks") || !strings.Contains(r.stdout, "category_{key}_result") {
		t.Fatalf("stages: exit=%d stdout=%q", r.code, r.stdout)
	}
	r = runWF(t, f, "flow", "stages", "--json")
	if !strings.HasPrefix(r.stdout, `{"spec_version":1,"stages":[{"stage":"chunk"`) {
		t.Errorf("stages --json should be the server body as is: %q", r.stdout)
	}
}

// Langflow puts the translation key in step names as is. The human table keeps only the component name.
func TestTraceNameDropsI18nKey(t *testing.T) {
	for in, want := range map[string]string{
		"component.AnalyzeDocument.display_name (AnalyzeDocument-m0cN3)": "AnalyzeDocument (AnalyzeDocument-m0cN3)",
		"분석":   "분석",
		"Flow": "Flow",
	} {
		if got := traceName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
