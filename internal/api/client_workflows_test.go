package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestListFlowStages(t *testing.T) {
	var got capture
	body := fixture(t, "flow_stages.json")
	c := jsonServer(t, &got, 0, body)

	cat, err := c.ListFlowStages(context.Background())
	if err != nil {
		t.Fatalf("ListFlowStages: %v", err)
	}
	if got.method != http.MethodGet || got.path != "/api/v1/external/flow-stages" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	if cat.SpecVersion != 1 || len(cat.Stages) != 2 {
		t.Fatalf("catalog parse: %+v", cat)
	}
	chunk, classify := cat.Stages[0], cat.Stages[1]
	if chunk.Stage != "chunk" || *chunk.DefaultInput != "document_json" || len(chunk.Inputs) != 1 || !chunk.Inputs[0].Required {
		t.Errorf("chunk stage: %+v", chunk)
	}
	if len(chunk.RuntimeInputs) != 1 || chunk.RuntimeInputs[0] != "data" {
		t.Errorf("runtime_inputs must be a list of port names: %+v", chunk.RuntimeInputs)
	}
	if chunk.Options[0]["default"] != "지식 단위 보존" {
		t.Errorf("options must be server values as is: %+v", chunk.Options)
	}
	if !classify.ExclusiveBranch || classify.DefaultOutput != nil || classify.DynamicOutputs["pattern"] != "category_{key}_result" {
		t.Errorf("classify stage: %+v", classify)
	}
	if string(cat.Raw) != body {
		t.Error("Raw must be the server body as is")
	}
}

func TestListFlowsAndActiveFlow(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"flows":[{"id":"f-1","name":"분류 플로우","description":null,"updatedAt":"2026-11-16T01:00:00Z","isActive":true}]}`)
	flows, err := c.ListFlows(context.Background(), "P1")
	if err != nil {
		t.Fatalf("ListFlows: %v", err)
	}
	if got.path != "/api/v1/external/projects/P1/flows" {
		t.Errorf("path: %s", got.path)
	}
	if len(flows) != 1 || flows[0].ID != "f-1" || flows[0].Description != nil || !flows[0].IsActive {
		t.Errorf("list parse: %+v", flows)
	}

	for _, tc := range []struct {
		body     string
		activeID string
		hasFlow  bool
	}{
		{`{"activeFlowId":"f-1","flow":{"id":"f-1","name":"분류 플로우","description":null,"updatedAt":"x","isActive":true}}`, "f-1", true},
		{`{"activeFlowId":"f-9","flow":null}`, "f-9", false},
		{`{"activeFlowId":null,"flow":null}`, "", false},
	} {
		c := jsonServer(t, &got, 0, tc.body)
		a, err := c.GetActiveFlow(context.Background(), "P1")
		if err != nil {
			t.Fatalf("GetActiveFlow: %v", err)
		}
		if got.path != "/api/v1/external/projects/P1/active-flow" {
			t.Errorf("path: %s", got.path)
		}
		id := ""
		if a.ActiveFlowID != nil {
			id = *a.ActiveFlowID
		}
		if id != tc.activeID || (a.Flow != nil) != tc.hasFlow {
			t.Errorf("%s: %+v", tc.body, a)
		}
	}
}

func TestSetActiveFlow(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"activeFlowId":"f-2"}`)
	id, err := c.SetActiveFlow(context.Background(), "P1", "f-2")
	if err != nil || id != "f-2" {
		t.Fatalf("SetActiveFlow: %q %v", id, err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/active-flow" || got.body != `{"flowId":"f-2"}` {
		t.Errorf("request: %s %s %s", got.method, got.path, got.body)
	}
}

func TestSetActiveFlowErrorCodes(t *testing.T) {
	cases := []struct {
		status int
		body   string
		code   string
		want   string
	}{
		{400, `{"statusCode":400,"errorCode":"ACTIVE_FLOW_NOT_EXECUTABLE","message":"x"}`, CodeActiveFlowNotExecutable, "cannot run"},
		{400, `{"statusCode":400,"errorCode":"ACTIVE_FLOW_REQUIRED","message":"x"}`, CodeActiveFlowRequired, "cannot have an empty active flow"},
		{403, `{"statusCode":403,"message":"Forbidden"}`, "", "flow.edit_run"},
	}
	for _, tc := range cases {
		var got capture
		c := jsonServer(t, &got, tc.status, tc.body)
		_, err := c.SetActiveFlow(context.Background(), "P1", "f-2")
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Code != tc.code || !strings.Contains(ae.Message, tc.want) {
			t.Errorf("%s: %#v", tc.body, err)
		}
	}
}

func TestListRunsQueryAndParse(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"activeFlowId":"f-1","items":[
		{"documentUuid":"550e","projectDocumentId":11,"name":"계약서.pdf","status":"running","flowId":"f-1","lastRunAt":"2026-11-16T01:00:00.000Z"},
		{"documentUuid":"661f","projectDocumentId":12,"name":"영수증.pdf","status":"queued","flowId":null,"lastRunAt":"2026-11-16T01:00:05.000Z"}],
		"nextCursor":"c2","hasMore":true,"totalCount":2}`)
	page, err := c.ListRuns(context.Background(), "P1", RunsQuery{Cursor: "c1", Limit: 10})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	q, _ := url.ParseQuery(got.query)
	if got.path != "/api/v1/external/projects/P1/runs" || q.Get("cursor") != "c1" || q.Get("limit") != "10" {
		t.Errorf("request: %s ? %s", got.path, got.query)
	}
	if len(page.Items) != 2 || page.Items[1].FlowID != nil || *page.Items[0].FlowID != "f-1" || *page.NextCursor != "c2" || !page.HasMore || *page.TotalCount != 2 {
		t.Errorf("parse: %+v", page)
	}

	c = jsonServer(t, &got, 0, `{"activeFlowId":null,"items":[],"nextCursor":null,"hasMore":false}`)
	page, err = c.ListRuns(context.Background(), "P1", RunsQuery{})
	if err != nil || got.query != "" || page.TotalCount != nil {
		t.Errorf("defaults send no query, the second page has no totalCount: %q %+v %v", got.query, page, err)
	}
}

func TestGetFlowSpec(t *testing.T) {
	var got capture
	body := fixture(t, "flow_spec.json")
	c := jsonServer(t, &got, 0, body)
	spec, err := c.GetFlowSpec(context.Background(), "3f0c-flow")
	if err != nil {
		t.Fatalf("GetFlowSpec: %v", err)
	}
	if got.path != "/api/v1/external/flows/3f0c-flow/spec" {
		t.Errorf("path: %s", got.path)
	}
	if spec.Revision != 7 || spec.Manual || spec.Flow.FolderID != "9a1e-folder" || len(spec.Stages) != 8 {
		t.Fatalf("spec: %+v", spec)
	}
	byID := map[string]SpecStage{}
	for _, s := range spec.Stages {
		byID[s.ID] = s
	}
	if byID["DataInputTrigger-PMshS"].From != nil {
		t.Error("a stage without from must be nil")
	}
	if r := byID["AnalyzeDocument-m0cN3"].From; r.List || !reflect.DeepEqual(r.Items, []string{"DataInputTrigger-PMshS"}) {
		t.Errorf("string from: %+v", r)
	}
	if r := byID["LLMQuery-q"].From; !r.List || len(r.Items) != 2 || r.Items[1] != "AnalyzeResultTransform-2.pages" {
		t.Errorf("list from: %+v", r)
	}
	vl := byID["VectorLoader-v"]
	if vl.Inputs["embedding"].Value() != "TitanEmbeddings-e" {
		t.Errorf("inputs: %+v", vl.Inputs)
	}
	if !reflect.DeepEqual(vl.Options["password"], map[string]any{"$masked": true}) {
		t.Errorf("the masked marker must stay as is: %#v", vl.Options["password"])
	}
	if string(spec.Raw) != body {
		t.Error("Raw must be the server body as is")
	}
}

// Re-serializing keeps the shape of from (string or list) and the masked marker. apply-spec sends this shape back as is.
func TestFlowSpecRoundTripKeepsShape(t *testing.T) {
	var spec FlowSpec
	if err := json.Unmarshal([]byte(fixture(t, "flow_spec.json")), &spec); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(spec.Stages)
	if err != nil {
		t.Fatal(err)
	}
	var orig struct {
		Stages []map[string]any `json:"stages"`
	}
	_ = json.Unmarshal([]byte(fixture(t, "flow_spec.json")), &orig)
	var again []map[string]any
	_ = json.Unmarshal(b, &again)
	if !reflect.DeepEqual(orig.Stages, again) {
		t.Errorf("stages changed after round trip:\n%s", b)
	}

	var one struct{ From Refs }
	_ = json.Unmarshal([]byte(`{"From":["A-1"]}`), &one)
	if b, _ := json.Marshal(one.From); string(b) != `["A-1"]` {
		t.Errorf("a one-element list must stay a list: %s", b)
	}
}

func TestGetFlowSpecManual(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, fixture(t, "flow_spec_manual.json"))
	spec, err := c.GetFlowSpec(context.Background(), "3f0c-flow")
	if err != nil {
		t.Fatalf("GetFlowSpec: %v", err)
	}
	if !spec.Manual || len(spec.Stages) != 0 || len(spec.Reasons) != 1 ||
		spec.Reasons[0].Code != "unsupported_block" || spec.Reasons[0].NodeID != "HTTPMultipartFileUpload-x" {
		t.Errorf("manual reasons: %+v", spec)
	}
}

func TestListTracesQuery(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"traces":[{"id":"7c1d","name":"run","status":"error","startTime":"2026-11-16T01:00:00Z","totalLatencyMs":5120,"totalTokens":0,
		"flowId":"f-1","sessionId":"s","adfUserId":"u","flowVersionId":"v","flowVersionNumber":4,"input":null,"output":null,"fileName":"계약서.pdf"}],
		"total":1,"pages":1,"canViewFull":false}`)
	page, err := c.ListTraces(context.Background(), "f-1", TraceQuery{Page: 2, Size: 50, Status: "error", StartTime: "2026-11-01T00:00:00Z", EndTime: "2026-11-02T00:00:00+09:00"})
	if err != nil {
		t.Fatalf("ListTraces: %v", err)
	}
	q, _ := url.ParseQuery(got.query)
	want := url.Values{"page": {"2"}, "size": {"50"}, "status": {"error"}, "startTime": {"2026-11-01T00:00:00Z"}, "endTime": {"2026-11-02T00:00:00+09:00"}}
	if got.path != "/api/v1/external/flows/f-1/traces" || !reflect.DeepEqual(q, want) {
		t.Errorf("request: %s ? %s", got.path, got.query)
	}
	if page.Total != 1 || page.CanViewFull || len(page.Traces) != 1 || page.Traces[0].TotalLatencyMs != 5120 || *page.Traces[0].FileName != "계약서.pdf" {
		t.Errorf("parse: %+v", page)
	}

	if _, err := c.ListTraces(context.Background(), "f-1", TraceQuery{}); err != nil || got.query != "" {
		t.Errorf("empty query sends no query string: %q %v", got.query, err)
	}
}

func TestGetTraceAndNodes(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":"7c1d","status":"error","spans":[{"name":"분석","status":"error","latencyMs":812,"error":null,"userView":{"summary":"x"}}]}`)
	tr, err := c.GetTrace(context.Background(), "f-1", "7c1d")
	if err != nil {
		t.Fatalf("GetTrace: %v", err)
	}
	if got.path != "/api/v1/external/flows/f-1/traces/7c1d" || tr.ID != "7c1d" || len(tr.Spans) != 1 || tr.Spans[0]["latencyMs"] != float64(812) {
		t.Errorf("details: %s %+v", got.path, tr)
	}

	c = jsonServer(t, &got, 0, `{"traceId":"7c1d","flowId":"f-1","flowVersionId":"v","status":"error","canViewFull":true,
		"nodes":[{"nodeId":"AnalyzeDocument-m0cN3","name":"분석","status":"error","startTime":"a","endTime":"b","latencyMs":812,"tokenUsage":null,"error":"boom","result":{"zip_file":null},"truncated":false},
		{"nodeId":null,"name":"?","status":"ok","latencyMs":null,"tokenUsage":null,"error":null,"result":null,"truncated":true}]}`)
	nodes, err := c.GetTraceNodes(context.Background(), "f-1", "7c1d", "AnalyzeDocument-m0cN3")
	if err != nil {
		t.Fatalf("GetTraceNodes: %v", err)
	}
	if got.path != "/api/v1/external/flows/f-1/traces/7c1d/nodes" || got.query != "nodeId=AnalyzeDocument-m0cN3" {
		t.Errorf("request: %s ? %s", got.path, got.query)
	}
	if !nodes.CanViewFull || len(nodes.Nodes) != 2 || *nodes.Nodes[0].Error != "boom" || nodes.Nodes[1].NodeID != nil || !nodes.Nodes[1].Truncated {
		t.Errorf("parse: %+v", nodes)
	}
	if _, err := c.GetTraceNodes(context.Background(), "f-1", "7c1d", ""); err != nil || got.query != "" {
		t.Errorf("no nodeId means no query: %q %v", got.query, err)
	}
}

func TestWorkflowRouteErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		call   func(*Client) error
		code   string
		want   string
	}{
		// A missing flow, a non-member and a malformed id all get the same 404 from the server. The membership hint is in the 404 message.
		{"flow-404-no-leak", 404, `{"statusCode":404,"message":"Project not found","error":"Not Found"}`,
			func(c *Client) error { _, err := c.GetFlowSpec(context.Background(), "f-1"); return err }, "", "the flow does not exist or the API key user is not a member of the flow's project"},
		{"project-404", 404, `{"statusCode":404,"message":"Project not found","error":"Not Found"}`,
			func(c *Client) error { _, err := c.ListFlows(context.Background(), "P1"); return err }, "", "is not a member"},
		// 403 only means the member lacks permission, so it does not suggest checking membership.
		{"project-403", 403, `{"statusCode":403}`,
			func(c *Client) error { _, err := c.ListFlows(context.Background(), "P1"); return err }, "", "No permission to view the project (403)"},
		{"from-spec-404", 404, `{"statusCode":404,"message":"Project not found","error":"Not Found"}`,
			func(c *Client) error {
				_, err := c.CreateFlowFromSpec(context.Background(), "P1", CreateFlowFromSpecRequest{}, false)
				return err
			}, "", "is not a member"},
		{"apply-spec-403", 403, `{"statusCode":403,"message":"Permission denied: flow.edit_run"}`,
			func(c *Client) error {
				_, err := c.ApplySpec(context.Background(), "f-1", ApplySpecRequest{}, false)
				return err
			}, "", "flow.edit_run"},
		{"runs-400", 400, `{"statusCode":400,"message":"bad cursor"}`,
			func(c *Client) error {
				_, err := c.ListRuns(context.Background(), "P1", RunsQuery{Cursor: "x"})
				return err
			}, "", "cursor"},
		{"trace-404", 404, `{"statusCode":404}`,
			func(c *Client) error { _, err := c.GetTrace(context.Background(), "f-1", "t-1"); return err }, "", "Run record not found"},
		{"unavailable", 503, `{"code":"WORKFLOW_UNAVAILABLE","message":"x"}`,
			func(c *Client) error { _, err := c.ListFlowStages(context.Background()); return err }, CodeWorkflowUnavailable, "Cannot reach the workflow engine"},
		{"bridge-502", 502, `{"statusCode":502}`,
			func(c *Client) error { _, err := c.ListTraces(context.Background(), "f-1", TraceQuery{}); return err }, "", "session"},
	}
	for _, tc := range cases {
		var got capture
		err := tc.call(jsonServer(t, &got, tc.status, tc.body))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Code != tc.code || !strings.Contains(ae.Message, tc.want) {
			t.Errorf("%s: %#v", tc.name, err)
			continue
		}
		if ae.Status == http.StatusForbidden && strings.Contains(ae.Message, "is a member") {
			t.Errorf("%s: 403 message suggests checking membership: %q", tc.name, ae.Message)
		}
		// Our own 404 text starts with "Project not found (404)"; only the server's sentence must not be copied.
		msg := strings.ReplaceAll(ae.Message, "Project not found (404)", "")
		if strings.Contains(msg, "Project not found") || strings.Contains(msg, "Permission denied") || strings.Contains(msg, "bad cursor") {
			t.Errorf("%s: server text was copied into the message: %q", tc.name, ae.Message)
		}
	}
	// The 404 message of non-workflow routes is unchanged.
	if e := classifyHTTPError("GET /external/documents/{uuid}/status", 404, nil); !strings.Contains(e.Error(), "Document not found") {
		t.Errorf("other route 404: %v", e)
	}
}
