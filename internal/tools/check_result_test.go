package tools

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCheckResultSucceeded(t *testing.T) {
	out := t.TempDir()
	f := &fakeAIDF{
		statusSeq: []string{"succeeded"},
		exportZip: zipWith(t, "report.md", "회수된 본문"),
	}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(out, 2*time.Second))
	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err != nil {
		t.Fatalf("check_result: %v", err)
	}
	if res.Status != "succeeded" || len(res.ResultFiles) != 1 {
		t.Fatalf("response mismatch: %+v", res)
	}
	b, err := os.ReadFile(res.ResultFiles[0])
	if err != nil || string(b) != "회수된 본문" {
		t.Errorf("result content mismatch: %q (%v)", string(b), err)
	}
}

func TestCheckResultReviewPendingNoExport(t *testing.T) {
	f := &fakeAIDF{statusSeq: []string{"review_pending"}}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err != nil {
		t.Fatalf("review_pending must not be an error: %v", err)
	}
	if res.Status != "review_pending" {
		t.Errorf("status=%q, want review_pending", res.Status)
	}
	if f.exportCalls != 0 {
		t.Errorf("export was called for an unfinished status: %d", f.exportCalls)
	}
}

func TestCheckResultInProgress(t *testing.T) {
	f := &fakeAIDF{statusSeq: []string{"processing"}}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err != nil {
		t.Fatalf("in progress must not be an error: %v", err)
	}
	if res.Status != "processing" {
		t.Errorf("status=%q, want processing", res.Status)
	}
	if f.statusCalls != 1 {
		t.Errorf("check_result must check once (no polling): statusCalls=%d", f.statusCalls)
	}
}

func TestCheckResultNotFound(t *testing.T) {
	f := &fakeAIDF{statusHTTPCode: 404}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err == nil {
		t.Fatal("expected an error on 404, got nil")
	}
}

func TestCheckResultInvalidUUIDRejected(t *testing.T) {
	f := &fakeAIDF{}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	for _, bad := range []string{"../etc/passwd", "a/b", `a\b`, ""} {
		_, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: bad})
		if err == nil {
			t.Errorf("expected an error for invalid document_uuid %q", bad)
		}
	}
	if f.statusCalls != 0 {
		t.Errorf("an invalid uuid must be rejected before the check: statusCalls=%d", f.statusCalls)
	}
}

func TestCheckResultExport409Processing(t *testing.T) {
	f := &fakeAIDF{
		statusSeq:     []string{"succeeded"},
		export409Left: 1,
		exportZip:     zipWith(t, "out.md", "x"),
	}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 2*time.Second))
	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err != nil {
		t.Fatalf("409 must be a processing handle, not an error: %v", err)
	}
	if res.Status != "processing" {
		t.Errorf("status=%q, want processing (single 409)", res.Status)
	}
}

func TestCheckResultExportStallErrors(t *testing.T) {
	// export stalls the body after 200 → the PollTimeout deadline cuts it and a mapped error is returned.
	f := &fakeAIDF{
		statusSeq:   []string{"succeeded"},
		exportZip:   zipWith(t, "out.md", "late"),
		exportDelay: 500 * time.Millisecond,
	}
	client := f.start(t)
	h := checkResultHandler(client, fastCfg(t.TempDir(), 50*time.Millisecond))
	_, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "11111111-2222-4333-8444-555555555599"})
	if err == nil {
		t.Fatal("expected check_result to error on an export stall, got nil")
	}
	if !strings.Contains(err.Error(), "time limit") {
		t.Errorf("expected the mapped deadline message (not the raw ctx error), got: %v", err)
	}
}

func TestParseFileAndCheckResultRegistered(t *testing.T) {
	f := &fakeAIDF{projectsJSON: `[]`}
	client := f.start(t)

	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, client, fastCfg(t.TempDir(), time.Second), nil)

	ctx := context.Background()
	cs := connectClient(t, ctx, server)
	lt, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	want := map[string]bool{"list_projects": false, "parse_file": false, "check_result": false}
	for _, tool := range lt.Tools {
		if _, ok := want[tool.Name]; ok {
			want[tool.Name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("tool not registered: %s", name)
		}
	}
}
