package tools

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	applyPath = "/api/v1/external/flows/3f0c-flow:apply-spec"
	specPath  = "/api/v1/external/flows/3f0c-flow/spec"

	dryRunOKJSON = `{"spec_version":1,"valid":true,"errors":[],"revision":7,"dry_run":true,
		"changes":{"added":[],"removed":[],"modified":["AnalyzeDocument-m0cN3"]},"id_map":{},
		"stages":[{"id":"DataInputTrigger-PMshS","stage":"data_input"}],"flow":{"id":"3f0c-flow","name":"분류 플로우","folder_id":"9a1e"}}`
	specInvalidJSON = `{"code":"SPEC_INVALID","message":"스펙이 올바르지 않아 저장하지 않았습니다.","statusCode":422,"errors":[
		{"code":"type_mismatch","stage":"KGPipeline-k","key":"inputs.chunks","detail":"타입이 다릅니다"},
		{"code":"invalid_spec","stage":null,"key":"stages"}]}`
)

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out map[string]any
	b, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(b, &out)
	return res, out
}

func specServer(t *testing.T, routes map[string]opsRoute) (*fakeAIDF, *mcp.ClientSession) {
	t.Helper()
	f, client, cfg := opsFake(t, routes)
	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, client, cfg, nil)
	return f, connectClient(t, context.Background(), server)
}

func toolText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// Passing describe_flow's stages to apply_flow_spec as is sends the same stages that were read.
// When dry_run is omitted it only validates.
func TestApplyFlowSpecRoundTripDefaultsToDryRun(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("GET", specPath):   {body: apiFixture(t, "flow_spec.json")},
		route("POST", applyPath): {body: dryRunOKJSON},
	})
	_, desc := callTool(t, cs, "describe_flow", map[string]any{"flow_id": "3f0c-flow"})
	res, out := callTool(t, cs, "apply_flow_spec", map[string]any{
		"flow_id": "3f0c-flow", "revision": desc["revision"], "stages": desc["stages"],
	})
	if res.IsError {
		t.Fatalf("apply_flow_spec: %s", toolText(res))
	}
	call := f.seen(route("POST", applyPath))
	if call == nil || call.query != "dryRun=true" {
		t.Fatalf("dry_run must default to true: %+v", call)
	}
	var sent struct {
		Revision int              `json:"revision"`
		Stages   []map[string]any `json:"stages"`
	}
	_ = json.Unmarshal([]byte(call.body), &sent)
	var orig struct {
		Stages []map[string]any `json:"stages"`
	}
	_ = json.Unmarshal([]byte(apiFixture(t, "flow_spec.json")), &orig)
	if sent.Revision != 7 || !reflect.DeepEqual(sent.Stages, orig.Stages) {
		t.Errorf("sent stages that differ from the read spec:\n%s", call.body)
	}
	if out["dry_run"] != true || out["valid"] != true || out["applied"] != false || !strings.Contains(out["message"].(string), "dry_run=false") {
		t.Errorf("output: %v", out)
	}
}

func TestApplyFlowSpecAppliesWhenDryRunFalse(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("POST", applyPath): {body: `{"spec_version":1,"valid":true,"errors":[],"revision":8,"changes":{"added":["Chunker-a1B2c"],"removed":[],"modified":[]},
			"id_map":{"chunker":"Chunker-a1B2c"},"stages":[{"id":"Chunker-a1B2c","stage":"chunk","from":"DataInputTrigger-PMshS"}],
			"flow":{"id":"3f0c-flow","name":"n"},"applied":true,"flow_version":{"id":"v","version_number":3}}`},
	})
	res, out := callTool(t, cs, "apply_flow_spec", map[string]any{
		"flow_id": "3f0c-flow", "revision": 7, "dry_run": false,
		"stages": []any{map[string]any{"id": "chunker", "stage": "chunk", "from": "DataInputTrigger-PMshS", "options": map[string]any{"chunk_size": 512}}},
	})
	if res.IsError {
		t.Fatalf("apply: %s", toolText(res))
	}
	if call := f.seen(route("POST", applyPath)); call.query != "" || !strings.Contains(call.body, `"chunk_size":512`) {
		t.Errorf("request: %+v", call)
	}
	if out["applied"] != true || out["revision"] != float64(8) || !strings.Contains(out["message"].(string), "revision is 8") {
		t.Errorf("output: %v", out)
	}
}

// 422 SPEC_INVALID is not a tool error but structured output shaped like a dry run's valid:false.
func TestApplyFlowSpecInvalidIsStructured(t *testing.T) {
	_, cs := specServer(t, map[string]opsRoute{
		route("POST", applyPath): {status: 422, body: specInvalidJSON},
	})
	res, out := callTool(t, cs, "apply_flow_spec", map[string]any{
		"flow_id": "3f0c-flow", "revision": 7, "dry_run": false, "stages": []any{map[string]any{"id": "a", "stage": "data_input"}},
	})
	if res.IsError {
		t.Fatalf("a spec error must not be a tool error: %s", toolText(res))
	}
	errs, _ := out["errors"].([]any)
	if out["valid"] != false || out["applied"] != false || len(errs) != 2 {
		t.Fatalf("output: %v", out)
	}
	first := errs[0].(map[string]any)
	if first["stage"] != "KGPipeline-k" || first["key"] != "inputs.chunks" || first["code"] != "type_mismatch" || errs[1].(map[string]any)["stage"] != nil {
		t.Errorf("errors: %v", errs)
	}
}

func TestApplyFlowSpecRejections(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"conflict", `{"code":"REVISION_CONFLICT","current_revision":9,"statusCode":409}`, []string{"REVISION_CONFLICT", "revision 9", "describe_flow"}},
		{"manual", `{"code":"FLOW_MANUAL","reasons":[{"code":"unsupported_block","node_id":"HTTP-x"}],"statusCode":409}`, []string{"FLOW_MANUAL", "unsupported_block HTTP-x", "console editor"}},
	}
	for _, tc := range cases {
		_, cs := specServer(t, map[string]opsRoute{route("POST", applyPath): {status: 409, body: tc.body}})
		res, _ := callTool(t, cs, "apply_flow_spec", map[string]any{
			"flow_id": "3f0c-flow", "revision": 7, "dry_run": false, "stages": []any{map[string]any{"id": "a", "stage": "data_input"}},
		})
		text := toolText(res)
		if !res.IsError {
			t.Errorf("%s: must be a tool error", tc.name)
		}
		for _, w := range tc.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q missing: %s", tc.name, w, text)
			}
		}
	}
}

// Keys a stage cannot use and invalid references are rejected before the request.
func TestApplyFlowSpecRejectsBadStagesBeforeRequest(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{route("POST", applyPath): {body: dryRunOKJSON}})
	for _, stage := range []map[string]any{
		{"id": "a", "stage": "chunk", "from": 3},
		{"id": "a", "stage": "chunk", "inputs": map[string]any{"chunks": map[string]any{"x": 1}}},
	} {
		res, _ := callTool(t, cs, "apply_flow_spec", map[string]any{"flow_id": "3f0c-flow", "revision": 7, "stages": []any{stage}})
		if !res.IsError {
			t.Errorf("%v: must be rejected", stage)
		}
	}
	res, _ := callTool(t, cs, "apply_flow_spec", map[string]any{"flow_id": "3f0c-flow", "stages": []any{}})
	if !res.IsError {
		t.Error("must be rejected without revision")
	}
	if f.opsCallCount() != 0 {
		t.Errorf("no request may be sent: %d", f.opsCallCount())
	}
}

func TestCreateFlowFromSpecActivates(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("POST", "/api/v1/external/projects/Abc123/flows:from-spec"): {status: 201, body: `{"spec_version":1,"valid":true,"errors":[],"revision":1,
			"changes":{"added":["DataInputTrigger-x1Y2z"],"removed":[],"modified":[]},"id_map":{"in":"DataInputTrigger-x1Y2z"},
			"stages":[{"id":"DataInputTrigger-x1Y2z","stage":"data_input"}],"applied":true,"flow":{"id":"7a1b","name":"스펙 플로우","folder_id":"9a1e"},"flow_version":{"id":"v","version_number":1}}`},
		route("PATCH", "/api/v1/projects/Abc123/active-flow"): {body: `{"activeFlowId":"7a1b"}`},
	})
	res, out := callTool(t, cs, "create_flow_from_spec", map[string]any{
		"name": "스펙 플로우", "activate": true, "stages": []any{map[string]any{"id": "in", "stage": "data_input"}},
	})
	if res.IsError {
		t.Fatalf("create: %s", toolText(res))
	}
	call := f.seen(route("POST", "/api/v1/external/projects/Abc123/flows:from-spec"))
	if call == nil || call.query != "" || call.body != `{"name":"스펙 플로우","stages":[{"id":"in","stage":"data_input"}]}` {
		t.Errorf("request: %+v", call)
	}
	if p := f.seen(route("PATCH", "/api/v1/projects/Abc123/active-flow")); p == nil || p.body != `{"flowId":"7a1b"}` {
		t.Errorf("activation: %+v", p)
	}
	if out["activated"] != true || out["project_id"] != "Abc123" || out["flow"].(map[string]any)["id"] != "7a1b" {
		t.Errorf("output: %v", out)
	}
}

func TestCreateFlowFromSpecDryRunDoesNotActivate(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("POST", "/api/v1/external/projects/Abc123/flows:from-spec"): {status: 422, body: `{"code":"SPEC_INVALID","errors":[{"code":"invalid_spec","stage":null,"key":"name"}]}`},
	})
	res, out := callTool(t, cs, "create_flow_from_spec", map[string]any{
		"name": "n", "activate": true, "dry_run": true, "stages": []any{map[string]any{"id": "in", "stage": "data_input"}},
	})
	if res.IsError || out["valid"] != false || out["activated"] != false {
		t.Fatalf("isError=%v out=%v %s", res.IsError, out, toolText(res))
	}
	if f.seen(route("PATCH", "/api/v1/projects/Abc123/active-flow")) != nil {
		t.Error("must not activate when validation fails")
	}
}
