package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const docUUID = "550e8400-e29b-41d4-a716-446655440000"

func TestAnalyzerAnalyzeSavesZip(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/docu-analyzer/analyze-by-uuid": {0, "PK-zip"}})
	dest := t.TempDir()
	r := runRoutes(t, f, "analyzer", "analyze", docUUID, "--format", "JSON,md", "--format", "xml", "--parser", "da", "--dest", dest, "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	var got analyzeResult
	want := filepath.Join(dest, docUUID+".analysis.zip")
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got != (analyzeResult{docUUID, want, 6}) {
		t.Fatalf("--json: %v %q", err, r.stdout)
	}
	if b, err := os.ReadFile(want); err != nil || string(b) != "PK-zip" {
		t.Errorf("saved content: %q %v", b, err)
	}
	wantReq := `POST /api/v1/docu-analyzer/analyze-by-uuid?outputFormats=json&outputFormats=md&outputFormats=xml&parser=da {"documentUuid":"` + docUUID + `","projectId":"P1"}`
	if s := f.seen(); len(s) != 1 || s[0] != wantReq {
		t.Errorf("requests: %v", s)
	}
}

func TestAnalyzerAnalyzeWithoutProjectAndFailures(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/docu-analyzer/analyze-by-uuid": {http.StatusPaymentRequired, `{"code":"INSUFFICIENT_CREDIT"}`}})
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	dest := t.TempDir()
	r := run(t, dir, "", "analyzer", "analyze", docUUID, "--dest", dest, "--base-url", f.URL, "--json")
	if e := jsonError(t, r.stderr); r.code != ExitError || !strings.Contains(e.Message, "credits") {
		t.Errorf("402: exit=%d stderr=%q", r.code, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || !strings.HasSuffix(s[0], `{"documentUuid":"`+docUUID+`"}`) {
		t.Errorf("without a project, none should be sent and the project list should not be queried: %v", s)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("failure should leave no file: %v", entries)
	}

	for _, args := range [][]string{
		{"analyzer", "analyze", docUUID, "--format", "pdf"},
		{"analyzer", "analyze", docUUID, "--parser", "tesseract"},
		{"analyzer", "analyze", "../x"},
		{"analyzer", "enable-review", docUUID, "--approval", "maybe"},
	} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 1 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestAnalyzerEnableReviewAndStatus(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"POST /api/v1/docu-analyzer/enable-review": {http.StatusCreated, `{"success":true}`},
		"GET /api/v1/docu-analyzer/status":         {0, `{"engine":"ok","queue":{"waiting":0}}`},
	})
	r := runRoutes(t, f, "analyzer", "enable-review", docUUID, "--approval", "false", "--ai-confidence", "true")
	if r.code != ExitOK || r.stdout != docUUID+"\n" {
		t.Fatalf("enable-review: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != `POST /api/v1/docu-analyzer/enable-review {"documentUuid":"`+docUUID+`","approvalEnabled":false,"aiConfidenceEnabled":true}` {
		t.Errorf("only given options should be sent: %v", s)
	}
	r = runRoutes(t, f, "analyzer", "status")
	if r.code != ExitOK || !strings.Contains(r.stdout, "\n  \"engine\": \"ok\"") {
		t.Errorf("human output should be indented: %q", r.stdout)
	}
	r = runRoutes(t, f, "analyzer", "status", "--json")
	if r.stdout != `{"engine":"ok","queue":{"waiting":0}}`+"\n" {
		t.Errorf("--json should be one line: %q", r.stdout)
	}
}
