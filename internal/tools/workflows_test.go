package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func apiFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../api/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const (
	activeFlowJSON = `{"activeFlowId":"3f0c-flow","flow":{"id":"3f0c-flow","name":"분류 플로우","description":null,"updatedAt":"2026-11-16T01:00:00Z","isActive":true}}`
	traceListJSON  = `{"traces":[{"id":"7c1d","name":"run","status":"error","startTime":"2026-11-16T01:00:00Z","totalLatencyMs":5120,"totalTokens":0,"flowId":"3f0c-flow","flowVersionNumber":4,"fileName":"계약서.pdf"}],"total":1,"pages":1,"canViewFull":false}`
	traceJSON      = `{"id":"7c1d","name":"run","status":"error","startTime":"2026-11-16T01:00:00Z","totalLatencyMs":5120,"totalTokens":0,"flowId":"3f0c-flow","spans":[{"name":"분석","status":"error","latencyMs":812,"error":null,"tokenUsage":null,"userView":{"summary":"실패"}}]}`
	traceNodesJSON = `{"traceId":"7c1d","flowId":"3f0c-flow","flowVersionId":"v4","status":"error","canViewFull":true,"nodes":[{"nodeId":"AnalyzeDocument-m0cN3","name":"분석","status":"error","startTime":"a","endTime":"b","latencyMs":812,"tokenUsage":null,"error":"boom","result":{"zip_file":null},"truncated":false},{"nodeId":null,"name":"?","status":"ok","latencyMs":null,"tokenUsage":null,"error":null,"result":"x","truncated":true}]}`
)

// Calls every workflow tool through a real MCP server. The SDK validates output against the inferred schema, so
// string vs list from, null fields or open option values that do not match the schema surface here as tool errors.
func TestWorkflowToolsThroughServer(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/external/flow-stages"):                       {body: apiFixture(t, "flow_stages.json")},
		route("GET", "/api/v1/external/projects/Abc123/flows"):             {body: `{"flows":[{"id":"3f0c-flow","name":"분류 플로우","description":null,"updatedAt":"x","isActive":true}]}`},
		route("GET", "/api/v1/external/projects/Abc123/active-flow"):       {body: activeFlowJSON},
		route("PATCH", "/api/v1/projects/Abc123/active-flow"):              {body: `{"activeFlowId":"f-2"}`},
		route("GET", "/api/v1/external/projects/Abc123/runs"):              {body: `{"activeFlowId":"3f0c-flow","items":[{"documentUuid":"661f","projectDocumentId":12,"name":"영수증.pdf","status":"queued","flowId":null,"lastRunAt":"t"}],"nextCursor":null,"hasMore":false,"totalCount":1}`},
		route("GET", "/api/v1/external/flows/3f0c-flow/spec"):              {body: apiFixture(t, "flow_spec.json")},
		route("GET", "/api/v1/external/flows/3f0c-flow/traces"):            {body: traceListJSON},
		route("GET", "/api/v1/external/flows/3f0c-flow/traces/7c1d"):       {body: traceJSON},
		route("GET", "/api/v1/external/flows/3f0c-flow/traces/7c1d/nodes"): {body: traceNodesJSON},
	})
	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, client, cfg, nil)
	ctx := context.Background()
	cs := connectClient(t, ctx, server)

	calls := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_stages", nil, `"stage":"chunk"`},
		{"list_flows", nil, `"id":"3f0c-flow"`},
		{"get_active_flow", nil, `"active_flow_id":"3f0c-flow"`},
		{"set_active_flow", map[string]any{"flow_id": "f-2"}, "New incoming documents"},
		{"list_runs", map[string]any{"limit": 10}, `"total_count":1`},
		{"describe_flow", nil, `"from":["AnalyzeResultTransform-1","AnalyzeResultTransform-2.pages"]`},
		{"list_traces", map[string]any{"flow_id": "3f0c-flow", "status": "error"}, `"totalLatencyMs":5120`},
		{"get_trace", map[string]any{"flow_id": "3f0c-flow", "trace_id": "7c1d"}, `"latencyMs":812`},
		{"get_trace_nodes", map[string]any{"flow_id": "3f0c-flow", "trace_id": "7c1d"}, `"nodeId":null`},
	}
	for _, c := range calls {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		b, _ := json.Marshal(res.StructuredContent)
		if res.IsError || !strings.Contains(string(b), c.want) {
			t.Errorf("%s: isError=%v content=%v structured=%s", c.tool, res.IsError, res.Content, b)
		}
	}
}

func TestDescribeFlowDefaultsToActiveFlow(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/external/projects/Abc123/active-flow"): {body: activeFlowJSON},
		route("GET", "/api/v1/external/flows/3f0c-flow/spec"):        {body: apiFixture(t, "flow_spec.json")},
	})
	_, out, err := describeFlowHandler(client, cfg)(context.Background(), nil, DescribeFlowInput{})
	if err != nil {
		t.Fatalf("describe_flow: %v", err)
	}
	if f.seen(route("GET", "/api/v1/external/flows/3f0c-flow/spec")) == nil {
		t.Fatal("must fetch the active flow's spec")
	}
	if out.Manual || out.Revision != 7 || out.StageCount != 8 || out.Message != "" {
		t.Fatalf("summary: %+v", out)
	}
	ids := make([]string, len(out.Stages))
	for i, s := range out.Stages {
		ids[i] = s.ID
	}
	if ids[0] != "DataInputTrigger-PMshS" || ids[7] != "LLMQuery-q" {
		t.Errorf("stage order must follow the server: %v", ids)
	}
	vl := out.Stages[6]
	if vl.Inputs["chunks"] != "Chunker-c.search_chunks" || !reflect.DeepEqual(vl.Options["password"], map[string]any{"$masked": true}) {
		t.Errorf("inputs / masked value: %+v", vl)
	}
	if out.Stages[1].From != "DataInputTrigger-PMshS" {
		t.Errorf("string from: %#v", out.Stages[1].From)
	}
}

// A manual flow is normal output carrying reasons, not an error.
func TestDescribeFlowManualIsNotError(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/external/flows/3f0c-flow/spec"): {body: apiFixture(t, "flow_spec_manual.json")},
	})
	_, out, err := describeFlowHandler(client, cfg)(context.Background(), nil, DescribeFlowInput{FlowID: "3f0c-flow"})
	if err != nil {
		t.Fatalf("manual must not be an error: %v", err)
	}
	if !out.Manual || len(out.Stages) != 0 || len(out.Reasons) != 1 || out.Reasons[0].Code != "unsupported_block" || !strings.Contains(out.Message, "manual") {
		t.Errorf("manual output: %+v", out)
	}
}

func TestDescribeFlowNoActiveFlow(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/external/projects/Abc123/active-flow"): {body: `{"activeFlowId":null,"flow":null}`},
	})
	_, _, err := describeFlowHandler(client, cfg)(context.Background(), nil, DescribeFlowInput{})
	if err == nil || !strings.Contains(err.Error(), "has no active flow") {
		t.Fatalf("no-active-flow error: %v", err)
	}
	if f.opsCallCount() != 1 {
		t.Errorf("must not fetch the spec: %d", f.opsCallCount())
	}
}

func TestListRunsCapsAndKeepsTotal(t *testing.T) {
	var items []string
	for i := 0; i < 150; i++ {
		items = append(items, fmt.Sprintf(`{"documentUuid":"u%d","projectDocumentId":%d,"name":"d","status":"running","flowId":"f","lastRunAt":"t"}`, i, i+1))
	}
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/external/projects/Abc123/runs"): {body: `{"activeFlowId":"f","items":[` + strings.Join(items, ",") + `],"nextCursor":"c2","hasMore":true,"totalCount":420}`},
	})
	_, out, err := listRunsHandler(client, cfg)(context.Background(), nil, ListRunsInput{Limit: 100, Cursor: "c1"})
	if err != nil {
		t.Fatalf("list_runs: %v", err)
	}
	if len(out.Items) != maxToolItems || !out.Truncated || *out.TotalCount != 420 || *out.NextCursor != "c2" || !out.HasMore {
		t.Errorf("cap / total count: len=%d %+v", len(out.Items), out)
	}
	q, _ := url.ParseQuery(f.seen(route("GET", "/api/v1/external/projects/Abc123/runs")).query)
	if q.Get("limit") != "100" || q.Get("cursor") != "c1" {
		t.Errorf("query: %v", q)
	}

	for _, bad := range []int{-1, maxToolItems + 1} {
		if _, _, err := listRunsHandler(client, cfg)(context.Background(), nil, ListRunsInput{Limit: bad}); err == nil {
			t.Errorf("limit=%d must be rejected", bad)
		}
	}
}

func TestSetActiveFlowErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		code   string
	}{
		{400, `{"statusCode":400,"errorCode":"ACTIVE_FLOW_NOT_EXECUTABLE"}`, api.CodeActiveFlowNotExecutable},
		{400, `{"statusCode":400,"errorCode":"ACTIVE_FLOW_REQUIRED"}`, api.CodeActiveFlowRequired},
		{403, `{"statusCode":403}`, ""},
	}
	for _, tc := range cases {
		_, client, cfg := opsFake(t, map[string]opsRoute{
			route("PATCH", "/api/v1/projects/Abc123/active-flow"): {status: tc.status, body: tc.body},
		})
		_, _, err := setActiveFlowHandler(client, cfg)(context.Background(), nil, SetActiveFlowInput{FlowID: "f-2"})
		var ae *api.APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Code != tc.code {
			t.Errorf("%s: %#v", tc.body, err)
		}
	}

	f, client, cfg := opsFake(t, nil)
	if _, _, err := setActiveFlowHandler(client, cfg)(context.Background(), nil, SetActiveFlowInput{FlowID: "../x"}); err == nil {
		t.Error("an invalid flow_id must be rejected")
	}
	if f.opsCallCount() != 0 {
		t.Error("no request may be sent with an invalid flow_id")
	}
}

func TestListTracesRejectsBadQueryBeforeRequest(t *testing.T) {
	f, client, _ := opsFake(t, nil)
	for _, in := range []ListTracesInput{
		{FlowID: "f-1", Status: "failed"},
		{FlowID: "f-1", Size: 101},
		{FlowID: "f/1"},
	} {
		if _, _, err := listTracesHandler(client)(context.Background(), nil, in); err == nil {
			t.Errorf("%+v must be rejected", in)
		}
	}
	if f.opsCallCount() != 0 {
		t.Error("no request may be sent with invalid conditions")
	}
}
