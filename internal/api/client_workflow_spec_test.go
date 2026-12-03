package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const applyOKBody = `{"spec_version":1,"valid":true,"errors":[],"revision":8,
"changes":{"added":["Chunker-a1B2c"],"removed":[],"modified":["AnalyzeDocument-m0cN3"]},
"id_map":{"chunker":"Chunker-a1B2c"},
"stages":[{"id":"DataInputTrigger-PMshS","stage":"data_input"},{"id":"Chunker-a1B2c","stage":"chunk","from":"DataInputTrigger-PMshS"}],
"flow":{"id":"3f0c-flow","name":"분류 플로우","folder_id":"9a1e"},"applied":true,"flow_version":{"id":"5d2e","version_number":3}}`

func fixtureStages(t *testing.T) []SpecStage {
	t.Helper()
	var spec FlowSpec
	if err := json.Unmarshal([]byte(fixture(t, "flow_spec.json")), &spec); err != nil {
		t.Fatal(err)
	}
	return spec.Stages
}

// Sending the stages of a read spec as is makes the body's stages equal the read response's stages.
func TestApplySpecRequest(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, applyOKBody)
	res, err := c.ApplySpec(context.Background(), "3f0c-flow", ApplySpecRequest{Revision: 7, Stages: fixtureStages(t)}, false)
	if err != nil {
		t.Fatalf("ApplySpec: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/external/flows/3f0c-flow:apply-spec" || got.query != "" {
		t.Errorf("request: %s %s ? %s", got.method, got.path, got.query)
	}
	var sent struct {
		Revision int              `json:"revision"`
		Stages   []map[string]any `json:"stages"`
	}
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatal(err)
	}
	var orig struct {
		Stages []map[string]any `json:"stages"`
	}
	_ = json.Unmarshal([]byte(fixture(t, "flow_spec.json")), &orig)
	if sent.Revision != 7 || !reflect.DeepEqual(sent.Stages, orig.Stages) {
		t.Errorf("body differs from the read spec: %s", got.body)
	}
	if !res.Valid || !res.Applied || res.DryRun || res.Revision != 8 || res.IDMap["chunker"] != "Chunker-a1B2c" ||
		res.FlowVersion == nil || res.FlowVersion.VersionNumber != 3 || len(res.Changes.Modified) != 1 || len(res.Stages) != 2 {
		t.Errorf("response parse: %+v", res)
	}
	if string(res.Raw) != applyOKBody {
		t.Error("Raw must be the server body as is")
	}
}

func TestApplySpecDryRunInvalidIs200(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"spec_version":1,"valid":false,"dry_run":true,"revision":7,
		"errors":[{"code":"unknown_option","stage":"ch","key":"options.code","detail":"없는 옵션"},{"code":"invalid_spec","stage":null,"key":"stages"}],
		"changes":{"added":[],"removed":[],"modified":[]},"id_map":{},"stages":[],"flow":{"id":"3f0c-flow","name":"n"}}`)
	res, err := c.ApplySpec(context.Background(), "3f0c-flow", ApplySpecRequest{Revision: 7, Stages: []SpecStage{}}, true)
	if err != nil {
		t.Fatalf("dry-run errors must be 200: %v", err)
	}
	if got.query != "dryRun=true" {
		t.Errorf("query: %q", got.query)
	}
	if res.Valid || !res.DryRun || res.Applied || len(res.Errors) != 2 || *res.Errors[0].Stage != "ch" || res.Errors[0].Key != "options.code" || res.Errors[1].Stage != nil {
		t.Errorf("parse: %+v", res)
	}
}

func TestCreateFlowFromSpecRequest(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"spec_version":1,"valid":true,"errors":[],"revision":1,"changes":{"added":["DataInputTrigger-x1Y2z"],"removed":[],"modified":[]},
		"id_map":{"in":"DataInputTrigger-x1Y2z"},"stages":[],"applied":true,"flow":{"id":"7a1b","name":"스펙 플로우","folder_id":"9a1e"},"flow_version":{"id":"v","version_number":1}}`)
	req := CreateFlowFromSpecRequest{Name: "스펙 플로우", Stages: []SpecStage{{ID: "in", Stage: "data_input"}}}
	res, err := c.CreateFlowFromSpec(context.Background(), "P1", req, false)
	if err != nil {
		t.Fatalf("CreateFlowFromSpec: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/external/projects/P1/flows:from-spec" || got.query != "" {
		t.Errorf("request: %s %s ? %s", got.method, got.path, got.query)
	}
	if got.body != `{"name":"스펙 플로우","stages":[{"id":"in","stage":"data_input"}]}` {
		t.Errorf("body: %s", got.body)
	}
	if res.Flow.ID != "7a1b" || res.Revision != 1 || res.IDMap["in"] != "DataInputTrigger-x1Y2z" {
		t.Errorf("response: %+v", res)
	}
	if _, err := c.CreateFlowFromSpec(context.Background(), "P1", req, true); err != nil || got.query != "dryRun=true" {
		t.Errorf("dry-run query: %q %v", got.query, err)
	}
}

func TestApplySpecErrors(t *testing.T) {
	apply := func(c *Client) error {
		_, err := c.ApplySpec(context.Background(), "3f0c-flow", ApplySpecRequest{Revision: 7}, false)
		return err
	}
	create := func(c *Client) error {
		_, err := c.CreateFlowFromSpec(context.Background(), "P1", CreateFlowFromSpecRequest{Name: "n"}, false)
		return err
	}
	cases := []struct {
		name   string
		status int
		body   string
		call   func(*Client) error
		code   string
		want   string
		check  func(*APIError) bool
	}{
		{"conflict", 409, `{"code":"REVISION_CONFLICT","message":"x","current_revision":9,"statusCode":409}`, apply, CodeRevisionConflict, "current revision 9",
			func(e *APIError) bool { return e.CurrentRevision != nil && *e.CurrentRevision == 9 }},
		{"conflict-deleted", 409, `{"code":"REVISION_CONFLICT","current_revision":null,"statusCode":409}`, apply, CodeRevisionConflict, "was deleted",
			func(e *APIError) bool { return e.CurrentRevision == nil }},
		{"manual", 409, `{"code":"FLOW_MANUAL","reasons":[{"code":"unsupported_block","node_id":"HTTP-x","detail":"d"}],"statusCode":409}`, apply, CodeFlowManual, "reasons: 1",
			func(e *APIError) bool { return len(e.ManualReasons) == 1 && e.ManualReasons[0].NodeID == "HTTP-x" }},
		{"invalid", 422, `{"code":"SPEC_INVALID","message":"스펙이 올바르지 않아 저장하지 않았습니다.","statusCode":422,"errors":[
			{"code":"type_mismatch","stage":"kg","key":"inputs.chunks","detail":"타입이 다릅니다"},{"code":"unknown_option","stage":"ch","key":"options.code"}]}`, apply, CodeSpecInvalid, "errors: 2",
			func(e *APIError) bool {
				return len(e.SpecErrors) == 2 && *e.SpecErrors[0].Stage == "kg" && e.SpecErrors[0].Key == "inputs.chunks" && e.SpecErrors[0].Detail == "타입이 다릅니다"
			}},
		{"required", 428, `{"code":"REVISION_REQUIRED","statusCode":428}`, apply, CodeRevisionRequired, "428 REVISION_REQUIRED", nil},
		{"apply-403", 403, `{"statusCode":403,"message":"Project context could not be resolved"}`, apply, "", "flow.edit_run", nil},
		{"apply-400", 400, `{"statusCode":400,"message":"dryRun must be boolean"}`, apply, "", "dryRun", nil},
		{"unavailable", 503, `{"code":"WORKFLOW_UNAVAILABLE"}`, apply, CodeWorkflowUnavailable, "workflow engine", nil},
		{"create-invalid-name", 422, `{"code":"SPEC_INVALID","errors":[{"code":"invalid_spec","stage":null,"key":"name"}]}`, create, CodeSpecInvalid, "errors: 1",
			func(e *APIError) bool { return e.SpecErrors[0].Stage == nil && e.SpecErrors[0].Key == "name" }},
		{"create-folder", 409, `{"code":"WORKFLOW_FOLDER_MISSING","statusCode":409}`, create, CodeWorkflowFolderMissing, "workflow folder", nil},
		{"create-404", 404, `{"statusCode":404}`, create, "", "Project not found", nil},
	}
	for _, tc := range cases {
		var got capture
		err := tc.call(jsonServer(t, &got, tc.status, tc.body))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Code != tc.code || !strings.Contains(ae.Message, tc.want) {
			t.Errorf("%s: %#v", tc.name, err)
			continue
		}
		if ae.Retryable && tc.status < 500 {
			t.Errorf("%s: must not be retryable", tc.name)
		}
		if tc.check != nil && !tc.check(ae) {
			t.Errorf("%s: structured fields: %+v", tc.name, ae)
		}
		if strings.Contains(ae.Message, "Project context") || strings.Contains(ae.Message, "must be boolean") {
			t.Errorf("%s: server text was copied into the message: %q", tc.name, ae.Message)
		}
	}
}
