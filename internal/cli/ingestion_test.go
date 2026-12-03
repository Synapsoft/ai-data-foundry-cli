package cli

import (
	"net/http"
	"strings"
	"testing"
)

const ingBase = "/api/v1/projects/P1/ingestion"

const ingSource = `{"id":7,"type":"S3","name":"백업","rootConfig":{"bucket":"b"},"scheduleInterval":"1D","scheduleEnabled":false,"targetFolderId":null,"resolvedTargetFolderId":12,"lastRunAt":null,"nextRunAt":"2026-11-21T00:00:00.000Z","status":"ACTIVE","lastErrorCode":null,"lastErrorAt":null,"createdAt":"2026-11-20T00:00:00.000Z"}`

const ingJob = `{"id":9,"uuid":"u9","sourceId":7,"sourceName":"백업","status":"COMPLETED","runMode":"MANUAL","totalCount":2,"successCount":1,"failCount":0,"skippedCount":1,"createdAt":"t1","startedAt":null,"completedAt":"t2"}`

func ingestionFake(t *testing.T) *routeFake {
	started := `{"jobId":9,"uuid":"u9","status":"PENDING","alreadyRunning":false}`
	return newRouteFake(t, map[string]stubResponse{
		"GET " + ingBase + "/sources":              {0, `[` + ingSource + `]`},
		"POST " + ingBase + "/sources":             {http.StatusCreated, ingSource},
		"PATCH " + ingBase + "/sources/7":          {0, ingSource},
		"DELETE " + ingBase + "/sources/7":         {http.StatusNoContent, ``},
		"GET " + ingBase + "/sources/7/browse":     {0, `{"items":[{"id":"f1","name":"docs","isFolder":true},{"id":"k/a.pdf","name":"a.pdf","mimeType":"application/pdf","size":1500,"modifiedAt":"m"}],"nextCursor":"n 2"}`},
		"PATCH " + ingBase + "/sources/7/schedule": {0, ingSource},
		"POST " + ingBase + "/sources/7/run-now":   {http.StatusCreated, `{"jobId":9,"uuid":"u9","status":"RUNNING","alreadyRunning":true}`},
		"POST " + ingBase + "/jobs":                {http.StatusCreated, started},
		"GET " + ingBase + "/jobs":                 {0, `[` + ingJob + `]`},
		"GET " + ingBase + "/jobs/9":               {0, ingJob},
		"GET " + ingBase + "/jobs/9/items":         {0, `[{"id":1,"sourceItemId":"k/a.pdf","sourceName":"a.pdf","mimeType":null,"status":"SKIPPED","reasonCode":"ALREADY_INGESTED","reason":"r","documentId":null,"documentUuid":null,"documentName":null,"documentStatus":null,"processedAt":"t3"}]`},
		"GET " + ingBase + "/sources/8/browse":     {http.StatusConflict, `{"errorCode":"INGESTION_SOURCE_OWNER_LEFT","message":"m"}`},
		"POST " + ingBase + "/sources/8/run-now":   {http.StatusForbidden, `{"message":"Source does not belong to this project"}`},
		"PATCH " + ingBase + "/sources/8":          {http.StatusBadRequest, `{"message":"IMAP test failed: auth rejected"}`},
		"DELETE " + ingBase + "/sources/8":         {http.StatusNotFound, `{"message":"Ingestion source 8 not found"}`},
	})
}

// runIngestionStdin is like runRoutes but supplies stdin.
func runIngestionStdin(t *testing.T, f *routeFake, stdin string, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, stdin, append(args, "--base-url", f.URL, "--project", "P1")...)
}

func TestIngestionSources(t *testing.T) {
	f := ingestionFake(t)
	r := runRoutes(t, f, "ingestion", "sources")
	if r.code != ExitOK || !strings.Contains(r.stdout, "TARGET_FOLDER") || !strings.Contains(r.stdout, "1D(off)") || !strings.Contains(r.stdout, "auto:12") {
		t.Errorf("table: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "sources", "--json")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `[{"id":7,"type":"S3"`) || strings.Count(r.stdout, "\n") != 1 {
		t.Errorf("--json: %q", r.stdout)
	}
}

func TestIngestionCreate(t *testing.T) {
	f := ingestionFake(t)
	root := writeTemp(t, "root.json", `{"bucket":"b"}`)
	r := runIngestionStdin(t, f, `{"accessKeyId":"AK","secretAccessKey":"secret-sk"}`,
		"ingestion", "create", "--type", "S3", "--name", "백업", "--credentials", "-", "--root-config", root, "--folder", "3")
	if r.code != ExitOK || r.stdout != "7\n" || strings.Contains(r.stderr, "secret-sk") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	want := `POST ` + ingBase + `/sources {"type":"S3","name":"백업","credentials":{"accessKeyId":"AK","secretAccessKey":"secret-sk"},"rootConfig":{"bucket":"b"},"targetFolderId":3}`
	if s := f.seen(); len(s) != 1 || s[0] != want {
		t.Errorf("request: %v", s)
	}
	// web-scraping sends an empty object without credentials.
	page := writeTemp(t, "page.json", `{"pageUrl":"https://example.com"}`)
	r = runRoutes(t, f, "ingestion", "create", "--type", "web-scraping", "--name", "w", "--root-config", page, "--json")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `{"id":7`) {
		t.Errorf("web: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); !strings.Contains(s[len(s)-1], `"type":"WEB_SCRAPING","name":"w","credentials":{}`) {
		t.Errorf("web request: %v", s)
	}
}

func TestIngestionInputErrorsSendNothing(t *testing.T) {
	f := ingestionFake(t)
	cred := writeTemp(t, "c.json", `{"accessKeyId":"AK","secretAccessKey":"secret-sk"}`)
	notObj := writeTemp(t, "bad.json", `["secret-sk"]`)
	bucket := writeTemp(t, "r.json", `{"bucket":"b"}`)
	items51 := "[" + strings.TrimSuffix(strings.Repeat(`{"id":"a","name":"a"},`, 51), ",") + "]"
	cases := [][]string{
		{"ingestion", "create", "--type", "dropbox", "--name", "n", "--credentials", cred},
		{"ingestion", "create", "--type", "s3", "--credentials", cred, "--root-config", bucket},
		{"ingestion", "create", "--type", "s3", "--name", "n", "--root-config", bucket},
		{"ingestion", "create", "--type", "s3", "--name", "n", "--credentials", notObj, "--root-config", bucket},
		{"ingestion", "create", "--type", "s3", "--name", "n", "--credentials", cred},
		{"ingestion", "create", "--type", "s3", "--name", "n", "--credentials", "-", "--root-config", "-"},
		{"ingestion", "create", "--type", "s3", "--name", "n", "--credentials", cred, "--root-config", bucket, "--folder", "-1"},
		{"ingestion", "update", "7"},
		{"ingestion", "update", "x", "--name", "n"},
		{"ingestion", "update", "7", "--folder", "3", "--clear-folder"},
		{"ingestion", "delete", "7"},
		{"ingestion", "run-now", "7"},
		{"ingestion", "schedule", "7"},
		{"ingestion", "schedule", "7", "--interval", "2h"},
		{"ingestion", "schedule", "7", "--interval", "6h", "--off"},
		{"ingestion", "collect", "7"},
		{"ingestion", "collect", "7", "--items", writeTemp(t, "i.json", items51)},
		{"ingestion", "collect", "7", "--items", writeTemp(t, "e.json", `[]`)},
		{"ingestion", "collect", "7", "--items", writeTemp(t, "n.json", `[{"id":"a"}]`)},
		{"ingestion", "collect", "7", "--items", writeTemp(t, "f.json", `{"items":[{"id":"f1","name":"docs","isFolder":true}]}`)},
		{"ingestion", "collect", "7", "--items", writeTemp(t, "ok.json", `[{"id":"a","name":"a"}]`)},
		{"ingestion", "jobs", "--limit", "0"},
		{"ingestion", "job", "0"},
		{"ingestion", "items"},
	}
	for _, args := range cases {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
		if strings.Contains(r.stderr, "secret-sk") {
			t.Errorf("%v: credentials appeared in the error: %q", args, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("a usage error must not send a request: %v", s)
	}
}

func TestIngestionUpdateDeleteSchedule(t *testing.T) {
	f := ingestionFake(t)
	cred := writeTemp(t, "c.json", `{"user":"u","password":"pw"}`)
	r := runRoutes(t, f, "ingestion", "update", "7", "--name", "새 이름", "--credentials", cred, "--clear-folder")
	if r.code != ExitOK || r.stdout != "7\n" {
		t.Errorf("update: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "delete", "7", "--yes", "--json")
	if r.code != ExitOK || r.stdout != `{"source_id":7,"deleted":true}`+"\n" {
		t.Errorf("delete: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "schedule", "7", "--interval", "12h", "--folder", "4")
	if r.code != ExitOK || r.stdout != "7\n" || !strings.Contains(r.stderr, "12H") {
		t.Errorf("schedule: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "schedule", "7", "--off")
	if r.code != ExitOK || !strings.Contains(r.stderr, "turned off") {
		t.Errorf("schedule off: %d %q %q", r.code, r.stdout, r.stderr)
	}
	want := []string{
		`PATCH ` + ingBase + `/sources/7 {"credentials":{"user":"u","password":"pw"},"name":"새 이름","targetFolderId":null}`,
		`DELETE ` + ingBase + `/sources/7`,
		`PATCH ` + ingBase + `/sources/7/schedule {"enabled":true,"interval":"12H","targetFolderId":4}`,
		`PATCH ` + ingBase + `/sources/7/schedule {"enabled":false,"interval":null}`,
	}
	if s := f.seen(); strings.Join(s, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s", strings.Join(s, "\n"))
	}
}

func TestIngestionBrowseCollectRun(t *testing.T) {
	f := ingestionFake(t)
	r := runRoutes(t, f, "ingestion", "browse", "7", "--parent", "f1")
	if r.code != ExitOK || !strings.Contains(r.stdout, "folder") || !strings.Contains(r.stdout, "1500") ||
		!strings.Contains(r.stderr, "aidf ingestion browse 7 --cursor 'n 2' --parent f1") {
		t.Errorf("browse: %d %q %q", r.code, r.stdout, r.stderr)
	}
	// Pick only files from browse --json output and pass them as is. Fields outside the DTO (modifiedAt etc.) are not sent.
	items := `{"items":[{"id":"k/a.pdf","name":"a.pdf","mimeType":"application/pdf","size":1500,"isFolder":false,"modifiedAt":"m","parentId":null}],"nextCursor":null}`
	r = runIngestionStdin(t, f, items, "ingestion", "collect", "7", "--items", "-", "--folder", "5", "--yes")
	if r.code != ExitOK || r.stdout != "9\n" || !strings.Contains(r.stderr, "aidf ingestion job 9") {
		t.Errorf("collect: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "run-now", "7", "--yes")
	if r.code != ExitOK || r.stdout != "9\n" || !strings.Contains(r.stderr, "no new job was created") {
		t.Errorf("run-now: %d %q %q", r.code, r.stdout, r.stderr)
	}
	want := []string{
		`GET ` + ingBase + `/sources/7/browse?parentId=f1`,
		`POST ` + ingBase + `/jobs {"sourceId":7,"selectedItems":[{"id":"k/a.pdf","name":"a.pdf","mimeType":"application/pdf","size":1500}],"targetFolderId":5}`,
		`POST ` + ingBase + `/sources/7/run-now`,
	}
	if s := f.seen(); strings.Join(s, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s", strings.Join(s, "\n"))
	}
}

func TestIngestionJobsReads(t *testing.T) {
	f := ingestionFake(t)
	r := runRoutes(t, f, "ingestion", "jobs", "--source", "7", "--limit", "1")
	if r.code != ExitOK || !strings.Contains(r.stdout, "JOB_ID") || !strings.Contains(r.stdout, "COMPLETED") || !strings.Contains(r.stderr, "--offset 1") {
		t.Errorf("jobs: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ingestion", "job", "9", "--json")
	if r.code != ExitOK || r.stdout != ingJob+"\n" {
		t.Errorf("job: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "ingestion", "items", "9")
	if r.code != ExitOK || !strings.Contains(r.stdout, "ALREADY_INGESTED") {
		t.Errorf("items: %d %q", r.code, r.stdout)
	}
	if s := f.seen(); s[0] != `GET `+ingBase+`/jobs?limit=1&sourceId=7` {
		t.Errorf("request: %v", s)
	}
	r = runRoutes(t, f, "ingestion", "jobs")
	if s := f.seen(); s[len(s)-1] != `GET `+ingBase+`/jobs?limit=50` || r.code != ExitOK {
		t.Errorf("default limit: %v", s)
	}
}

// A connection-check failure carries the server's reason (code and message) in the message and the --json details. Sent credential values are masked.
func TestIngestionCreateShowsServerReason(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"POST " + ingBase + "/sources": {http.StatusBadRequest, `{"statusCode":400,"code":"DOMAIN_NOT_ALLOWED","message":"화이트리스트에 없는\n도메인입니다: example.com"}`},
	})
	r := runIngestionStdin(t, f, `{"pageUrl":"https://example.com"}`, "--json", "ingestion", "create", "--type", "web-scraping", "--name", "x", "--root-config", "-")
	e := jsonError(t, r.stderr)
	if r.code != ExitUsage || e.Details == nil || e.Details.ServerCode != "DOMAIN_NOT_ALLOWED" || e.Details.ServerMessage != "화이트리스트에 없는 도메인입니다: example.com" ||
		!strings.Contains(e.Message, "DOMAIN_NOT_ALLOWED: 화이트리스트에 없는 도메인입니다") {
		t.Errorf("web-scraping: %d %q", r.code, r.stderr)
	}

	f = newRouteFake(t, map[string]stubResponse{
		"POST " + ingBase + "/sources": {http.StatusBadRequest, `{"statusCode":400,"message":"IMAP test failed: bad login mailuser@x.com / secret-pw"}`},
	})
	r = runIngestionStdin(t, f, `{"user":"mailuser@x.com","password":"secret-pw"}`, "ingestion", "create", "--type", "email-imap", "--name", "m", "--credentials", "-", "--root-config", writeTemp(t, "imap.json", `{"host":"imap.x.com"}`))
	if r.code != ExitUsage || !strings.Contains(r.stderr, "IMAP test failed: bad login *** / ***") || strings.Contains(r.stderr, "secret-pw") {
		t.Errorf("imap: %d %q", r.code, r.stderr)
	}

	// update masks too. Values under secret keys are masked even when shorter than 4 characters, and values containing spaces are masked before whitespace is collapsed.
	f = newRouteFake(t, map[string]stubResponse{
		"PATCH " + ingBase + "/sources/7": {http.StatusBadRequest, `{"message":"IMAP test failed: user bob pw abc token \"a  b c\""}`},
	})
	r = runIngestionStdin(t, f, `{"user":"bob","password":"abc","token":"a  b c"}`, "--json", "ingestion", "update", "7", "--credentials", "-")
	e = jsonError(t, r.stderr)
	if r.code != ExitUsage || e.Details == nil || e.Details.ServerMessage != `IMAP test failed: user bob pw *** token "***"` {
		t.Errorf("update: %d %q", r.code, r.stderr)
	}
}

// browse connects with the stored credentials, so the CLI does not know which values to mask and does not relay the server's text.
func TestIngestionBrowseHidesServerReason(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + ingBase + "/sources/7/browse": {http.StatusBadRequest, `{"code":"IMAP_AUTH","message":"bad login mailuser / stored-pw"}`},
	})
	r := runRoutes(t, f, "--json", "ingestion", "browse", "7")
	if r.code != ExitUsage || strings.Contains(r.stderr, "stored-pw") || strings.Contains(r.stderr, "server_message") {
		t.Errorf("browse: %d %q", r.code, r.stderr)
	}
}

func TestIngestionServerErrors(t *testing.T) {
	f := ingestionFake(t)
	cases := []struct {
		args       []string
		code       string
		exit       int
		msgContain string
	}{
		{[]string{"ingestion", "browse", "8"}, "conflict", ExitConflict, "INGESTION_SOURCE_OWNER_LEFT"},
		{[]string{"ingestion", "run-now", "8", "--yes"}, "permission_denied", ExitError, "ingestion.edit"},
		{[]string{"ingestion", "update", "8", "--name", "n"}, "invalid_input", ExitUsage, "failed to connect"},
		{[]string{"ingestion", "delete", "8", "--yes"}, "api_error", ExitError, "ingestion source or job"},
	}
	for _, tc := range cases {
		r := runRoutes(t, f, append([]string{"--json"}, tc.args...)...)
		e := jsonError(t, r.stderr)
		if r.code != tc.exit || e.Code != tc.code || !strings.Contains(e.Message, tc.msgContain) || strings.Contains(r.stderr, "secret-pw") {
			t.Errorf("%v: exit=%d stderr=%q", tc.args, r.code, r.stderr)
		}
	}
}

func TestIngestionCollectNeedsYesAnd400Hint(t *testing.T) {
	items := writeTemp(t, "ok.json", `[{"id":"a","name":"a.pdf"}]`)
	f := newRouteFake(t, map[string]stubResponse{
		"POST " + ingBase + "/jobs": {http.StatusBadRequest, `{"statusCode":400,"message":["selectedItems.0.property id should not exist"]}`},
	})
	r := runRoutes(t, f, "ingestion", "collect", "7", "--items", items)
	if r.code != ExitUsage || !strings.Contains(r.stderr, "credits") || !strings.Contains(r.stderr, "--yes") || len(f.seen()) != 0 {
		t.Errorf("without --yes: %d %q %v", r.code, r.stderr, f.seen())
	}
	r = runRoutes(t, f, "--json", "ingestion", "collect", "7", "--items", items, "--yes")
	if e := jsonError(t, r.stderr); !strings.Contains(e.Message, "always reject collect with 400") || !strings.Contains(e.Message, "aidf ingestion run-now") {
		t.Errorf("400: %d %q", r.code, r.stderr)
	}
}
