package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const outPath = "GET /api/v1/external/flows/3f0c-flow/runs/7c1d/outputs"

func outItem(node, name, status string) string {
	return fmt.Sprintf(`{"nodeId":%q,"outputName":%q,"kind":"value","status":%q,"sizeBytes":12,"contentType":"application/json","fileName":null,"storedAt":null,"expiresAt":"2026-11-23T01:00:00.000Z"}`, node, name, status)
}

func outList(canDownload bool, items ...string) string {
	return fmt.Sprintf(`{"runId":"7c1d","flowId":"3f0c-flow","canDownload":%v,"outputs":[%s]}`, canDownload, strings.Join(items, ","))
}

func TestFlowOutputsTableAndJSON(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		outPath: {body: outList(false, outItem("Chunker-c", "chunks", "stored"), outItem("Parse-p", "text", "expired"))},
	})
	r := runWF(t, f, "flow", "outputs", "3f0c-flow", "7c1d")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "NODE_ID") || !strings.Contains(lines[1], "Chunker-c") ||
		!strings.Contains(lines[1], "stored") || !strings.Contains(lines[1], "2026-11-23T01:00:00.000Z") || !strings.Contains(lines[2], "expired") {
		t.Errorf("table: %q", r.stdout)
	}
	if !strings.Contains(r.stderr, "not a project admin") {
		t.Errorf("should say raw outputs cannot be downloaded: %q", r.stderr)
	}

	r = runWF(t, f, "flow", "outputs", "3f0c-flow", "7c1d", "--json")
	var raw map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &raw); err != nil || raw["canDownload"] != false {
		t.Errorf("--json should print the raw server response: %q %v", r.stdout, err)
	}
}

func TestFlowOutputSingleWritesUnderDest(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		outPath + "/Chunker-c/chunks": {body: `{"chunks":["a"]}`},
	})
	dest := t.TempDir()
	r := runWF(t, f, "flow", "output", "3f0c-flow", "7c1d", "Chunker-c", "chunks", "--dest", dest)
	want := filepath.Join(dest, "Chunker-c", "chunks", "chunks.json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != want {
		t.Fatalf("exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	if b, _ := os.ReadFile(want); string(b) != `{"chunks":["a"]}` {
		t.Errorf("content: %q", b)
	}
}

func TestFlowOutputAllDownloadsStoredAndReportsPending(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		outPath:            {body: outList(true, outItem("A-1", "x", "stored"), outItem("B-2", "y", "stored"), outItem("C-3", "z", "pending"), outItem("D-4", "w", "expired"))},
		outPath + "/A-1/x": {body: `"ax"`},
		outPath + "/B-2/y": {body: `"by"`},
	})
	dest := t.TempDir()
	r := runWF(t, f, "flow", "output", "3f0c-flow", "7c1d", "--all", "--dest", dest, "--json")
	if r.code != ExitTimeout || !strings.Contains(r.stderr, `"code":"output_pending"`) || !strings.Contains(r.stderr, "again shortly with aidf flow output") {
		t.Fatalf("pending uploads should exit 5: exit %d stderr %q", r.code, r.stderr)
	}
	var res outputsResult
	if err := json.Unmarshal([]byte(r.stdout), &res); err != nil {
		t.Fatalf("json: %v %q", err, r.stdout)
	}
	if len(res.Files) != 2 || res.Files[1].Path != filepath.Join(dest, "B-2", "y", "y.json") || len(res.Skipped) != 2 || res.Skipped[0].Status != "pending" {
		t.Errorf("saved and skipped: %+v", res)
	}
	if f.last(outPath+"/C-3/z") != nil {
		t.Error("non-stored outputs should not be requested")
	}
}

func TestFlowOutputAllNeedsFullView(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		outPath: {body: outList(false, outItem("A-1", "x", "stored"))},
	})
	r := runWF(t, f, "flow", "output", "3f0c-flow", "7c1d", "--all", "--dest", t.TempDir())
	if r.code != ExitError || !strings.Contains(r.stderr, "Only project admins") || f.last(outPath+"/A-1/x") != nil {
		t.Errorf("exit %d stderr %q", r.code, r.stderr)
	}
}

func TestFlowOutputExitCodes(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		outPath + "/P-1/x": {status: 409, body: `{"code":"NODE_OUTPUT_PENDING"}`},
		outPath + "/T-1/x": {status: 409, body: `{"code":"NODE_OUTPUT_TOO_LARGE","sizeBytes":9}`},
		outPath + "/E-1/x": {status: 410, body: `{"code":"NODE_OUTPUT_EXPIRED","expiredAt":"2026-11-23T01:00:00Z"}`},
		outPath + "/F-1/x": {status: 403, body: `{"code":"NODE_OUTPUT_FULL_VIEW_REQUIRED"}`},
		outPath + "/N-1/x": {status: 404, body: `{"code":"NODE_OUTPUT_NOT_FOUND"}`},
	})
	cases := []struct {
		node string
		exit int
		code string
		want string
	}{
		{"P-1", ExitTimeout, "output_pending", "Try again shortly"},
		{"T-1", ExitConflict, "output_too_large", "9 bytes"},
		{"E-1", ExitError, "output_expired", "Run the flow again"},
		{"F-1", ExitError, "full_view_required", "Only project admins"},
		{"N-1", ExitUsage, "output_not_found", "aidf flow outputs"},
		{"..", ExitUsage, "usage", "node_id"},
	}
	for _, c := range cases {
		dest := t.TempDir()
		r := runWF(t, f, "flow", "output", "3f0c-flow", "7c1d", c.node, "x", "--dest", dest, "--json")
		if r.code != c.exit || !strings.Contains(r.stderr, `"code":"`+c.code+`"`) || !strings.Contains(r.stderr, c.want) || r.stdout != "" {
			t.Errorf("%s: exit %d stdout %q stderr %q", c.node, r.code, r.stdout, r.stderr)
		}
		if entries, _ := os.ReadDir(dest); len(entries) != 0 {
			t.Errorf("%s: failure should leave nothing: %v", c.node, entries)
		}
	}

	if r := runWF(t, f, "flow", "output", "3f0c-flow", "7c1d"); r.code != ExitUsage {
		t.Errorf("missing arguments should exit 2: %d", r.code)
	}
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "bad-key")
	if r := run(t, dir, "", "flow", "outputs", "3f0c-flow", "7c1d", "--base-url", f.URL, "--project", "P1"); r.code != ExitAuth {
		t.Errorf("401 should exit 3: %d %s", r.code, r.stderr)
	}
}

func TestFlowTestHintsOutputs(t *testing.T) {
	f := trFake(t, "succeeded")
	r := runTR(t, f, "good-key", "flow", "test", "3f0c-flow", trFile(t))
	if r.code != ExitOK || !strings.Contains(r.stderr, "aidf flow outputs 3f0c-flow 7c1d") {
		t.Errorf("exit %d stderr %q", r.code, r.stderr)
	}
}
