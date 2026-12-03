package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	testRunsPath = "/api/v1/external/flows/3f0c-flow/test-runs"
	testRunPath  = testRunsPath + "/7c1d"
)

func testRunBody(status string) string {
	return `{"runId":"7c1d","flowId":"3f0c-flow","status":"` + status + `","document":{"documentUuid":"a91b","projectDocumentId":812,"name":"계약서.pdf"},"lastRunAt":null}`
}

func callToolJSON(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, string) {
	t.Helper()
	res, out := callTool(t, cs, name, args)
	b, _ := json.Marshal(out)
	return res, string(b)
}

// Uploads a file to test, waits until it finishes, then returns the run_id and hints for the run record tools.
func TestTestRunToolsThroughServer(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("POST", testRunsPath):        {status: 202, body: testRunBody("queued")},
		route("GET", testRunPath):          {body: testRunBody("succeeded")},
		route("POST", testRunPath+"/stop"): {body: testRunBody("succeeded")},
	})

	path := writeInput(t, "계약서.pdf", "pdf-bytes")
	res, out := callToolJSON(t, cs, "test_run", map[string]any{"flow_id": "3f0c-flow", "path": path})
	if res.IsError || !strings.Contains(out, `"status":"succeeded"`) || !strings.Contains(out, `"run_id":"7c1d"`) ||
		!strings.Contains(out, "get_trace(flow_id=3f0c-flow, trace_id=7c1d)") || !strings.Contains(out, `"documentUuid":"a91b"`) {
		t.Fatalf("test_run: isError=%v %s %s", res.IsError, out, toolText(res))
	}
	start := f.seen(route("POST", testRunsPath))
	if start == nil || !strings.Contains(start.body, `name="file"; filename="계약서.pdf"`) || !strings.Contains(start.body, "pdf-bytes") {
		t.Errorf("the file must go in the multipart file field: %+v", start)
	}

	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"test_run_status", map[string]any{"flow_id": "3f0c-flow", "run_id": "7c1d"}},
		{"test_run_status", map[string]any{"flow_id": "3f0c-flow", "run_id": "7c1d", "wait": true}},
		{"stop_test_run", map[string]any{"flow_id": "3f0c-flow", "run_id": "7c1d"}},
	} {
		if res, out := callToolJSON(t, cs, c.tool, c.args); res.IsError || !strings.Contains(out, `"status":"succeeded"`) {
			t.Errorf("%s %v: %s %s", c.tool, c.args, out, toolText(res))
		}
	}
}

// When time runs out it returns run_id and status=timeout instead of an error, so test_run_status can keep waiting.
func TestTestRunTimeoutReturnsHandle(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", testRunsPath): {status: 202, body: testRunBody("queued")},
		route("GET", testRunPath):   {body: testRunBody("running")},
	})
	cfg.PollTimeout = 20 * time.Millisecond
	_, out, err := testRunHandler(client, cfg)(context.Background(), nil, TestRunInput{FlowID: "3f0c-flow", DocumentUUID: "550e8400-e29b-41d4-a716-446655440000"})
	if err != nil {
		t.Fatalf("a timeout is not an error: %v", err)
	}
	if out.Status != "timeout" || out.LastStatus != "running" || out.RunID != "7c1d" || !strings.Contains(out.Message, "test_run_status") {
		t.Errorf("handle to keep waiting on: %+v", out)
	}
	if start := f.seen(route("POST", testRunsPath)); start == nil || start.body != `{"documentUuid":"550e8400-e29b-41d4-a716-446655440000"}` {
		t.Errorf("an existing document must be sent as JSON documentUuid: %+v", start)
	}
}

func TestTestRunNoWaitDoesNotPoll(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", testRunsPath): {status: 202, body: testRunBody("queued")},
	})
	noWait := false
	_, out, err := testRunHandler(client, cfg)(context.Background(), nil, TestRunInput{FlowID: "3f0c-flow", DocumentUUID: "550e8400-e29b-41d4-a716-446655440000", Wait: &noWait})
	if err != nil || out.Status != "queued" || out.RunID != "7c1d" || !strings.Contains(out.Message, "wait=true") {
		t.Fatalf("wait=false: %+v %v", out, err)
	}
	if f.opsCallCount() != 1 {
		t.Errorf("must only start: %d", f.opsCallCount())
	}
}

func TestTestRunInputValidation(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{})
	h := testRunHandler(client, cfg)
	for _, tc := range []struct {
		in   TestRunInput
		want string
	}{
		{TestRunInput{FlowID: "3f0c-flow"}, "exactly one"},
		{TestRunInput{FlowID: "3f0c-flow", Path: "/tmp/a.pdf", DocumentUUID: "550e8400-e29b-41d4-a716-446655440000"}, "exactly one"},
		{TestRunInput{DocumentUUID: "550e8400-e29b-41d4-a716-446655440000"}, "flow_id"},
		{TestRunInput{FlowID: "3f0c-flow", DocumentUUID: "550e8400-e29b-41d4-a716-446655440000", TimeoutSeconds: -1}, "timeout_seconds"},
		{TestRunInput{FlowID: "3f0c-flow", Path: "/mnt/user-data/uploads/a.pdf"}, "sandbox"},
	} {
		if _, _, err := h(context.Background(), nil, tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v", tc.in, err)
		}
	}
	if f.opsCallCount() != 0 {
		t.Errorf("invalid input must be rejected before the request: %d", f.opsCallCount())
	}
}

func TestTestRunRestrictedSource(t *testing.T) {
	_, cs := specServer(t, map[string]opsRoute{
		route("POST", testRunsPath): {status: 403, body: `{"code":"TEST_RUN_SOURCE_RESTRICTED"}`},
	})
	res, _ := callTool(t, cs, "test_run", map[string]any{"flow_id": "3f0c-flow", "document_uuid": "550e8400-e29b-41d4-a716-446655440000"})
	if text := toolText(res); !res.IsError || !strings.Contains(text, "TEST_RUN_SOURCE_RESTRICTED") || !strings.Contains(text, "Upload that file directly") {
		t.Errorf("restricted source: isError=%v %s", res.IsError, text)
	}
}
