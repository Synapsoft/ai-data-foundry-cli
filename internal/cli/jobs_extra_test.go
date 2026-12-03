package cli

import (
	"net/http"
	"strings"
	"testing"
)

const jobsxUUID = "8d2e0c1e-1111-4222-8333-944455556666"

func TestJobsPauseGetStatus(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"POST /api/v1/jobs/pause":             {http.StatusCreated, `{"documentId":70,"success":true,"message":"Job paused successfully"}`},
		"GET /api/v1/jobs/9":                  {0, `{"id":9,"featureName":"save","status":"FAILED","createdAt":"c","updatedAt":"u","errorData":{"code":"ANALYSIS_FAILED"}}`},
		"GET /api/v1/jobs/workflow-status/P1": {0, `{"isRunning":true,"processingCount":4,"lastRunAt":null}`},
	})
	r := runRoutes(t, f, "jobs", "pause", jobsxUUID, "--yes")
	if r.code != ExitOK || r.stdout != jobsxUUID+"\n" || !strings.Contains(r.stderr, "documentId 70") {
		t.Errorf("pause: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != `POST /api/v1/jobs/pause {"documentId":"`+jobsxUUID+`"}` {
		t.Errorf("pause body: %v", s)
	}
	r = runRoutes(t, f, "jobs", "get", "9")
	if r.code != ExitOK || !strings.Contains(r.stdout, "ANALYSIS_FAILED") || !strings.Contains(r.stdout, "FEATURE") {
		t.Errorf("get: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "jobs", "status")
	if r.code != ExitOK || !strings.Contains(r.stdout, "on        4           -") {
		t.Errorf("status: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "jobs", "status", "--json")
	if r.stdout != `{"isRunning":true,"processingCount":4,"lastRunAt":null}`+"\n" {
		t.Errorf("status --json: %q", r.stdout)
	}
}

func TestJobsExtraInputAndDenied(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"POST /api/v1/jobs/pause": {http.StatusForbidden, `{"message":"Permission denied: flow.edit_run"}`},
		// The server answers a nonexistent job and another project's job with the same 404.
		"GET /api/v1/jobs/7": {http.StatusNotFound, `{"message":"Project not found","error":"Not Found","statusCode":404}`},
	})
	for _, args := range [][]string{{"jobs", "pause", "70", "--yes"}, {"jobs", "pause", jobsxUUID}, {"jobs", "get", "x"}, {"jobs", "status", "x"}} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d %q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("a usage error should send no request: %v", s)
	}
	r := runRoutes(t, f, "jobs", "pause", jobsxUUID)
	if !strings.Contains(r.stderr, "overwritten as STOPPED") || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("without --yes: %q", r.stderr)
	}
	r = runRoutes(t, f, "--json", "jobs", "pause", jobsxUUID, "--yes")
	if e := jsonError(t, r.stderr); r.code != ExitError || e.Code != "permission_denied" || !strings.Contains(e.Message, "flow.edit_run") {
		t.Errorf("403: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "--json", "jobs", "get", "7")
	if e := jsonError(t, r.stderr); r.code != ExitError || !strings.Contains(e.Message, "(404)") || !strings.Contains(e.Message, "jobId") || strings.Contains(e.Message, "Project not found") {
		t.Errorf("404: %d %q", r.code, r.stderr)
	}
}
