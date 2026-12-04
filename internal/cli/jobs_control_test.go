package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJobsStopAllNeedsYes(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/jobs/stop-all": {http.StatusOK, `{"stoppedCount":4}`}})
	r := runRoutes(t, f, "jobs", "stop-all", "--json")
	if r.code != ExitUsage || errorCode(t, r.stderr) != "usage" || !strings.Contains(r.stderr, "--yes") {
		t.Fatalf("without --yes it should be a usage error: exit=%d stderr=%q", r.code, r.stderr)
	}
	if s := f.seen(); len(s) != 0 {
		t.Fatalf("without --yes there should be no request: %v", s)
	}
	r = runRoutes(t, f, "jobs", "stop-all", "--yes")
	if r.code != ExitOK || r.stdout != "4\n" || !strings.Contains(r.stderr, "aidf jobs resume-all --yes") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runRoutes(t, f, "jobs", "stop-all", "--yes", "--json"); strings.TrimSpace(r.stdout) != `{"stopped_count":4}` {
		t.Errorf("JSON: %q", r.stdout)
	}
	if s := f.seen(); len(s) != 2 || s[0] != `POST /api/v1/jobs/stop-all {"projectId":"P1"}` {
		t.Errorf("request: %v", s)
	}
}

func TestJobsResumeAll(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/jobs/resume-all": {http.StatusOK, `{"sentCount":2,"dispatchedDocumentIds":[101,102]}`}})
	r := runRoutes(t, f, "jobs", "resume-all")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "later uploads also run automatically") || len(f.seen()) != 0 {
		t.Fatalf("without --yes it should be a usage error explaining the side effect: exit=%d stderr=%q requests=%v", r.code, r.stderr, f.seen())
	}
	r = runRoutes(t, f, "jobs", "resume-all", "--yes", "--json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"sent_count":2,"dispatched_document_ids":[101,102]}` {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `POST /api/v1/jobs/resume-all {"projectId":"P1"}` {
		t.Errorf("request: %v", s)
	}
}

// Zero documents sent is not an error. Both possible causes are explained.
func TestJobsResumeAllZeroSentIsNotError(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/jobs/resume-all": {http.StatusOK, `{"sentCount":0,"dispatchedDocumentIds":[]}`}})
	r := runRoutes(t, f, "jobs", "resume-all", "--yes")
	if r.code != ExitOK || r.stdout != "0\n" || !strings.Contains(r.stderr, "no active flow") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

const originalsZipPath = "/api/v1/projects/P1/documents/originals-zip"

func TestDownloadOriginalsSavesZip(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + originalsZipPath: {http.StatusOK, "PK\x03\x04zip-body"}})
	dest := t.TempDir()
	existing := filepath.Join(dest, "originals.zip")
	if err := os.WriteFile(existing, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runRoutes(t, f, "download", "--originals", "--document", "1,2", "--document", "3", "--folder", "9", "--dest", dest)
	if r.code != ExitOK || r.stdout != existing+"\n" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if b, _ := os.ReadFile(existing); string(b) != "PK\x03\x04zip-body" {
		t.Errorf("should overwrite the existing file: %q", b)
	}
	if s := f.seen(); len(s) != 1 || s[0] != "POST "+originalsZipPath+` {"documentIds":[1,2,3],"folderIds":[9]}` {
		t.Errorf("request: %v", s)
	}
	r = runRoutes(t, f, "download", "--originals", "--folder", "9", "--dest", dest, "--json")
	if strings.TrimSpace(r.stdout) != `{"kind":"originals","path":"`+existing+`","document_ids":[],"folder_ids":[9]}` {
		t.Errorf("JSON: %q", r.stdout)
	}
}

func TestDownloadAnalysisSavesZip(t *testing.T) {
	const analysisZipPath = "/api/v1/projects/P1/documents/analysis-zip"
	f := newRouteFake(t, map[string]stubResponse{"POST " + analysisZipPath: {http.StatusOK, "PK\x03\x04zip-body"}})
	dest := t.TempDir()
	want := filepath.Join(dest, "analysis.zip")
	r := runRoutes(t, f, "download", "--analysis", "--document", "4", "--folder", "9", "--dest", dest, "--json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"kind":"analysis","path":"`+want+`","document_ids":[4],"folder_ids":[9]}` {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if b, _ := os.ReadFile(want); string(b) != "PK\x03\x04zip-body" {
		t.Errorf("saved content: %q", b)
	}
	if s := f.seen(); len(s) != 1 || s[0] != "POST "+analysisZipPath+` {"documentIds":[4],"folderIds":[9]}` {
		t.Errorf("request: %v", s)
	}
}

func TestDownloadRejectsNonZipBody(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/projects/P1/documents/results-zip": {http.StatusOK, `{"dataAccessDenied":true}`}})
	dest := t.TempDir()
	r := runRoutes(t, f, "download", "--results", "--document", "1", "--dest", dest)
	if r.code == ExitOK || !strings.Contains(r.stderr, "non-ZIP response") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("on failure no file should be left: %v", entries)
	}
}

// A 204 (nothing to include) ends with api_error and points documents awaiting review to --analysis.
func TestDownloadResultsNoContentExplains(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST /api/v1/projects/P1/documents/results-zip": {http.StatusNoContent, ``}})
	dest := t.TempDir()
	r := runRoutes(t, f, "download", "--results", "--document", "1", "--dest", dest, "--json")
	if r.code != ExitError || errorCode(t, r.stderr) != "api_error" || !strings.Contains(r.stderr, "analysis") || strings.Contains(r.stderr, "non-ZIP response") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("on failure no file should be left: %v", entries)
	}
}

func TestDownloadBulkInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, nil)
	for _, args := range [][]string{
		{"download", "--originals", "--results", "--document", "1"},
		{"download", "--originals", "--analysis", "--document", "1"},
		{"download", "--results", "--analysis", "--folder", "1"},
		{"download", "--originals", "--results", "--analysis", "--folder", "1"},
		{"download", "--analysis"},
		{"download", "--analysis", "--document", "1", "11111111-1111-1111-1111-111111111111"},
		{"download", "--document", "1"},
		{"download", "--originals"},
		{"download", "--originals", "--document", "1", "11111111-1111-1111-1111-111111111111"},
		{"download", "--originals", "--document", "0"},
		{"download", "--results", "--folder", "a"},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("a usage error should send no request: %v", s)
	}
}

// A stalled body is cut off at AIDF_ZIP_TIMEOUT and reported with exit code 5.
func TestDownloadBulkStalledBodyTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("PK\x03\x04"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	t.Setenv("AIDF_ZIP_TIMEOUT", "1")
	dest := t.TempDir()
	r := run(t, dir, "", "download", "--originals", "--folder", "9", "--dest", dest, "--base-url", srv.URL, "--project", "P1", "--json")
	if r.code != ExitTimeout || errorCode(t, r.stderr) != "timeout" || !strings.Contains(r.stderr, "AIDF_ZIP_TIMEOUT") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("when cut off no file should be left: %v", entries)
	}
}
