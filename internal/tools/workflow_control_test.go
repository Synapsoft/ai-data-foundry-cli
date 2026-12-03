package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// stop_all sends projectId in the body and returns the response count.
func TestStopAllTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/jobs/stop-all"): {body: `{"stoppedCount":7}`},
	})

	_, out, err := stopAllHandler(client, cfg)(context.Background(), nil, StopAllInput{})
	if err != nil {
		t.Fatalf("stop_all: %v", err)
	}
	if out.StoppedCount != 7 {
		t.Errorf("count mismatch: %+v", out)
	}
	c := f.seen(route("POST", "/api/v1/jobs/stop-all"))
	if c == nil || !strings.Contains(c.body, `"projectId":"Abc123"`) {
		t.Errorf("body lacks projectId: %+v", c)
	}
}

func TestResumeAllTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/jobs/resume-all"): {body: `{"sentCount":3,"dispatchedDocumentIds":[1,2,3]}`},
	})

	_, out, err := resumeAllHandler(client, cfg)(context.Background(), nil, ResumeAllInput{})
	if err != nil {
		t.Fatalf("resume_all: %v", err)
	}
	if out.SentCount != 3 || len(out.DispatchedDocumentIDs) != 3 {
		t.Errorf("response mismatch: %+v", out)
	}
	c := f.seen(route("POST", "/api/v1/jobs/resume-all"))
	if c == nil || !strings.Contains(c.body, `"projectId":"Abc123"`) {
		t.Errorf("body lacks projectId: %+v", c)
	}
}

// sentCount==0 is not an error but normal output carrying a hint.
func TestResumeAllZeroSentIsNotError(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/jobs/resume-all"): {body: `{"sentCount":0,"dispatchedDocumentIds":[]}`},
	})

	_, out, err := resumeAllHandler(client, cfg)(context.Background(), nil, ResumeAllInput{})
	if err != nil {
		t.Fatalf("sentCount==0 must not be an error: %v", err)
	}
	if out.SentCount != 0 {
		t.Fatalf("response mismatch: %+v", out)
	}
	if !strings.Contains(out.Message, "active flow") {
		t.Errorf("no hint about the two causes of 0 sent: %q", out.Message)
	}
}

// Even when dispatchedDocumentIds is large on a big project, output items never exceed 100.
func TestResumeAllCapsDispatchedIDs(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"sentCount":150,"dispatchedDocumentIds":[`)
	for i := 0; i < 150; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(itoa(i + 1))
	}
	b.WriteString("]}")

	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/jobs/resume-all"): {body: b.String()},
	})

	_, out, err := resumeAllHandler(client, cfg)(context.Background(), nil, ResumeAllInput{})
	if err != nil {
		t.Fatalf("resume_all: %v", err)
	}
	if len(out.DispatchedDocumentIDs) != maxToolItems {
		t.Errorf("output items must be cut to %d: %d", maxToolItems, len(out.DispatchedDocumentIDs))
	}
	if !out.Truncated || out.SentCount != 150 {
		t.Errorf("total count / truncated mismatch: %+v", out)
	}
}

// The resume_all description states the side effect of turning on auto-run.
func TestOpsToolsRegisteredWithSideEffectNotice(t *testing.T) {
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

	want := map[string]string{
		"list_folders": "", "create_folder": "", "create_folder_path": "",
		"move_folder": "", "delete_folder": "", "move_document": "",
		"set_document_category": "", "download_zip": "", "stop_all": "", "resume_all": "",
	}
	for _, tool := range lt.Tools {
		if _, ok := want[tool.Name]; ok {
			want[tool.Name] = tool.Description
		}
	}
	for name, desc := range want {
		if desc == "" {
			t.Errorf("tool not registered or has no description: %s", name)
		}
	}
	if !strings.Contains(want["resume_all"], "auto-run") {
		t.Errorf("resume_all description lacks the auto-run side effect: %q", want["resume_all"])
	}
	if d := want["delete_folder"]; !strings.Contains(d, "only an empty folder") || !strings.Contains(d, "confirm_documents") {
		t.Errorf("delete_folder description lacks the empty-folder default or the recursive-delete confirmation: %q", d)
	}
	// Mixing up project_documents.id and documents.id is a known trap, so the description pins it down.
	if !strings.Contains(want["move_document"], "project_document") {
		t.Errorf("move_document description lacks the id kind hint: %q", want["move_document"])
	}
}
