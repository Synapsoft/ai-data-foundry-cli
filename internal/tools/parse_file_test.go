package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const uploadOK = `{"documentId":42,"documentUuid":"11111111-2222-4333-8444-555555555542"}`

func TestParseFileHappyPath(t *testing.T) {
	out := filepath.Join(t.TempDir(), "results")
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"processing", "succeeded"},
		exportZip:  zipWith(t, "report.md", "# 결과 본문"),
	}
	client := f.start(t)
	cfg := fastCfg(out, 2*time.Second)
	h := parseFileHandler(client, cfg)

	in := ParseFileInput{Path: writeInput(t, "in.pdf", "bytes"), ProjectID: "P1"}
	_, res, err := h(context.Background(), nil, in)
	if err != nil {
		t.Fatalf("parse_file: %v", err)
	}
	if res.Status != "succeeded" {
		t.Fatalf("status=%q, want succeeded", res.Status)
	}
	if len(res.ResultFiles) != 1 {
		t.Fatalf("result_files count=%d, want 1 (%v)", len(res.ResultFiles), res.ResultFiles)
	}
	rf := res.ResultFiles[0]
	if !filepath.IsAbs(rf) {
		t.Errorf("result path is not absolute: %q", rf)
	}
	wantDir := filepath.Join(out, "11111111-2222-4333-8444-555555555542")
	if !strings.HasPrefix(rf, wantDir) {
		t.Errorf("result path is not under output_dir/<uuid>/: %q (want prefix %q)", rf, wantDir)
	}
	b, err := os.ReadFile(rf)
	if err != nil || string(b) != "# 결과 본문" {
		t.Errorf("result content mismatch: %q (%v)", string(b), err)
	}
}

// AIDF export wraps results in another ZIP such as text_results.zip. result_files must be the fully
// extracted inner files so the agent can Read them (regression seen in a local E2E where the ZIP path came back as is).
func TestParseFileExtractsNestedResultZip(t *testing.T) {
	out := filepath.Join(t.TempDir(), "results")
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"succeeded"},
		exportZip:  zipWith(t, "text_results.zip", string(zipWith(t, "doc/report.md", "# 안쪽 본문"))),
	}
	h := parseFileHandler(f.start(t), fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "bytes"), ProjectID: "P1"})
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("parse_file: status=%q err=%v", res.Status, err)
	}
	if len(res.ResultFiles) != 1 || filepath.Ext(res.ResultFiles[0]) != ".md" {
		t.Fatalf("result_files=%v, want: one inner .md", res.ResultFiles)
	}
	if b, err := os.ReadFile(res.ResultFiles[0]); err != nil || string(b) != "# 안쪽 본문" {
		t.Errorf("result content mismatch: %q (%v)", string(b), err)
	}
}

func TestParseFileActiveFlowNone(t *testing.T) {
	// sentCount==0 AND nothing dispatched AND status is not in progress → no active flow error
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":0,"dispatchedDocumentIds":[]}`,
		statusSeq:  []string{"no_active_flow"}, // unknown → not in progress
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil {
		t.Fatal("expected a no-active-flow error, got nil")
	}
	if !strings.Contains(err.Error(), "no active parsing flow") {
		t.Errorf("error message mismatch: %v", err)
	}
}

func TestParseFileAutoTriggeredZeroSent(t *testing.T) {
	// sentCount==0 but in progress via auto-trigger → not an error; polling continues to completion
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":0,"dispatchedDocumentIds":[]}`,
		statusSeq:  []string{"processing", "succeeded"}, // probe=processing, loop=succeeded
		exportZip:  zipWith(t, "out.md", "ok"),
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("the auto-trigger case must succeed: %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
}

func TestParseFileTimeout(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"processing"}, // in progress forever
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 20*time.Millisecond))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("a timeout must not be an error: %v", err)
	}
	if res.Status != "timeout" {
		t.Errorf("status=%q, want timeout", res.Status)
	}
	if res.DocumentUUID != "11111111-2222-4333-8444-555555555542" {
		t.Errorf("timeout handle lacks document_uuid: %q", res.DocumentUUID)
	}
}

func TestParseFileReviewPending(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"review_pending"},
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("review_pending must not be an error: %v", err)
	}
	if res.Status != "review_pending" {
		t.Errorf("status=%q, want review_pending", res.Status)
	}
}

func TestParseFileFailed(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"failed"},
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil {
		t.Fatal("expected an error for failed status, got nil")
	}
}

func TestParseFileUnknownStatusFails(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"weird_unmapped_state"},
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil {
		t.Fatal("expected an error for an unknown status (avoid waiting forever), got nil")
	}
	if !strings.Contains(err.Error(), "unknown processing status") {
		t.Errorf("error message mismatch: %v", err)
	}
}

func TestParseFileExport409ThenSucceeds(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		uploadJSON:    uploadOK,
		runJSON:       `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:     []string{"succeeded"},
		export409Left: 1, // first export is 409, then 200
		exportZip:     zipWith(t, "out.md", "done"),
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("retry after 409 must succeed: %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
	if f.exportCalls < 2 {
		t.Errorf("export must be retried: exportCalls=%d", f.exportCalls)
	}
}

// A workflow that produces no result answers export with 409 NO_FINAL_RESULT. That never clears, so parse_file
// must fail right away instead of polling until the timeout.
func TestParseFileNoFinalResultFailsWithoutPolling(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		uploadJSON:    uploadOK,
		runJSON:       `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:     []string{"succeeded"},
		export409Left: 100,
		export409Body: `{"code":"NO_FINAL_RESULT"}`,
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil || !strings.Contains(err.Error(), "NO_FINAL_RESULT") {
		t.Fatalf("want a NO_FINAL_RESULT error, got %v", err)
	}
	if f.exportCalls != 1 {
		t.Errorf("export must not be retried: exportCalls=%d", f.exportCalls)
	}
}

func TestParseFileExportStallReturnsTimeout(t *testing.T) {
	// export stalls the body after 200 → the polling deadline cuts the export and returns a timeout handle.
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		uploadJSON:  uploadOK,
		runJSON:     `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:   []string{"succeeded"},
		exportZip:   zipWith(t, "out.md", "late"),
		exportDelay: 500 * time.Millisecond,
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 50*time.Millisecond))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("an export stall must be a timeout handle, not an error: %v", err)
	}
	if res.Status != "timeout" {
		t.Errorf("status=%q, want timeout", res.Status)
	}
	if res.DocumentUUID != "11111111-2222-4333-8444-555555555542" {
		t.Errorf("timeout handle lacks document_uuid: %q", res.DocumentUUID)
	}
}

func TestParseFileRetryCapExceeded(t *testing.T) {
	// When consecutive 5xx exceed AIDF_MAX_RETRIES it stops even before PollTimeout, but returns
	// a handle carrying document_uuid (not an error) so check_result can collect it.
	f := &fakeAIDF{
		uploadJSON:     uploadOK,
		runJSON:        `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusFailLeft: 10, // plenty of consecutive 503s
		statusSeq:      []string{"succeeded"},
	}
	client := f.start(t)
	cfg := fastCfg(t.TempDir(), 5*time.Second) // generous deadline: the retry cap must hit first
	cfg.MaxRetries = 3
	h := parseFileHandler(client, cfg)
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("exceeding the retry cap must return a handle (not an error): %v", err)
	}
	if res.DocumentUUID != "11111111-2222-4333-8444-555555555542" {
		t.Errorf("handle lacks document_uuid: %q", res.DocumentUUID)
	}
	if !strings.Contains(res.Message, "check_result") {
		t.Errorf("expected a message about collecting with check_result, got: %q", res.Message)
	}
}

func TestParseFileTransientFailuresUnderCapSucceed(t *testing.T) {
	// Transient 5xx below the cap recover normally → success (the consecutive counter does not end the run).
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		uploadJSON:     uploadOK,
		runJSON:        `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusFailLeft: 2, // normal status after 2 503s
		statusSeq:      []string{"succeeded"},
		exportZip:      zipWith(t, "out.md", "ok"),
	}
	client := f.start(t)
	cfg := fastCfg(out, 5*time.Second)
	cfg.MaxRetries = 3
	h := parseFileHandler(client, cfg)
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("transient failures below the cap must succeed: %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
}

func TestParseFileInputValidation(t *testing.T) {
	f := &fakeAIDF{}
	client := f.start(t)
	cfg := fastCfg(t.TempDir(), 2*time.Second)
	h := parseFileHandler(client, cfg)

	// missing path
	if _, _, err := h(context.Background(), nil, ParseFileInput{Path: "/no/such/file", ProjectID: "P1"}); err == nil {
		t.Error("expected an error for a missing path")
	}
	// directory
	if _, _, err := h(context.Background(), nil, ParseFileInput{Path: t.TempDir(), ProjectID: "P1"}); err == nil {
		t.Error("expected an error for a directory")
	}
	// symbolic link
	dir := t.TempDir()
	real := filepath.Join(dir, "real.txt")
	_ = os.WriteFile(real, []byte("x"), 0o644)
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(real, link); err == nil {
		if _, _, err := h(context.Background(), nil, ParseFileInput{Path: link, ProjectID: "P1"}); err == nil {
			t.Error("expected an error for a symbolic link")
		}
	}
	// Rejected at validation, so upload must not be called
	if f.uploadCalls != 0 {
		t.Errorf("upload was called although input validation failed: uploadCalls=%d", f.uploadCalls)
	}
}

func TestParseFilePathErrorHints(t *testing.T) {
	f := &fakeAIDF{}
	client := f.start(t)
	cfg := fastCfg(t.TempDir(), 2*time.Second)
	h := parseFileHandler(client, cfg)

	// missing local path → hint to check on the machine running the MCP server
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: "/no/such/file", ProjectID: "P1"})
	if err == nil || !strings.Contains(err.Error(), "MCP server") {
		t.Errorf("expected a hint to check the local machine, got: %v", err)
	}

	// Claude sandbox path → hint that chat attachments are not accessible
	for _, p := range []string{"/mnt/user-data/uploads/a.xlsx", "/home/claude/a.xlsx"} {
		_, _, err := h(context.Background(), nil, ParseFileInput{Path: p, ProjectID: "P1"})
		if err == nil || !strings.Contains(err.Error(), "sandbox") {
			t.Errorf("%s: expected a sandbox path hint, got: %v", p, err)
		}
	}
}

func TestParseFileProjectResolutionMultiError(t *testing.T) {
	f := &fakeAIDF{
		projectsJSON: `[{"id":"A","name":"가"},{"id":"B","name":"나"}]`,
	}
	client := f.start(t)
	cfg := fastCfg(t.TempDir(), 2*time.Second) // no DefaultProjectID
	h := parseFileHandler(client, cfg)
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x")}) // project_id omitted
	if err == nil {
		t.Fatal("expected an error with multiple projects")
	}
	if !strings.Contains(err.Error(), "Specify project_id") {
		t.Errorf("error lacks the project list hint: %v", err)
	}
	if f.uploadCalls != 0 {
		t.Errorf("upload was called although the project is ambiguous: %d", f.uploadCalls)
	}
}

// Current AIDF returns projects keyed by publicId, older responses by id. Either way, that value is auto-selected.
func TestParseFileProjectResolutionSingleAuto(t *testing.T) {
	shapes := map[string]string{
		"publicId": `[{"publicId":"OnlyOne","name":"단일"}]`,
		"id":       `[{"id":"OnlyOne","name":"단일"}]`,
	}
	for name, projectsJSON := range shapes {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "r")
			f := &fakeAIDF{
				projectsJSON: projectsJSON,
				uploadJSON:   uploadOK,
				runJSON:      `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
				statusSeq:    []string{"succeeded"},
				exportZip:    zipWith(t, "out.md", "ok"),
			}
			client := f.start(t)
			h := parseFileHandler(client, fastCfg(out, 2*time.Second))
			_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x")}) // project_id omitted
			if err != nil {
				t.Fatalf("auto-selecting the single project failed: %v", err)
			}
			if res.Status != "succeeded" {
				t.Errorf("status=%q, want succeeded", res.Status)
			}
			if !strings.Contains(f.lastUploadPath, "/projects/OnlyOne/") {
				t.Errorf("not uploaded to the auto-selected project: %q", f.lastUploadPath)
			}
		})
	}
}

// parse_file sends only the one uploaded document as documentIds to run-selected (no count limit).
// It must keep working with older servers whose response lacks the newer fields (skippedCounts, ...).
func TestParseFileRunSelectedBodyUnchanged(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"succeeded"},
		exportZip:  zipWith(t, "report.md", "본문"),
	}
	h := parseFileHandler(f.start(t), fastCfg(t.TempDir(), 2*time.Second))

	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("parse_file: status=%q err=%v", res.Status, err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(f.lastRunBody), &body); err != nil {
		t.Fatalf("parse run-selected body: %v (%q)", err, f.lastRunBody)
	}
	want := map[string]any{"projectId": "P1", "documentIds": []any{42.0}}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body mismatch:\n got  %v\n want %v", body, want)
	}
}
