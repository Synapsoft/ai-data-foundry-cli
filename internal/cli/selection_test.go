package cli

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

const (
	selBase     = "/api/v1/projects/P1/selections"
	buildingSel = `{"id":"` + sid + `","status":"building","criteria":{},"totalCount":null,"statusCounts":null,"error":null,"createdAt":"2026-11-19T01:00:00.000Z","readyAt":null,"expiresAt":"2027-02-17T01:00:00.000Z"}`
	readySel    = `{"id":"` + sid + `","status":"ready","criteria":{},"totalCount":32,"statusCounts":{"FAILED":30,"NONE":2},"error":null,"createdAt":"2026-11-19T01:00:00.000Z","readyAt":"2026-11-19T01:00:05.000Z","expiresAt":"2027-02-17T01:00:00.000Z","summary":null,"sample":null,"recompute":null}`
	failedSel   = `{"id":"` + sid + `","status":"failed","criteria":{},"totalCount":null,"statusCounts":null,"error":{"code":"SOURCE_NOT_AVAILABLE","message":"source selection set is no longer available"},"createdAt":"c","readyAt":null,"expiresAt":"e"}`
	otherSID    = "6c2e0c1e-1111-4222-8333-944455556666"
)

// runFakeFast runs aidf with fast polling.
func runFakeFast(t *testing.T, f *routeFake, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	var out, errb bytes.Buffer
	app := &App{
		Version: "1.2.3", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, ConfigDir: dir,
		tuneConfig: func(c *config.Config) {
			c.PollInterval = time.Millisecond
			c.PollTimeout = 30 * time.Millisecond
		},
	}
	code := app.Run(context.Background(), append(args, "--base-url", f.URL, "--project", "P1"))
	return result{code, out.String(), errb.String()}
}

func TestSelectionCreateSendsCriteria(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + selBase: {http.StatusCreated, buildingSel}})
	r := runRoutes(t, f, "selection", "create", "--folder", "12", "--subfolders", "--status", "failed,stopped", "--status", "FAILED",
		"--external-id", "법령ID=0093*", "--from-job", jobID, "--outcome", "failed", "--since", "2026-11-01T00:00:00+09:00")
	if r.code != ExitOK || r.stdout != sid+"\tbuilding\n" || !strings.Contains(r.stderr, "aidf selection get "+sid) {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	want := `POST ` + selBase + ` {"folderId":12,"includeSubfolders":true,"flowStatuses":["FAILED","STOPPED"],"since":"2026-11-01T00:00:00+09:00","externalId":"법령ID=0093*","sourceJobId":"` + jobID + `","outcome":"failed"}`
	if s := f.seen(); len(s) != 1 || s[0] != want {
		t.Errorf("request:\n%v\nwant\n%s", s, want)
	}
}

func TestSelectionCreateInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"POST " + selBase: {http.StatusCreated, buildingSel}})
	for _, args := range [][]string{
		{"selection", "create", "--status", "DONE"},
		{"selection", "create", "--subfolders"},
		{"selection", "create", "--outcome", "failed"},
		{"selection", "create", "--from-job", jobID, "--outcome", "lost"},
		{"selection", "create", "--from-selection", "abc"},
		{"selection", "create", "--external-id", "novalue"},
		{"selection", "create", "--folder", "0"},
		{"selection", "combine", "union", sid, otherSID},
		{"selection", "combine", "difference", sid},
	} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestSelectionWaitOutcomes(t *testing.T) {
	cases := []struct {
		get    string
		exit   int
		code   string
		stdout string
	}{
		{readySel, ExitOK, "", sid + "\tready\t32\n"},
		{failedSel, ExitError, "selection_failed", sid + "\tfailed\n"},
		{buildingSel, ExitTimeout, "timeout", sid + "\tbuilding\n"},
	}
	for _, tc := range cases {
		f := newRouteFake(t, map[string]stubResponse{
			"POST " + selBase + "/combine": {http.StatusCreated, buildingSel},
			"GET " + selBase + "/" + sid:   {0, tc.get},
		})
		r := runFakeFast(t, f, "selection", "combine", "difference", sid, otherSID, "--wait")
		if r.code != tc.exit || r.stdout != tc.stdout {
			t.Errorf("%s: exit=%d stdout=%q stderr=%q", tc.code, r.code, r.stdout, r.stderr)
		}
		if tc.code == "selection_failed" && !strings.Contains(r.stderr, "SOURCE_NOT_AVAILABLE") {
			t.Errorf("should report the failure code: %q", r.stderr)
		}
		if tc.code != "" {
			r = runFakeFast(t, f, "selection", "combine", "difference", sid, otherSID, "--wait", "--json")
			if e := jsonError(t, r.stderr); e.Code != tc.code || !strings.Contains(r.stdout, `"id":"`+sid+`"`) {
				t.Errorf("%s --json: stdout=%q stderr=%q", tc.code, r.stdout, r.stderr)
			}
		}
	}
}

func TestSelectionReads(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + selBase:                             {0, `{"items":[` + buildingSel + `],"nextCursor":"N1","hasMore":true}`},
		"GET " + selBase + "/" + sid:                 {0, readySel},
		"GET " + selBase + "/" + sid + "/items":      {0, `{"items":[{"documentUuid":"550e","name":"a.hwp","present":true,"folderPath":[],"snapshotFlowStatus":"FAILED","flowStatus":"CONVERTED","externalIds":{},"flowId":null,"flowVersionId":null,"lastRunAt":null,"failureStage":null,"failureCode":"FLOW_RUN_FAILED","failureSummary":"x"}],"nextCursor":null,"hasMore":false,"totalCount":32}`},
		"POST " + selBase + "/" + sid + "/recompute": {0, `{"status":"ready","requestedAt":"r","computedAt":"c","changedCount":3,"missingCount":1,"currentStatusCounts":{}}`},
	})
	r := runRoutes(t, f, "selection", "list")
	if r.code != ExitOK || !strings.Contains(r.stdout, "EXPIRES") || !strings.Contains(r.stderr, "--cursor N1") {
		t.Errorf("list: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "selection", "get", sid)
	if r.code != ExitOK || !strings.Contains(r.stdout, "32") || !strings.Contains(r.stdout, "STATUS  COUNT") || !strings.Contains(r.stdout, "FAILED  30") {
		t.Errorf("get: exit=%d stdout=%q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "selection", "get", sid, "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"statusCounts":{"FAILED":30,"NONE":2}`) {
		t.Errorf("get --json: %q", r.stdout)
	}
	r = runRoutes(t, f, "selection", "items", sid)
	if r.code != ExitOK || !strings.Contains(r.stdout, "FAILURE_CODE") || !strings.Contains(r.stdout, "FLOW_RUN_FAILED") || !strings.Contains(r.stderr, "32 total") {
		t.Errorf("items: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "selection", "recompute", sid)
	if r.code != ExitOK || r.stdout != "ready\t3\t1\n" {
		t.Errorf("recompute: exit=%d stdout=%q", r.code, r.stdout)
	}
}
