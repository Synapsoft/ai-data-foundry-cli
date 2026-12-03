package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// jsonError extracts code, exit, and details from --json error output.
func jsonError(t *testing.T, stderr string) Error {
	t.Helper()
	var got struct {
		Error Error `json:"error"`
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &got); err != nil {
		t.Fatalf("not a JSON error: %q", stderr)
	}
	return got.Error
}

const (
	jobID      = "7a3f0c1e-1111-4222-8333-944455556666"
	sid        = "5b1d0c1e-1111-4222-8333-944455556666"
	batchBase  = "/api/v1/projects/P1/batch-jobs"
	runningJob = `{"id":"` + jobID + `","kind":"rerun","status":"running","selectionId":"` + sid + `","totalCount":32000,"processedCount":4000,"outcomeCounts":{"sent":3982,"failed":0,"skipped":18},"skipBreakdown":{},"cancelRequested":false,"inFlightCount":120,"settled":false,"error":null,"createdAt":"2026-11-19T01:00:00.000Z","startedAt":null,"completedAt":null}`
	queuedJob  = `{"id":"` + jobID + `","kind":"move","status":"queued","selectionId":"` + sid + `","totalCount":3,"processedCount":0,"outcomeCounts":{"sent":0,"failed":0,"skipped":0},"skipBreakdown":{},"cancelRequested":false,"inFlightCount":null,"settled":null,"error":null,"createdAt":"2026-11-19T01:00:00.000Z","startedAt":null,"completedAt":null}`
)

func TestBatchStartSendsKindFields(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + batchBase: {http.StatusCreated, queuedJob}})
	r := runRoutes(t, f, "batch", "start", "move", "--selection", sid, "--confirm-count", "3", "--target-path", "/forms/2024", "--create-path")
	if r.code != ExitOK || r.stdout != jobID+"\tqueued\n" || !strings.Contains(r.stderr, "aidf batch get "+jobID) {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	want := `POST ` + batchBase + ` {"kind":"move","selectionSetId":"` + sid + `","confirmCount":3,"targetPath":"/forms/2024","createPath":true}`
	if s := f.seen(); len(s) != 1 || s[0] != want {
		t.Errorf("request:\n%v\nwant\n%s", s, want)
	}

	r = runRoutes(t, f, "batch", "start", "report", "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"selectionId":"`+sid+`"`) || strings.Count(r.stdout, "\n") != 1 {
		t.Errorf("--json should print the server response on one line: %q", r.stdout)
	}
	if s := f.seen(); s[len(s)-1] != `POST `+batchBase+` {"kind":"report"}` {
		t.Errorf("report without a selection set: %v", s)
	}
}

func TestBatchStartInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + batchBase: {http.StatusCreated, queuedJob}})
	for _, args := range [][]string{
		{"batch", "start", "move", "--selection", sid, "--allow-unknown-version"},
		{"batch", "start", "rerun", "--selection", sid, "--target-folder", "3"},
		{"batch", "start", "bundle"},
		{"batch", "start", "bundle", "--selection", "not-a-uuid"},
		{"batch", "start", "move", "--selection", sid},
		{"batch", "start", "move", "--selection", sid, "--target-folder", "3", "--target-path", "/a"},
		{"batch", "start", "move", "--selection", sid, "--target-folder", "3", "--create-path"},
		{"batch", "start", "report", "--confirm-count", "3"},
		{"batch", "start", "delete", "--selection", sid},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestBatchStartConfirmCountMismatch(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + batchBase: {http.StatusBadRequest, `{"message":"x","code":"CONFIRM_COUNT_MISMATCH","currentCount":31990}`}})
	r := runRoutes(t, f, "batch", "start", "bundle", "--selection", sid, "--confirm-count", "32000", "--json")
	e := jsonError(t, r.stderr)
	if r.code != ExitUsage || e.Code != "confirm_count_mismatch" || e.Details == nil || e.Details.CurrentCount == nil || *e.Details.CurrentCount != 31990 {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if !strings.Contains(e.Message, "--confirm-count 31990") {
		t.Errorf("should tell the value to rerun with: %q", e.Message)
	}
}

func TestBatchListGetCancel(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + batchBase:                            {0, `{"items":[` + runningJob + `],"nextCursor":"CUR1","hasMore":true}`},
		"GET " + batchBase + "/" + jobID:              {0, strings.Replace(runningJob, `"error":null`, `"error":{"code":"RUN_FAILED","message":"job run error"}`, 1)},
		"POST " + batchBase + "/" + jobID + "/cancel": {0, strings.Replace(runningJob, `"cancelRequested":false`, `"cancelRequested":true`, 1)},
	})
	r := runRoutes(t, f, "batch", "list", "--limit", "1")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PROCESSED") || !strings.Contains(r.stdout, jobID) || !strings.Contains(r.stderr, "--cursor CUR1") {
		t.Fatalf("list: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != "GET "+batchBase+"?limit=1" {
		t.Errorf("list request: %v", s)
	}

	r = runRoutes(t, f, "batch", "get", jobID)
	if r.code != ExitOK || !strings.Contains(r.stdout, "SENT") || !strings.Contains(r.stdout, "3982") {
		t.Fatalf("get: exit=%d stdout=%q", r.code, r.stdout)
	}
	if !strings.Contains(r.stderr, "RUN_FAILED") || !strings.Contains(r.stderr, "120 dispatched") {
		t.Errorf("get notice: %q", r.stderr)
	}

	r = runRoutes(t, f, "batch", "cancel", jobID)
	if r.code != ExitOK || r.stdout != jobID+"\trunning\n" || !strings.Contains(r.stderr, "chunk") {
		t.Errorf("cancel: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}

	r = runRoutes(t, f, "batch", "get", "J1", "--json")
	if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
		t.Errorf("non-uuid jobId: %d %q", r.code, r.stderr)
	}
}

func TestBatchCancelFinishedJobIsError(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + batchBase + "/" + jobID + "/cancel": {http.StatusConflict, `{"message":"job already finished"}`}})
	r := runRoutes(t, f, "batch", "cancel", jobID, "--json")
	if e := jsonError(t, r.stderr); r.code != ExitConflict || e.Code != "conflict" || !strings.Contains(e.Message, "already finished") {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestBatchResultsAndDownload(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + batchBase + "/" + jobID + "/results":               {0, `{"items":[{"name":"part-0001.zip","size":2,"contentType":"application/zip","partNo":1,"documentCount":5},{"name":"manifest.csv","size":4,"contentType":"text/csv","partNo":null,"documentCount":5},{"name":"..","size":1,"contentType":"x","partNo":null,"documentCount":0}]}`},
		"GET " + batchBase + "/" + jobID + "/results/part-0001.zip": {0, "PK"},
		"GET " + batchBase + "/" + jobID + "/results/manifest.csv":  {0, "a,b\n"},
	})
	r := runRoutes(t, f, "batch", "results", jobID)
	if r.code != ExitOK || !strings.Contains(r.stdout, "DOCUMENTS") || !strings.Contains(r.stdout, "part-0001.zip") {
		t.Fatalf("results: exit=%d stdout=%q", r.code, r.stdout)
	}

	dest := t.TempDir()
	r = runRoutes(t, f, "batch", "download", jobID, "--all", "--dest", dest, "--json")
	if r.code != ExitOK {
		t.Fatalf("download: exit=%d stderr=%q", r.code, r.stderr)
	}
	var got batchDownloadResult
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got.JobID != jobID || len(got.Files) != 2 {
		t.Fatalf("download --json: %v %q", err, r.stdout)
	}
	want := filepath.Join(dest, jobID, "manifest.csv")
	if got.Files[1].Path != want || got.Files[1].SizeBytes != 4 {
		t.Errorf("saved path: %+v", got.Files[1])
	}
	if b, err := os.ReadFile(want); err != nil || string(b) != "a,b\n" {
		t.Errorf("saved content: %q %v", b, err)
	}
	if !strings.Contains(r.stderr, `".."`) {
		t.Errorf("names unusable as paths should be skipped with a notice: %q", r.stderr)
	}

	r = runRoutes(t, f, "batch", "download", jobID, "manifest.csv", "--dest", dest)
	if r.code != ExitOK || r.stdout != want+"\n" {
		t.Errorf("single name: exit=%d stdout=%q", r.code, r.stdout)
	}
}

func TestBatchDownloadInputAndMissing(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{})
	for _, args := range [][]string{
		{"batch", "download", jobID},
		{"batch", "download", jobID, "a.csv", "--all"},
		{"batch", "download", jobID, "../x"},
		{"batch", "download", jobID, ".."},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}

	dest := t.TempDir()
	r := runRoutes(t, f, "batch", "download", jobID, "missing.csv", "--dest", dest, "--json")
	if e := jsonError(t, r.stderr); r.code != ExitError || !strings.Contains(e.Message, "aidf batch results") {
		t.Errorf("missing name: exit=%d stderr=%q", r.code, r.stderr)
	}
	if entries, _ := os.ReadDir(filepath.Join(dest, jobID)); len(entries) != 0 {
		t.Errorf("failure should leave no file: %v", entries)
	}
}
