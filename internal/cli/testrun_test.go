package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

const (
	trStart = "POST /api/v1/external/flows/3f0c-flow/test-runs"
	trGet   = "GET /api/v1/external/flows/3f0c-flow/test-runs/7c1d"
	trStop  = "POST /api/v1/external/flows/3f0c-flow/test-runs/7c1d/stop"
)

func trBody(status string) string {
	return `{"runId":"7c1d","flowId":"3f0c-flow","status":"` + status + `","document":{"documentUuid":"a91b","projectDocumentId":812,"name":"계약서.pdf"},"lastRunAt":null}`
}

// trFake is a stub that answers start with queued and status lookups with status.
func trFake(t *testing.T, status string) *wfFake {
	return newWFFake(t, map[string]wfRoute{
		trStart: {status: 202, body: trBody("queued")},
		trGet:   {body: trBody(status)},
		trStop:  {body: trBody(status)},
	})
}

// runTR runs aidf with fast polling.
func runTR(t *testing.T, f *wfFake, key string, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", key)
	var out, errb bytes.Buffer
	app := &App{
		Version: "1.2.3", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, ConfigDir: dir,
		tuneConfig: func(c *config.Config) {
			c.PollInterval = time.Millisecond
			c.PollTimeout = 50 * time.Millisecond
		},
	}
	code := app.Run(context.Background(), append(args, "--base-url", f.URL, "--project", "P1"))
	return result{code, out.String(), errb.String()}
}

func trFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "계약서.pdf")
	if err := os.WriteFile(p, []byte("pdf-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFlowTestWaitsAndPointsToTrace(t *testing.T) {
	f := trFake(t, "succeeded")
	r := runTR(t, f, "good-key", "flow", "test", "3f0c-flow", trFile(t))
	if r.code != ExitOK || r.stdout != "7c1d\tsucceeded\n" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stderr, "run id 7c1d") || !strings.Contains(r.stderr, "aidf flow trace 3f0c-flow 7c1d --nodes") {
		t.Errorf("run id and next-command hint: %q", r.stderr)
	}
	// The test document stays in the project's "테스트" folder. The notice gives the command to remove it.
	if !strings.Contains(r.stderr, "\"테스트\" folder") || !strings.Contains(r.stderr, "aidf doc delete 812 --yes") {
		t.Errorf("test document notice: %q", r.stderr)
	}
	if start := f.last(trStart); start == nil || !strings.Contains(start.body, `name="file"; filename="계약서.pdf"`) || !strings.Contains(start.body, "pdf-bytes") {
		t.Errorf("a file should go in the multipart file field: %+v", start)
	}
}

func TestFlowTestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		status string
		exit   int
		stdout string
		hint   string
	}{
		{"failed", ExitError, "7c1d\tfailed\n", "aidf flow trace 3f0c-flow 7c1d --nodes"},
		{"cancelled", ExitError, "7c1d\tcancelled\n", "aidf flow trace 3f0c-flow 7c1d --nodes"},
		{"review_pending", ExitReviewPending, "7c1d\treview_pending\n", "aidf flow trace 3f0c-flow 7c1d --nodes"},
		{"running", ExitTimeout, "7c1d\ttimeout\n", "aidf flow test-status 3f0c-flow 7c1d --wait"},
	} {
		r := runTR(t, trFake(t, tc.status), "good-key", "flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000")
		if r.code != tc.exit || r.stdout != tc.stdout || !strings.Contains(r.stderr, tc.hint) {
			t.Errorf("%s: exit=%d stdout=%q stderr=%q", tc.status, r.code, r.stdout, r.stderr)
		}
	}
}

func TestFlowTestNoWaitAndJSON(t *testing.T) {
	f := trFake(t, "running")
	r := runTR(t, f, "good-key", "flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000", "--no-wait")
	if r.code != ExitOK || r.stdout != "7c1d\tqueued\n" || !strings.Contains(r.stderr, "aidf flow test-status 3f0c-flow 7c1d --wait") {
		t.Fatalf("--no-wait: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if f.last(trGet) != nil {
		t.Error("--no-wait must not query the status")
	}
	if start := f.last(trStart); start == nil || start.body != `{"documentUuid":"550e8400-e29b-41d4-a716-446655440000"}` {
		t.Errorf("an existing document should go as JSON documentUuid: %+v", start)
	}

	r = runTR(t, f, "good-key", "flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000", "--json")
	var got testRunOut
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || r.code != ExitTimeout {
		t.Fatalf("exit=%d stdout=%q err=%v", r.code, r.stdout, err)
	}
	want := testRunOut{RunID: "7c1d", FlowID: "3f0c-flow", Status: "timeout", LastStatus: "running", Document: testRunDocOut{"a91b", 812, "계약서.pdf"}}
	if got != want {
		t.Errorf("--json: %+v", got)
	}
	if !strings.Contains(r.stderr, `"code":"timeout"`) || !strings.Contains(r.stderr, `"exit_code":5`) {
		t.Errorf("error JSON: %q", r.stderr)
	}
}

func TestFlowTestActiveFlow(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		"GET /api/v1/external/projects/P1/active-flow": {body: activeFlowBody},
		trStart: {status: 202, body: trBody("queued")},
		trGet:   {body: trBody("succeeded")},
	})
	if r := runTR(t, f, "good-key", "flow", "test", "--active", "--document", "550e8400-e29b-41d4-a716-446655440000"); r.code != ExitOK || r.stdout != "7c1d\tsucceeded\n" {
		t.Errorf("--active: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

func TestFlowTestRejections(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		trStart: {status: 403, body: `{"code":"TEST_RUN_SOURCE_RESTRICTED"}`},
	})
	r := runTR(t, f, "good-key", "flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000", "--json")
	if r.code != ExitError || !strings.Contains(r.stderr, `"code":"test_run_source_restricted"`) || r.stdout != "" {
		t.Errorf("restricted source: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}

	if r := runTR(t, f, "bad-key", "flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000"); r.code != ExitAuth {
		t.Errorf("401: exit=%d stderr=%q", r.code, r.stderr)
	}

	file := trFile(t)
	for _, args := range [][]string{
		{"flow", "test", "3f0c-flow"},
		{"flow", "test", "3f0c-flow", file, "--document", "550e8400-e29b-41d4-a716-446655440000"},
		{"flow", "test", "--document", "550e8400-e29b-41d4-a716-446655440000"},
		{"flow", "test", "3f0c-flow", file, file},
		{"flow", "test", "3f0c-flow", filepath.Join(t.TempDir(), "없음.pdf")},
		{"flow", "test", "3f0c-flow", "--document", "../x"},
		{"flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000", "--wait", "--no-wait"},
		{"flow", "test", "3f0c-flow", "--document", "550e8400-e29b-41d4-a716-446655440000", "--timeout", "-1"},
		{"flow", "test-status", "3f0c-flow"},
		{"flow", "test-stop", "3f0c-flow", "../x"},
	} {
		if r := runTR(t, f, "good-key", args...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if len(f.reqs) != 1 {
		t.Errorf("invalid input should be rejected before any request: %d", len(f.reqs))
	}
}

func TestFlowTestStatusAndStop(t *testing.T) {
	f := trFake(t, "running")
	r := runTR(t, f, "good-key", "flow", "test-status", "3f0c-flow", "7c1d")
	if r.code != ExitOK || r.stdout != "7c1d\trunning\n" || !strings.Contains(r.stderr, "--wait") {
		t.Errorf("single lookup: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runTR(t, f, "good-key", "flow", "test-status", "3f0c-flow", "7c1d", "--wait"); r.code != ExitTimeout || r.stdout != "7c1d\ttimeout\n" {
		t.Errorf("keep waiting: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}

	f = trFake(t, "cancelled")
	if r := runTR(t, f, "good-key", "flow", "test-status", "3f0c-flow", "7c1d", "--wait"); r.code != ExitError {
		t.Errorf("stopped run --wait: exit=%d", r.code)
	}
	r = runTR(t, f, "good-key", "flow", "test-stop", "3f0c-flow", "7c1d")
	if r.code != ExitOK || r.stdout != "7c1d\tcancelled\n" || f.last(trStop) == nil {
		t.Errorf("stop: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}
