package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testRunJSON = `{"runId":"7c1d","flowId":"3f0c","status":"queued","document":{"documentUuid":"a91b","projectDocumentId":812,"name":"계약서.pdf"},"lastRunAt":null}`

func TestStartTestRunFileStreamsMultipart(t *testing.T) {
	var gotPath, gotField, gotName, gotContent string
	var gotLength int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotLength = r.Method+" "+r.URL.Path, r.ContentLength
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		part, err := mr.NextPart()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotField, gotName = part.FormName(), part.FileName()
		b, _ := io.ReadAll(part)
		gotContent = string(b)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(testRunJSON))
	}))
	defer srv.Close()

	p := writeTempFile(t, "계약서.pdf", "pdf-bytes")
	run, err := New(srv.URL, "k", 5*time.Second, false).StartTestRunFile(context.Background(), "3f0c", p)
	if err != nil {
		t.Fatalf("StartTestRunFile: %v", err)
	}
	if gotPath != "POST /api/v1/external/flows/3f0c/test-runs" {
		t.Errorf("request: %s", gotPath)
	}
	if gotField != "file" || gotName != "계약서.pdf" || gotContent != "pdf-bytes" {
		t.Errorf("multipart: field=%q name=%q content=%q", gotField, gotName, gotContent)
	}
	if gotLength != -1 {
		t.Errorf("must stream without buffering the whole body (no Content-Length), got %d", gotLength)
	}
	want := TestRun{RunID: "7c1d", FlowID: "3f0c", Status: "queued", Document: TestRunDocument{DocumentUUID: "a91b", ProjectDocumentID: 812, Name: "계약서.pdf"}}
	if run.RunID != want.RunID || run.Document != want.Document || run.LastRunAt != nil || run.Status != "queued" {
		t.Errorf("response parse: %+v", run)
	}
}

func TestStartTestRunDocumentSendsJSON(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusAccepted, testRunJSON)
	run, err := c.StartTestRunDocument(context.Background(), "3f0c", "550e")
	if err != nil {
		t.Fatalf("StartTestRunDocument: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/external/flows/3f0c/test-runs" {
		t.Errorf("request: %s %s", got.method, got.path)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(got.body), &body); err != nil || len(body) != 1 || body["documentUuid"] != "550e" {
		t.Errorf("the body is a single documentUuid: %s", got.body)
	}
	if run.RunID != "7c1d" {
		t.Errorf("runId: %+v", run)
	}
}

func TestGetAndStopTestRun(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, strings.Replace(testRunJSON, `"queued"`, `"succeeded"`, 1))
	run, err := c.GetTestRun(context.Background(), "3f0c", "7c1d")
	if err != nil || got.method != http.MethodGet || got.path != "/api/v1/external/flows/3f0c/test-runs/7c1d" || run.Status != "succeeded" {
		t.Errorf("GetTestRun: %v %s %s %+v", err, got.method, got.path, run)
	}
	run, err = c.StopTestRun(context.Background(), "3f0c", "7c1d")
	if err != nil || got.method != http.MethodPost || got.path != "/api/v1/external/flows/3f0c/test-runs/7c1d/stop" || got.body != "" || run.Status != "succeeded" {
		t.Errorf("StopTestRun: %v %s %s body=%q %+v", err, got.method, got.path, got.body, run)
	}
}

func TestStartTestRunWithoutRunIDIsError(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusAccepted, `{"flowId":"3f0c","status":"queued"}`)
	if _, err := c.StartTestRunDocument(context.Background(), "3f0c", "550e"); err == nil || !strings.Contains(err.Error(), "runId") {
		t.Fatalf("a response without runId is an error: %v", err)
	}
}

func TestTestRunErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   string
	}{
		{"restricted", 403, `{"code":"TEST_RUN_SOURCE_RESTRICTED"}`, CodeTestRunSourceRestricted, "Upload that file directly"},
		{"forbidden", 403, `{}`, "", "flow.edit_run"},
		{"not found", 404, `{}`, "", "cannot see its original file"},
		{"bad request", 400, `{}`, "", "exactly one"},
		{"too large", 413, `{}`, "", "100MB"},
		{"unsupported", 415, `{}`, "", "file type"},
		{"bridge", 502, `{}`, "", "session"},
		{"unavailable", 503, `{"code":"WORKFLOW_UNAVAILABLE"}`, CodeWorkflowUnavailable, "WORKFLOW_UNAVAILABLE"},
	} {
		var got capture
		c := jsonServer(t, &got, tc.status, tc.body)
		_, err := c.StartTestRunDocument(context.Background(), "3f0c", "550e")
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || ae.Code != tc.code || !strings.Contains(ae.Message, tc.want) {
			t.Errorf("%s: %#v", tc.name, err)
		}
	}

	var got capture
	_, err := jsonServer(t, &got, 404, `{}`).GetTestRun(context.Background(), "3f0c", "7c1d")
	if err == nil || !strings.Contains(err.Error(), "Test run not found") {
		t.Errorf("status query 404: %v", err)
	}
}
