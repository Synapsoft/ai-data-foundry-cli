package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestListFlowPresets(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"presets":[{"name":"parse","title":"기본 플로우","description":"문서 파싱","needsCategories":false}]}`)

	presets, err := c.ListFlowPresets(context.Background())
	if err != nil {
		t.Fatalf("ListFlowPresets: %v", err)
	}
	if got.method != http.MethodGet || got.path != "/api/v1/external/flow-presets" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	if len(presets) != 1 || presets[0].Name != "parse" || presets[0].Title != "기본 플로우" {
		t.Errorf("response parse mismatch: %+v", presets)
	}
}

func TestCreateFlowFromPresetSendsOnlyAllowedFields(t *testing.T) {
	cases := []struct {
		req  CreateFlowRequest
		want map[string]any
	}{
		{CreateFlowRequest{Preset: "parse"}, map[string]any{"preset": "parse", "activate": false}},
		{
			CreateFlowRequest{Preset: "parse", Name: "n", Description: "d", Activate: true},
			map[string]any{"preset": "parse", "name": "n", "description": "d", "activate": true},
		},
	}
	for _, tc := range cases {
		var got capture
		c := jsonServer(t, &got, http.StatusCreated, `{"flowId":"f-1","name":"기본 플로우","preset":"parse","active":true,"activeFlowId":"f-1"}`)
		flow, err := c.CreateFlowFromPreset(context.Background(), "P1", tc.req)
		if err != nil {
			t.Fatalf("CreateFlowFromPreset: %v", err)
		}
		if got.method != http.MethodPost || got.path != "/api/v1/external/projects/P1/flows:from-preset" {
			t.Errorf("request mismatch: %s %s", got.method, got.path)
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
			t.Fatalf("body parse: %v (%s)", err, got.body)
		}
		if len(sent) != len(tc.want) {
			t.Errorf("only allowed fields must be sent: %s", got.body)
		}
		for k, v := range tc.want {
			if sent[k] != v {
				t.Errorf("%s=%v, want %v (%s)", k, sent[k], v, got.body)
			}
		}
		if flow.FlowID != "f-1" || !flow.Active || flow.ActiveFlowID != "f-1" {
			t.Errorf("response parse mismatch: %+v", flow)
		}
	}
}

func TestClassifyFlowErrorCodes(t *testing.T) {
	const op = "POST /external/projects/{id}/flows:from-preset"
	cases := []struct {
		name      string
		status    int
		body      string
		code      string
		flowID    string
		retryable bool
		mention   string
	}{
		{"preset", 404, `{"statusCode":404,"errorCode":"PRESET_NOT_FOUND","message":"x"}`, CodePresetNotFound, "", false, "Preset"},
		{"folder", 409, `{"statusCode":409,"errorCode":"WORKFLOW_FOLDER_MISSING","message":"x"}`, CodeWorkflowFolderMissing, "", false, "administrator"},
		{"folder-flow", 409, `{"statusCode":409,"errorCode":"WORKFLOW_FOLDER_MISSING","message":"x","flowId":"f-9"}`, CodeWorkflowFolderMissing, "f-9", false, "f-9"},
		{"active", 503, `{"statusCode":503,"errorCode":"ACTIVE_FLOW_NOT_SET","message":"x","flowId":"f-7"}`, CodeActiveFlowNotSet, "f-7", false, "another flow"},
		{"unavailable", 503, `{"code":"WORKFLOW_UNAVAILABLE","message":"x"}`, CodeWorkflowUnavailable, "", true, "try again shortly"},
		{"no-code-409", 409, `{"statusCode":409,"message":"name taken"}`, "", "", false, "conflicted"},
		{"no-code-404", 404, `{"statusCode":404,"message":"x"}`, "", "", false, "404"},
	}
	for _, tc := range cases {
		err := classifyHTTPError(op, tc.status, []byte(tc.body))
		var ae *APIError
		if !errors.As(err, &ae) {
			t.Fatalf("%s: expected *APIError, got %T", tc.name, err)
		}
		if ae.Status != tc.status || ae.Code != tc.code || ae.FlowID != tc.flowID {
			t.Errorf("%s: status=%d code=%q flowID=%q", tc.name, ae.Status, ae.Code, ae.FlowID)
		}
		if IsRetryable(err) != tc.retryable {
			t.Errorf("%s: IsRetryable=%v, want %v", tc.name, IsRetryable(err), tc.retryable)
		}
		if !strings.Contains(ae.Message, tc.mention) {
			t.Errorf("%s: %q missing from message: %q", tc.name, tc.mention, ae.Message)
		}
		if strings.Contains(ae.Message, "name taken") || strings.Contains(ae.Message, `"x"`) {
			t.Errorf("%s: server body text was copied into the message: %q", tc.name, ae.Message)
		}
	}
}

func TestErrorDetailIgnoresUnexpectedShapes(t *testing.T) {
	for _, body := range []string{
		``, `not json`, `[]`, `{"code":500}`, `{"errorCode":"bad code; rm -rf"}`,
		`{"errorCode":"ACTIVE_FLOW_NOT_SET","flowId":"<script>"}`, `{"errorCode":"ACTIVE_FLOW_NOT_SET","flowId":42}`,
	} {
		code, flowID := errorDetail([]byte(body))
		if flowID != "" || (code != "" && code != CodeActiveFlowNotSet) {
			t.Errorf("%s: code=%q flowID=%q", body, code, flowID)
		}
	}
}
