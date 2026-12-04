package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClassifyHTTPError(t *testing.T) {
	cases := []struct {
		op            string // empty means "GET /x"
		status        int
		retryable     bool
		notExportable bool
	}{
		{"", http.StatusUnauthorized, false, false},
		{"", http.StatusForbidden, false, false},
		{"", http.StatusNotFound, false, false},
		{opExportDocument, http.StatusConflict, false, true}, // 409 is NotExportable only on the export route
		{"", http.StatusRequestEntityTooLarge, false, false},
		{"", http.StatusUnsupportedMediaType, false, false},
		{"", http.StatusInternalServerError, true, false},
		{"", http.StatusBadGateway, true, false},
		{"", http.StatusBadRequest, false, false},
	}
	for _, tc := range cases {
		op := tc.op
		if op == "" {
			op = "GET /x"
		}
		err := classifyHTTPError(op, tc.status, nil)
		if err == nil {
			t.Fatalf("status %d: expected an error, got nil", tc.status)
		}
		var ae *APIError
		if !errors.As(err, &ae) {
			t.Fatalf("status %d: expected *APIError, got %T", tc.status, err)
		}
		if ae.Status != tc.status {
			t.Errorf("status %d: APIError.Status=%d", tc.status, ae.Status)
		}
		if IsRetryable(err) != tc.retryable {
			t.Errorf("status %d: IsRetryable=%v, want %v", tc.status, IsRetryable(err), tc.retryable)
		}
		if IsNotExportable(err) != tc.notExportable {
			t.Errorf("status %d: IsNotExportable=%v, want %v", tc.status, IsNotExportable(err), tc.notExportable)
		}
		if ae.Message == "" {
			t.Errorf("status %d: empty message", tc.status)
		}
	}
}

// The API key must not appear anywhere in the error message or Op (R13).
func TestErrorNeverLeaksAPIKey(t *testing.T) {
	const secret = "aidf_super_secret_key_123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	c := New(srv.URL, secret, 5*time.Second, false)
	_, err := c.ListProjects(context.Background())
	if err == nil {
		t.Fatal("expected an error for 403, got nil")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("the API key was exposed in the error message: %q", err.Error())
	}
	var ae *APIError
	if errors.As(err, &ae) && strings.Contains(ae.Op, secret) {
		t.Errorf("the API key was exposed in APIError.Op: %q", ae.Op)
	}
}

// A 409 on the export route must stay NOT_EXPORTABLE as it is today.
// The parse_file polling loop and check_result branch on this signal: "not retrievable yet → back to polling" (KTD5).
func TestClassify409ExportOpStaysNotExportable(t *testing.T) {
	err := classifyHTTPError(opExportDocument, http.StatusConflict, nil)
	if !IsNotExportable(err) {
		t.Fatalf("a 409 on the export op must be NotExportable: %v", err)
	}
	if !strings.Contains(err.Error(), "NOT_EXPORTABLE") {
		t.Errorf("NOT_EXPORTABLE missing from the message: %q", err.Error())
	}
}

// A 409 on non-export routes (folder deletion etc.) is a generic conflict.
// It shows no export wording and does not set NotExportable, the polling control signal.
func TestClassify409NonExportOpIsPlainConflict(t *testing.T) {
	const op = "DELETE /projects/{id}/folders/{folderId}"
	err := classifyHTTPError(op, http.StatusConflict, nil)
	if IsNotExportable(err) {
		t.Fatalf("NotExportable was set on a 409 from a non-export op: %v", err)
	}
	var ae *APIError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *APIError, got %T", err)
	}
	if ae.Status != http.StatusConflict {
		t.Errorf("APIError.Status=%d, want 409", ae.Status)
	}
	if strings.Contains(strings.ToLower(ae.Message), "export") {
		t.Errorf("export wording exposed on an unrelated 409: %q", ae.Message)
	}
}

// NO_FINAL_RESULT is a 409 on the export route that never clears, so it must not be the polling signal.
func TestClassify409NoFinalResultIsNotPollingSignal(t *testing.T) {
	err := classifyHTTPError(opExportDocument, http.StatusConflict, []byte(`{"code":"NO_FINAL_RESULT"}`))
	if IsNotExportable(err) {
		t.Fatalf("NO_FINAL_RESULT must not be NotExportable: %v", err)
	}
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != CodeNoFinalResult || ae.Retryable {
		t.Fatalf("got %+v", err)
	}
	if !strings.Contains(ae.Message, "NO_FINAL_RESULT") || !strings.Contains(ae.Message, "will not change") {
		t.Errorf("message: %q", ae.Message)
	}
	// A plain NOT_EXPORTABLE body is still the polling signal.
	if !IsNotExportable(classifyHTTPError(opExportDocument, http.StatusConflict, []byte(`{"code":"NOT_EXPORTABLE","status":"processing"}`))) {
		t.Error("NOT_EXPORTABLE body must stay NotExportable")
	}
}

// If the opExportDocument constant diverges from the label ExportDocumentTo actually passes,
// the back-to-polling signal of export 409 silently disappears. This pins the two together end to end.
func TestExportOpLabelMatchesExportDocumentTo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "NOT_EXPORTABLE", http.StatusConflict)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	err := c.ExportDocumentTo(context.Background(), "uuid-1", io.Discard, 0)
	if !IsNotExportable(err) {
		t.Fatalf("export 409 is not NotExportable — opExportDocument may have diverged from the label in client.go: %v", err)
	}
}

// A 502 on routes that do not go through the workflow engine is not an engine session failure. Flow routes keep theirs.
func TestBadGatewayTextByRoute(t *testing.T) {
	for _, op := range []string{opReviewPages, opReviewWrite, opReviewFiles, opReviewSettings, opListAssignments, opReplaceAssignment, opFolderVisibility} {
		e := classifyHTTPError(op, http.StatusBadGateway, []byte(`{"statusCode":502}`)).(*APIError)
		if strings.Contains(e.Message, "session") || !strings.Contains(e.Message, "AIDF transient error (502)") || !e.Retryable {
			t.Errorf("%s: %q", op, e.Message)
		}
	}
	for _, op := range []string{opFlowTraces, opProjectFlows, opStartBatchJob} {
		if e := classifyHTTPError(op, http.StatusBadGateway, nil).(*APIError); e.Message != bridgeFailed {
			t.Errorf("%s: %q", op, e.Message)
		}
	}
	// The route message stays.
	if e := classifyHTTPError(opReviewWrite, http.StatusConflict, nil); !strings.Contains(e.Error(), "lockVersion") {
		t.Errorf("review 409: %v", e)
	}
}

func TestDocumentTraceErrorText(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		want      string
		retryable bool
	}{
		{404, `{"code":"TRACE_NOT_AVAILABLE","message":"x"}`, "has never run", false},
		{404, `{"code":"DOCUMENT_NOT_FOUND","message":"x"}`, "Document not found (404): check that projectDocumentId", false},
		{502, `{"code":"TRACE_NOT_READY","message":"x"}`, "not stored on the log server yet", true},
		{502, `{"code":"TRACE_UPSTREAM_UNAVAILABLE","message":"x"}`, "log server is unreachable", true},
		{502, `{}`, "again shortly", true},
	}
	for _, tc := range cases {
		e := classifyHTTPError(opDocumentTrace, tc.status, []byte(tc.body)).(*APIError)
		if !strings.Contains(e.Message, tc.want) || strings.Contains(e.Message, "session") || e.Retryable != tc.retryable {
			t.Errorf("%d %s: %q retry=%v", tc.status, tc.body, e.Message, e.Retryable)
		}
	}
	// The same code does not apply on other routes.
	if e := classifyHTTPError("GET /x", 404, []byte(`{"code":"TRACE_NOT_AVAILABLE"}`)); strings.Contains(e.Error(), "never run") {
		t.Errorf("other route: %v", e)
	}
}

func TestFolderRoutesNotFoundText(t *testing.T) {
	for op, want := range map[string]string{
		opRenameFolder:        "The folder is not in the project",
		opInheritedVisibility: "The folder is not in the project",
		opFolderVisibility:    "not project members",
		opFolderAccess:        "Project not found",
	} {
		if e := classifyHTTPError(op, 404, nil); !strings.Contains(e.Error(), want) || strings.Contains(e.Error(), "Document") {
			t.Errorf("%s: %v", op, e)
		}
	}
}

// The server reason is collapsed to one line, has the API key masked, and is truncated.
func TestServerReason(t *testing.T) {
	reason := func(body, secret string) string {
		var ae APIError
		setServerReason(&ae, []byte(body), secret)
		return ae.ServerMessage
	}
	if got := reason(`{"message":"bad\n\tkey sk-123 \u001b[31m"}`, "sk-123"); got != "bad key *** [31m" {
		t.Errorf("one line, masked: %q", got)
	}
	if got := reason(`{"message":["a","b"]}`, ""); got != "a; b" {
		t.Errorf("array: %q", got)
	}
	if got := []rune(reason(`{"message":"`+strings.Repeat("가", 400)+`"}`, "")); len(got) != maxServerReason+1 {
		t.Errorf("length: %d", len(got))
	}
	if got := reason(`not json`, ""); got != "" {
		t.Errorf("not JSON: %q", got)
	}
}

// Sent values are masked in the original before collapsing and truncating. Longer values are masked first, so a value containing another is not left behind.
func TestRedactServer(t *testing.T) {
	var ae APIError
	setServerReason(&ae, []byte(`{"message":"login admin / admin123 failed; pw=\"pa  ss\" `+strings.Repeat("x", 290)+`topsecret"}`), "")
	ae.RedactServer([]string{"admin", "admin123", "pa  ss", "topsecret"})
	for _, leak := range []string{"admin", "123", "pa ss", "pa  ss", "top"} {
		if strings.Contains(ae.ServerMessage, leak) {
			t.Errorf("%q remains: %q", leak, ae.ServerMessage)
		}
	}
	if !strings.HasPrefix(ae.ServerMessage, "login *** / *** failed; pw=\"***\"") {
		t.Errorf("masked result: %q", ae.ServerMessage)
	}
	var none APIError
	none.RedactServer([]string{"x"})
	if none.ServerMessage != "" {
		t.Errorf("error without a reason: %q", none.ServerMessage)
	}
}
