package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	docsPath = "/api/v1/projects/Abc123/documents"
	docUUIDA = "3f2b1c9e-8d4a-4f6b-9c1e-2a7d5e8f0b13"
	docUUIDB = "4a3c2d1e-9e5b-4a7c-8d2f-3b8e6f9a1c24"
	docUUIDC = "5b4d3e2f-0f6c-4b8d-9e3a-4c9f7a0b2d35"
)

// runFake returns a fake with a fixed run-selected response and a function that calls run_documents.
func runFake(t *testing.T, runJSON string) (*fakeAIDF, func(RunDocumentsInput) (RunDocumentsOutput, error)) {
	t.Helper()
	f := &fakeAIDF{projectsJSON: `[{"id":"Abc123","name":"법제처"}]`, runJSON: runJSON}
	h := runDocumentsHandler(f.start(t), fastCfg(t.TempDir(), 2*time.Second))
	return f, func(in RunDocumentsInput) (RunDocumentsOutput, error) {
		_, out, err := h(context.Background(), nil, in)
		return out, err
	}
}

// runBody decodes the run-selected body the fake received.
func runBody(t *testing.T, f *fakeAIDF) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(f.lastRunBody), &body); err != nil {
		t.Fatalf("parse run-selected body: %v (%q)", err, f.lastRunBody)
	}
	return body
}

func int64p(v int64) *int64 { return &v }

// ── list_documents ────────────────────────────────────────────────────────────

func TestListDocumentsToolDefaultsAndMapping(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", docsPath): {body: `{"items":[{"id":7,"documentId":42,"documentUuid":"` + docUUIDA + `","documentName":"a.pdf","folderId":null,"flowStatus":null,"lastRunAt":null,"isOldVersion":false,"pageCount":3}],"nextCursor":null,"hasMore":false,"totalCount":1}`},
	})

	_, out, err := listDocumentsHandler(client, cfg)(context.Background(), nil, ListDocumentsInput{})
	if err != nil {
		t.Fatalf("list_documents: %v", err)
	}
	c := f.seen(route("GET", docsPath))
	if c == nil || c.query != "limit=100" {
		t.Errorf("only the default limit 100 should be sent: %+v", c)
	}
	if len(out.Items) != 1 || out.HasMore || out.NextCursor != "" || out.TotalCount == nil || *out.TotalCount != 1 || out.Message != "" {
		t.Fatalf("output mismatch: %+v", out)
	}
	it := out.Items[0]
	if it.ProjectDocumentID != 7 || it.DocumentID != 42 || it.DocumentUUID != docUUIDA || it.Name != "a.pdf" ||
		it.FolderID != nil || it.FlowStatus != nil || it.PageCount != 3 {
		t.Errorf("item mapping mismatch: %+v", it)
	}
}

func TestListDocumentsToolSendsFiltersAndHintsNextPage(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", docsPath): {body: `{"items":[],"nextCursor":"CUR3","hasMore":true}`},
	})

	_, out, err := listDocumentsHandler(client, cfg)(context.Background(), nil, ListDocumentsInput{
		FolderID:          33,
		IncludeSubfolders: true,
		FlowStatus:        []string{"uploaded", " FAILED "},
		Query:             "별표",
		Cursor:            "CUR2",
		Limit:             500,
	})
	if err != nil {
		t.Fatalf("list_documents: %v", err)
	}
	c := f.seen(route("GET", docsPath))
	if c == nil {
		t.Fatal("no document list call")
	}
	q, _ := url.ParseQuery(c.query)
	want := url.Values{
		"limit":             {"100"},
		"folderId":          {"33"},
		"includeSubfolders": {"true"},
		"flowStatus":        {"UPLOADED,FAILED"},
		"q":                 {"별표"},
		"cursor":            {"CUR2"},
	}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query mismatch:\n got  %v\n want %v", q, want)
	}
	if !out.HasMore || out.NextCursor != "CUR3" || out.TotalCount != nil {
		t.Errorf("page metadata mismatch: %+v", out)
	}
	if !strings.Contains(out.Message, "has_more") || !strings.Contains(out.Message, "cursor") {
		t.Errorf("no continue-fetching hint: %q", out.Message)
	}
}

func TestListDocumentsToolRejectsBadInputWithoutCall(t *testing.T) {
	cases := map[string]ListDocumentsInput{
		"unknown status":  {FlowStatus: []string{"DONE"}},
		"negative folder": {FolderID: -1},
		"negative limit":  {Limit: -5},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			f, client, cfg := opsFake(t, map[string]opsRoute{
				route("GET", docsPath): {body: `{"items":[],"nextCursor":null,"hasMore":false}`},
			})
			if _, _, err := listDocumentsHandler(client, cfg)(context.Background(), nil, in); err == nil {
				t.Fatal("expected an error, got nil")
			}
			if n := f.opsCallCount(); n != 0 {
				t.Errorf("validation failed but AIDF was called %d time(s)", n)
			}
		})
	}
}

func TestListDocumentsToolDataAccessDeniedIsError(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", docsPath): {body: `{"dataAccessDenied":true,"message":"no"}`},
	})
	if _, _, err := listDocumentsHandler(client, cfg)(context.Background(), nil, ListDocumentsInput{}); err == nil {
		t.Fatal("a permission denied response must be an error")
	}
}

// The SDK validates structured results against the output schema, so items with null fields must pass through an MCP call.
func TestListDocumentsThroughMCP(t *testing.T) {
	f := &fakeAIDF{
		projectsJSON: `[{"id":"Abc123","name":"법제처"}]`,
		ops: map[string]opsRoute{
			route("GET", docsPath): {body: `{"items":[{"id":7,"documentId":42,"documentUuid":"` + docUUIDA + `","documentName":"a.pdf","folderId":null,"flowStatus":null,"lastRunAt":null,"flowErrorMessage":null,"pageCount":0}],"nextCursor":null,"hasMore":false,"totalCount":1}`},
		},
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, f.start(t), fastCfg(t.TempDir(), time.Second), nil)
	ctx := context.Background()
	cs := connectClient(t, ctx, server)

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_documents", Arguments: map[string]any{"include_subfolders": true}})
	if err != nil {
		t.Fatalf("call tool: %v", err)
	}
	if res.IsError {
		t.Fatalf("tool returned an error: %+v", res.Content)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(b), `"document_uuid":"`+docUUIDA+`"`) {
		t.Errorf("structured output has no documents: %s", b)
	}
}

// ── run_documents ─────────────────────────────────────────────────────────────

const runOK = `{"sentCount":2,"dispatchedDocumentIds":[42,43],"skipped":[],"skippedCounts":{},"limitReached":false}`

func TestRunDocumentsByUUIDsDedupesAndSendsLimit(t *testing.T) {
	f, call := runFake(t, runOK)

	out, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA, strings.ToUpper(docUUIDB), docUUIDA}})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	want := map[string]any{
		"projectId":     "Abc123",
		"documentUuids": []any{docUUIDA, docUUIDB},
		"limit":         50.0,
	}
	if got := runBody(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("body mismatch:\n got  %v\n want %v", got, want)
	}
	if out.SentCount != 2 || !reflect.DeepEqual(out.DispatchedDocumentIDs, []int64{42, 43}) || out.NotSentCount != 0 || out.LimitReached {
		t.Errorf("output mismatch: %+v", out)
	}
}

// With more UUIDs than max_count, only the front of the input order is sent and the rest is reported as a count.
func TestRunDocumentsCapsUUIDsAtMaxCount(t *testing.T) {
	f, call := runFake(t, runOK)

	out, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDC, docUUIDA, docUUIDB}, MaxCount: 2})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	body := runBody(t, f)
	if !reflect.DeepEqual(body["documentUuids"], []any{docUUIDC, docUUIDA}) || body["limit"] != 2.0 {
		t.Errorf("only the first 2 should be sent with limit 2: %v", body)
	}
	if out.NotSentCount != 1 {
		t.Errorf("expected not_sent_count=1: %+v", out)
	}
	if !strings.Contains(out.Message, "list_documents") {
		t.Errorf("no hint about the remaining documents: %q", out.Message)
	}
}

func TestRunDocumentsByFolderBody(t *testing.T) {
	f, call := runFake(t, `{"sentCount":20,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{"ALREADY_LATEST":120,"IN_PROGRESS":3},"limitReached":true}`)

	out, err := call(RunDocumentsInput{FolderID: int64p(12), IncludeSubfolders: true, MaxCount: 20})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	want := map[string]any{
		"projectId":         "Abc123",
		"folderId":          12.0,
		"includeSubfolders": true,
		"includeFailed":     false,
		"limit":             20.0,
	}
	if got := runBody(t, f); !reflect.DeepEqual(got, want) {
		t.Errorf("body mismatch:\n got  %v\n want %v", got, want)
	}
	if !out.LimitReached || out.SkippedCounts["ALREADY_LATEST"] != 120 || out.SkippedCounts["IN_PROGRESS"] != 3 {
		t.Errorf("limit / reason count mismatch: %+v", out)
	}
	if !strings.Contains(out.Message, "repeat the same call") {
		t.Errorf("no folder-mode repeat hint: %q", out.Message)
	}
	if !strings.Contains(out.Message, "covers only the range read") {
		t.Errorf("folder mode at the limit must say ALREADY_LATEST is a partial count: %q", out.Message)
	}
}

// Without hitting the limit, ALREADY_LATEST counts the whole folder, so no partial-count hint is added.
func TestRunDocumentsFolderFullScanHasNoPartialCountNote(t *testing.T) {
	_, call := runFake(t, `{"sentCount":2,"dispatchedDocumentIds":[1,2],"skipped":[],"skippedCounts":{"ALREADY_LATEST":5},"limitReached":false}`)
	out, err := call(RunDocumentsInput{FolderID: int64p(12), MaxCount: 20})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if strings.Contains(out.Message, "covers only the range read") {
		t.Errorf("partial-count hint added although the limit was not reached: %q", out.Message)
	}
}

func TestRunDocumentsByFolderIncludeFailedBody(t *testing.T) {
	f, call := runFake(t, runOK)
	if _, err := call(RunDocumentsInput{FolderID: int64p(12), IncludeFailed: true}); err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if body := runBody(t, f); body["includeFailed"] != true || body["includeSubfolders"] != false {
		t.Errorf("include_failed=true must be sent as includeFailed: %v", body)
	}
}

// Folder mode excludes previously failed documents by default, so when some were excluded it explains how to re-run them and warns about repeated failures.
func TestRunDocumentsPreviouslyFailedHint(t *testing.T) {
	cases := []struct {
		name          string
		skippedCounts string
		includeFailed bool
		wantHint      bool
	}{
		{"excluded by default", `{"PREVIOUSLY_FAILED":2}`, false, true},
		{"nothing excluded", `{"ALREADY_LATEST":5}`, false, false},
		{"already opted in", `{"PREVIOUSLY_FAILED":2}`, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[],"skipped":[],"skippedCounts":`+tc.skippedCounts+`,"limitReached":false}`)
			out, err := call(RunDocumentsInput{FolderID: int64p(12), IncludeFailed: tc.includeFailed})
			if err != nil {
				t.Fatalf("run_documents: %v", err)
			}
			hint := strings.Contains(out.Message, "include_failed=true") && strings.Contains(out.Message, "flow_error_message")
			if hint != tc.wantHint {
				t.Errorf("re-run hint expected %v, got %v: %q", tc.wantHint, hint, out.Message)
			}
			if tc.wantHint && !strings.Contains(out.Message, "previously failed or stopped: 2") {
				t.Errorf("skip summary lacks the reason label: %q", out.Message)
			}
		})
	}
}

func TestRunDocumentsPassesSkipped(t *testing.T) {
	_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[],"skipped":[{"documentId":null,"documentUuid":"`+docUUIDA+`","reason":"NOT_IN_PROJECT"},{"documentId":43,"documentUuid":"`+docUUIDB+`","reason":"IN_PROGRESS"}],"skippedCounts":{"NOT_IN_PROJECT":1,"IN_PROGRESS":1},"limitReached":false}`)

	out, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA, docUUIDB}})
	if err != nil {
		t.Fatalf("0 documents is not an error unless the run was blocked: %v", err)
	}
	if out.SentCount != 0 || out.SkippedTotal != 2 || len(out.Skipped) != 2 || out.SkippedTruncated {
		t.Fatalf("skipped mismatch: %+v", out)
	}
	if s := out.Skipped[0]; s.DocumentUUID != docUUIDA || s.DocumentID != nil || s.Reason != "NOT_IN_PROJECT" {
		t.Errorf("not-found UUID item mismatch: %+v", s)
	}
	if s := out.Skipped[1]; s.DocumentID == nil || *s.DocumentID != 43 || s.Reason != "IN_PROGRESS" {
		t.Errorf("in-progress item mismatch: %+v", s)
	}
	if !strings.Contains(out.Message, "already queued or processing: 1") || !strings.Contains(out.Message, "not in the project: 1") {
		t.Errorf("no reason summary for 0 sent: %q", out.Message)
	}
}

func TestRunDocumentsCapsSkippedList(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"sentCount":0,"dispatchedDocumentIds":[],"skipped":[`)
	for i := 0; i < 150; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"documentId":%d,"documentUuid":"u","reason":"ALREADY_LATEST"}`, i+1)
	}
	b.WriteString(`],"skippedCounts":{"ALREADY_LATEST":150},"limitReached":false}`)
	_, call := runFake(t, b.String())

	out, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA}})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if len(out.Skipped) != maxToolItems || out.SkippedTotal != 150 || !out.SkippedTruncated {
		t.Errorf("skipped must be cut to %d with the full count: len=%d total=%d truncated=%v",
			maxToolItems, len(out.Skipped), out.SkippedTotal, out.SkippedTruncated)
	}
}

func TestRunDocumentsBlockedReasonIsError(t *testing.T) {
	for _, reason := range []string{"NO_ACTIVE_FLOW", "FLOW_HAS_ERRORS"} {
		t.Run(reason, func(t *testing.T) {
			_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[],"blockedReason":"`+reason+`","skipped":[],"skippedCounts":{},"limitReached":false}`)
			if _, err := call(RunDocumentsInput{FolderID: int64p(12)}); err == nil || !strings.Contains(err.Error(), "flow") {
				t.Fatalf("expected a flow hint error: %v", err)
			}
		})
	}
}

// Even with 200, a missing skippedCounts means a server that does not know the new contract, so stop.
func TestRunDocumentsOldServerIsError(t *testing.T) {
	_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[]}`)
	if _, err := call(RunDocumentsInput{FolderID: int64p(12)}); err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("expected an old-server error: %v", err)
	}
}

// Documents moved to PENDING but not accepted by the workflow are reported as accept failures, not "nothing to run".
func TestRunDocumentsReportsRejectedTriggers(t *testing.T) {
	_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[93],"skipped":[],"skippedCounts":{},"limitReached":true}`)
	out, err := call(RunDocumentsInput{FolderID: int64p(19), MaxCount: 1})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if strings.Contains(out.Message, "No documents need to run") || !strings.Contains(out.Message, "1 document(s) were marked FAILED by AIDF because the workflow did not accept") {
		t.Errorf("expected an accept-failure hint: %q", out.Message)
	}
}

// Newer AIDF responds once documents are queued and triggers the workflow afterwards, so sentCount equals the
// dispatched count even when the workflow later refuses some. Older AIDF counted only accepted runs in sentCount.
// The same response shape covers both, so the message must be right for either.
func TestRunDocumentsRejectionNotesOldAndNewServer(t *testing.T) {
	const queuedLater = "become FAILED shortly afterwards"
	const rejectedNow = "were marked FAILED by AIDF because the workflow did not accept"
	cases := []struct {
		name      string
		body      string
		headline  string
		want      []string
		forbidden []string
	}{
		{"new server accepted", `{"sentCount":2,"dispatchedDocumentIds":[42,43],"skipped":[],"skippedCounts":{},"limitReached":false}`,
			"AIDF accepted 2 document(s) for the workflow run.", []string{queuedLater, `flow_status=["FAILED"]`, "flow_error_message"}, []string{rejectedNow}},
		{"old server partly rejected", `{"sentCount":1,"dispatchedDocumentIds":[42,43],"skipped":[],"skippedCounts":{},"limitReached":false}`,
			"AIDF accepted 1 document(s) for the workflow run.", []string{"1 document(s) " + rejectedNow}, []string{queuedLater}},
		{"old server all rejected", `{"sentCount":0,"dispatchedDocumentIds":[42,43],"skipped":[],"skippedCounts":{},"limitReached":false}`,
			"No documents were accepted for the run.", []string{"2 document(s) " + rejectedNow}, []string{queuedLater, "No documents need to run"}},
		{"nothing to run", `{"sentCount":0,"dispatchedDocumentIds":[],"skipped":[],"skippedCounts":{},"limitReached":false}`,
			"No documents were accepted for the run.", []string{"No documents need to run"}, []string{queuedLater, rejectedNow}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, call := runFake(t, tc.body)
			out, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA, docUUIDB}})
			if err != nil {
				t.Fatalf("run_documents: %v", err)
			}
			if !strings.HasPrefix(out.Message, tc.headline) {
				t.Errorf("headline mismatch: want prefix %q, got %q", tc.headline, out.Message)
			}
			for _, s := range tc.want {
				if !strings.Contains(out.Message, s) {
					t.Errorf("message lacks %q: %q", s, out.Message)
				}
			}
			for _, s := range tc.forbidden {
				if strings.Contains(out.Message, s) {
					t.Errorf("message must not contain %q: %q", s, out.Message)
				}
			}
		})
	}
}

// Older servers reject unknown fields (documentUuids, folderId, limit) with 400 (observed locally).
func TestRunDocumentsOldServer400NamesServerVersion(t *testing.T) {
	f, call := runFake(t, `{"message":["property documentUuids should not exist"],"error":"Bad Request","statusCode":400}`)
	f.runStatus = 400
	_, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA}})
	if err == nil || !strings.Contains(err.Error(), "AIDF server version") {
		t.Fatalf("expected an error mentioning the server version: %v", err)
	}
}

func TestRunDocumentsRejectsBadInputWithoutCall(t *testing.T) {
	cases := map[string]RunDocumentsInput{
		"neither":                {},
		"both":                   {DocumentUUIDs: []string{docUUIDA}, FolderID: int64p(12)},
		"subfolders without dir": {DocumentUUIDs: []string{docUUIDA}, IncludeSubfolders: true},
		"failed without dir":     {DocumentUUIDs: []string{docUUIDA}, IncludeFailed: true},
		"negative folder":        {FolderID: int64p(-3)},
		"bad uuid":               {DocumentUUIDs: []string{docUUIDA, "42"}},
		"max_count too big":      {FolderID: int64p(12), MaxCount: 201},
		"max_count negative":     {FolderID: int64p(12), MaxCount: -1},
		"both with root":         {DocumentUUIDs: []string{docUUIDA}, FolderID: int64p(0)},
		"subfolders only":        {IncludeSubfolders: true},
		"failed only":            {IncludeFailed: true},
		"cursor without folder":  {DocumentUUIDs: []string{docUUIDA}, Cursor: "MjAyNnw0Mg"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			f, call := runFake(t, runOK)
			if _, err := call(in); err == nil {
				t.Fatal("expected an error, got nil")
			}
			if f.runCalls != 0 {
				t.Errorf("validation failed but run-selected was called %d time(s)", f.runCalls)
			}
		})
	}
}

// folder_id 0 is the root, and with include_subfolders the whole project (same scope rules as list_documents).
func TestRunDocumentsRootAndProjectBodies(t *testing.T) {
	cases := []struct {
		name string
		in   RunDocumentsInput
		want map[string]any
	}{
		{"root direct", RunDocumentsInput{FolderID: int64p(0)}, map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": false, "includeFailed": false, "limit": 50.0,
		}},
		{"whole project", RunDocumentsInput{FolderID: int64p(0), IncludeSubfolders: true}, map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": true, "includeFailed": false, "limit": 50.0,
		}},
		{"root include failed", RunDocumentsInput{FolderID: int64p(0), IncludeFailed: true, MaxCount: 10}, map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": false, "includeFailed": true, "limit": 10.0,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, call := runFake(t, runOK)
			if _, err := call(tc.in); err != nil {
				t.Fatalf("run_documents: %v", err)
			}
			if got := runBody(t, f); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("body mismatch:\n got  %v\n want %v", got, tc.want)
			}
		})
	}
}

// Root and project runs are folder mode too, so they get the repeat, partial-count and previously-failed hints.
func TestRunDocumentsRootRunGetsFolderModeHints(t *testing.T) {
	_, call := runFake(t, `{"sentCount":50,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{"ALREADY_LATEST":7,"PREVIOUSLY_FAILED":2},"limitReached":true}`)
	out, err := call(RunDocumentsInput{FolderID: int64p(0), IncludeSubfolders: true})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	for _, must := range []string{"repeat the same call", "covers only the range read", "include_failed=true"} {
		if !strings.Contains(out.Message, must) {
			t.Errorf("root/project run message lacks %q: %q", must, out.Message)
		}
	}
	if strings.Contains(out.Message, "call again with those UUIDs") {
		t.Errorf("folder mode got the document_uuids mode hint: %q", out.Message)
	}
}

// folder_id 0 and omitted are told apart at the JSON boundary. 0 runs the root; a call without arguments runs nothing.
func TestRunDocumentsThroughMCPFolderZeroVsOmitted(t *testing.T) {
	cases := []struct {
		name     string
		args     map[string]any
		wantRun  bool
		wantBody map[string]any
	}{
		{"folder_id 0", map[string]any{"folder_id": 0}, true, map[string]any{
			"projectId": "Abc123", "folderId": 0.0, "includeSubfolders": false, "includeFailed": false, "limit": 50.0,
		}},
		{"no arguments", map[string]any{}, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeAIDF{projectsJSON: `[{"id":"Abc123","name":"법제처"}]`, runJSON: runOK}
			server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
			Register(server, f.start(t), fastCfg(t.TempDir(), time.Second), nil)
			ctx := context.Background()
			cs := connectClient(t, ctx, server)

			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "run_documents", Arguments: tc.args})
			if err != nil {
				t.Fatalf("call tool: %v", err)
			}
			if res.IsError == tc.wantRun {
				t.Fatalf("IsError=%v but expected run %v: %+v", res.IsError, tc.wantRun, res.Content)
			}
			if !tc.wantRun {
				if f.runCalls != 0 {
					t.Errorf("call without arguments called run-selected %d time(s)", f.runCalls)
				}
				return
			}
			if got := runBody(t, f); !reflect.DeepEqual(got, tc.wantBody) {
				t.Errorf("body mismatch:\n got  %v\n want %v", got, tc.wantBody)
			}
		})
	}
}

// An invalid UUID must be named: AIDF rejects the whole call with an unexplained 400.
func TestRunDocumentsBadUUIDNamesTheValue(t *testing.T) {
	_, call := runFake(t, runOK)
	_, err := call(RunDocumentsInput{DocumentUUIDs: []string{docUUIDA, "doc-42"}})
	if err == nil || !strings.Contains(err.Error(), "doc-42") {
		t.Fatalf("expected an error naming the bad value: %v", err)
	}
}

func TestDocumentToolsRegisteredWithNotices(t *testing.T) {
	f := &fakeAIDF{projectsJSON: `[]`}
	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, f.start(t), fastCfg(t.TempDir(), time.Second), nil)
	ctx := context.Background()
	cs := connectClient(t, ctx, server)

	lt, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	desc := map[string]string{}
	for _, tool := range lt.Tools {
		desc[tool.Name] = tool.Description
	}
	if !strings.Contains(desc["list_documents"], "has_more") || !strings.Contains(desc["list_documents"], "UPLOADED") {
		t.Errorf("list_documents description lacks the continue-fetching / not-run filter hints: %q", desc["list_documents"])
	}
	if !strings.Contains(desc["list_documents"], "With query") {
		t.Errorf("list_documents description lacks the hint that query searches subfolders: %q", desc["list_documents"])
	}
	run := desc["run_documents"]
	for _, must := range []string{"does not change the project's auto-run mode", "old-version", "user", "include_failed=true", "folder_id=0", "whole project"} {
		if !strings.Contains(run, must) {
			t.Errorf("run_documents description lacks %q: %q", must, run)
		}
	}
}

// When folder mode hits the limit, AIDF's nextCursor is returned as next_cursor and the next call's cursor goes in the body.
func TestRunDocumentsFolderCursorRoundTrip(t *testing.T) {
	f, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[202],"skipped":[],"skippedCounts":{},"limitReached":true,"nextCursor":"MjAyNnwyMDI"}`)

	out, err := call(RunDocumentsInput{FolderID: int64p(0), IncludeSubfolders: true, IncludeFailed: true, MaxCount: 1, Cursor: "MjAyNnwzMDA"})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if got := runBody(t, f)["cursor"]; got != "MjAyNnwzMDA" {
		t.Errorf("the input cursor must be sent as the body cursor: %v", got)
	}
	if out.NextCursor != "MjAyNnwyMDI" {
		t.Errorf("next_cursor must be returned as is: %q", out.NextCursor)
	}
	if !strings.Contains(out.Message, "cursor=next_cursor") || strings.Contains(out.Message, "repeat the same call") {
		t.Errorf("expected a hint to continue with the cursor: %q", out.Message)
	}
}

// Without hitting the limit it is done, so no next_cursor; a first call without cursor sends no cursor in the body.
func TestRunDocumentsFolderDoneHasNoNextCursor(t *testing.T) {
	f, call := runFake(t, `{"sentCount":1,"dispatchedDocumentIds":[1],"skipped":[],"skippedCounts":{},"limitReached":false,"nextCursor":null}`)
	out, err := call(RunDocumentsInput{FolderID: int64p(12), MaxCount: 5})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if _, ok := runBody(t, f)["cursor"]; ok {
		t.Errorf("without cursor nothing should be sent in the body: %v", runBody(t, f))
	}
	if out.NextCursor != "" {
		t.Errorf("finished loop has a next_cursor: %q", out.NextCursor)
	}
}

// On an older server without the cursor, repeating with include_failed warns that the same failed documents may be picked again.
func TestRunDocumentsOldServerWithoutCursorWarnsIncludeFailed(t *testing.T) {
	_, call := runFake(t, `{"sentCount":0,"dispatchedDocumentIds":[202],"skipped":[],"skippedCounts":{},"limitReached":true}`)
	out, err := call(RunDocumentsInput{FolderID: int64p(12), IncludeFailed: true, MaxCount: 1})
	if err != nil {
		t.Fatalf("run_documents: %v", err)
	}
	if out.NextCursor != "" || !strings.Contains(out.Message, "repeat the same call") || !strings.Contains(out.Message, "does not return a continuation cursor") {
		t.Errorf("expected the old-server hint: %+v", out)
	}
}

// A 400 on a request carrying cursor suggests checking the cursor value or the server version.
func TestRunDocumentsCursor400NamesCursorAndVersion(t *testing.T) {
	f, call := runFake(t, `{"message":"cursor 가 올바르지 않습니다.","error":"Bad Request","statusCode":400}`)
	f.runStatus = 400
	_, err := call(RunDocumentsInput{FolderID: int64p(12), Cursor: "broken"})
	if err == nil || !strings.Contains(err.Error(), "next_cursor") || !strings.Contains(err.Error(), "older version") {
		t.Fatalf("expected an error mentioning the cursor and server version: %v", err)
	}
}
