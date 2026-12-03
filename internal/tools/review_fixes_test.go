package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Transient 5xx during polling must be retried within the deadline (not treated as a permanent failure).
func TestParseFilePollRetriesTransient5xx(t *testing.T) {
	out := t.TempDir()
	f := &fakeAIDF{
		uploadJSON:     uploadOK,
		runJSON:        `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusFailLeft: 1, // the first status check is 503
		statusSeq:      []string{"succeeded"},
		exportZip:      zipWith(t, "out.md", "ok"),
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("a transient 5xx must succeed after a retry: %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
	if f.statusCalls < 2 {
		t.Errorf("must poll again after a 5xx: statusCalls=%d", f.statusCalls)
	}
}

// An abnormal upload response (empty documentUuid / 0 id) is rejected with an error.
func TestParseFileRejectsEmptyUploadResponse(t *testing.T) {
	f := &fakeAIDF{uploadJSON: `{}`}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil {
		t.Fatal("expected an error for an abnormal upload response, got nil")
	}
	if f.runCalls != 0 {
		t.Errorf("run-selected was called despite an empty upload response: %d", f.runCalls)
	}
}

// A project_id from outside the trust boundary (path separators, `..`) is rejected before upload.
func TestParseFileRejectsUnsafeProjectID(t *testing.T) {
	f := &fakeAIDF{}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	for _, bad := range []string{"../jobs/run-all", "a/b", "p?x=1", "p#z", "p%2f"} {
		_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: bad})
		if err == nil {
			t.Errorf("expected an error for unsafe project_id %q", bad)
		}
	}
	if f.uploadCalls != 0 {
		t.Errorf("an unsafe project_id must be rejected before upload: uploadCalls=%d", f.uploadCalls)
	}
}

// A transient GetStatus error in the sentCount==0 probe must not be read as 'no flow'; keep polling.
func TestParseFileZeroSentTransientProbeProceeds(t *testing.T) {
	out := t.TempDir()
	f := &fakeAIDF{
		uploadJSON:     uploadOK,
		runJSON:        `{"sentCount":0,"dispatchedDocumentIds":[]}`,
		statusFailLeft: 1, // the probe's status check is 503
		statusSeq:      []string{"succeeded"},
		exportZip:      zipWith(t, "out.md", "ok"),
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err != nil {
		t.Fatalf("a transient probe error must keep polling, not conclude 'no flow': %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
}

// sentCount==0 with status failed is reported as a processing failure, not 'no flow'.
func TestParseFileZeroSentFailedStatus(t *testing.T) {
	f := &fakeAIDF{
		uploadJSON: uploadOK,
		runJSON:    `{"sentCount":0,"dispatchedDocumentIds":[]}`,
		statusSeq:  []string{"failed"},
	}
	client := f.start(t)
	h := parseFileHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"})
	if err == nil {
		t.Fatal("expected an error for failed status")
	}
	if strings.Contains(err.Error(), "active parsing flow") {
		t.Errorf("failed was misreported as 'no flow': %v", err)
	}
}

// An unknown status in check_result returns a message distinct from 'in progress'.
func TestCheckResultUnknownStatusMessage(t *testing.T) {
	f := &fakeAIDF{statusSeq: []string{"mystery_state"}}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err != nil {
		t.Fatalf("an unknown status must not be an error in a single check: %v", err)
	}
	if !strings.Contains(res.Message, "Unknown status") {
		t.Errorf("the unknown-status message is not distinct from in-progress: %q", res.Message)
	}
	if res.Status != "mystery_state" {
		t.Errorf("the original status must be kept: %q", res.Status)
	}
}

// Public-release review: output_dir comes from the model, so check_result must not delete UUID-named
// directories that aidf did not create (for example ~/.claude/file-history entries).
func TestCheckResultSparesForeignUUIDDirs(t *testing.T) {
	out := t.TempDir()
	foreign := filepath.Join(out, uuidA)
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "snapshot"), []byte("user data"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(foreign, old, old); err != nil {
		t.Fatal(err)
	}
	f := &fakeAIDF{statusSeq: []string{"processing"}}
	cfg := fastCfg(t.TempDir(), 2*time.Second)
	cfg.ResultTTL = 24 * time.Hour
	h := checkResultHandler(f.start(t), cfg)
	if _, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: uuidC, OutputDir: out}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(foreign, "snapshot")); err != nil {
		t.Errorf("check_result deleted a UUID directory aidf did not create: %v", err)
	}
}

// Public-release review: a server-supplied documentUuid of ".." made parse_file run RemoveAll(output_dir/..).
func TestParseFileServerUUIDCannotEscapeOutputDir(t *testing.T) {
	parent := t.TempDir()
	keep := filepath.Join(parent, "keep.txt")
	if err := os.WriteFile(keep, []byte("user data"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(parent, "out")
	f := &fakeAIDF{
		uploadJSON: `{"documentId":42,"documentUuid":".."}`,
		runJSON:    `{"sentCount":1,"dispatchedDocumentIds":[42]}`,
		statusSeq:  []string{"succeeded"},
		exportZip:  zipWith(t, "r.md", "ok"),
	}
	h := parseFileHandler(f.start(t), fastCfg(out, 2*time.Second))
	if _, _, err := h(context.Background(), nil, ParseFileInput{Path: writeInput(t, "in.pdf", "x"), ProjectID: "P1"}); err == nil {
		t.Error("parse_file must reject a non-UUID documentUuid from the server")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a file next to output_dir was deleted: %v", err)
	}
}
