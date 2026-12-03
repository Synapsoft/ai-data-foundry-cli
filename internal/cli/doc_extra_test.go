package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	docxBase = "/api/v1/projects/P1/documents"
	docxUUID = "8d2e0c1e-1111-4222-8333-944455556666"
)

func docExtraFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + docxBase + "/summary":                 {0, `{"total":3,"completedCurrent":1,"hasStartedProcessing":true,"recentUploads":[{"id":7,"documentId":70,"documentName":"a.pdf","documentUuid":"` + docxUUID + `","flowStatus":null}],"recentResults":[{"id":8,"documentId":80,"documentName":"b.pdf","documentUuid":"u8","flowStatus":"CONVERTED"}]}`},
		"GET " + docxBase + "/" + docxUUID + "/detail": {0, `{"projectDocumentId":7,"documentUuid":"` + docxUUID + `","name":"a.pdf","documentType":"pdf","pageCount":2,"status":"CONVERTED","flowStatus":"FAILED","uploadedAt":"t","addedAt":"t","lastRunAt":null,"failureCode":"E1","externalIds":{"lawId":"9"},"folderPath":[{"id":1,"name":"법령"},{"id":2,"name":"2026"}]}`},
		"GET " + docxBase + "/7/trace":                 {0, `{"id":"t1","status":"error","flowVersionNumber":3,"spans":[{"name":"Flow","type":"chain","status":"error","latencyMs":10,"children":[{"name":"Parse","type":"tool","status":"error","latencyMs":4,"error":"bad\npdf","children":[]}]}]}`},
		"PATCH /api/v1/documents/70/rename":            {0, `{"id":70,"name":"새 이름"}`},
		"DELETE " + docxBase + "/7":                    {0, `{"success":true,"projectDocumentId":7,"projectPublicId":"P1"}`},
		"GET " + docxBase + "/7/download":              {0, "PK\x03\x04pages"},
		"GET " + docxBase + "/9/download":              {http.StatusNoContent, ""},
		"GET /api/v1/documents/upload-limits":          {0, `{"maxFileSize":104857600}`},
	})
}

func TestDocSummaryDetailHistory(t *testing.T) {
	f := docExtraFake(t)
	r := runRoutes(t, f, "doc", "summary")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, "3 total, 1 completed on the current version\n") || !strings.Contains(r.stdout, "Recent results") || !strings.Contains(r.stdout, "CONVERTED") {
		t.Errorf("summary: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "doc", "summary", "--json")
	if !strings.HasPrefix(r.stdout, `{"total":3,`) {
		t.Errorf("summary --json should print the raw server response: %q", r.stdout)
	}
	r = runRoutes(t, f, "doc", "detail", docxUUID)
	for _, want := range []string{"FAILURE_CODE         E1", "FOLDER_PATH          /법령/2026", "EXTERNAL_ID.lawId    9", "LAST_RUN_AT          -"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("detail missing %q: %q", want, r.stdout)
		}
	}
	r = runRoutes(t, f, "doc", "trace", "7")
	if r.code != ExitOK || !strings.Contains(r.stdout, "  Parse") || !strings.Contains(r.stdout, "bad pdf") || !strings.Contains(r.stderr, "flow version 3") {
		t.Errorf("history: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestDocRenameDeleteLimits(t *testing.T) {
	f := docExtraFake(t)
	r := runRoutes(t, f, "doc", "rename", "70", "  새 이름 ")
	if r.code != ExitOK || r.stdout != "70\t새 이름\n" {
		t.Errorf("rename: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[len(s)-1] != `PATCH /api/v1/documents/70/rename {"name":"새 이름"}` {
		t.Errorf("rename request: %v", s)
	}
	r = runRoutes(t, f, "doc", "delete", "7", "--yes")
	if r.code != ExitOK || r.stdout != "7\n" || !strings.Contains(r.stderr, "from the project") {
		t.Errorf("delete: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "doc", "upload-limits")
	if r.code != ExitOK || r.stdout != "104857600\n" {
		t.Errorf("limits: %d %q", r.code, r.stdout)
	}
}

func TestDocExtraRejectsBadInput(t *testing.T) {
	f := docExtraFake(t)
	for _, args := range [][]string{
		{"doc", "delete", "7"},
		{"doc", "delete", "x", "--yes"},
		{"doc", "detail", "7"},
		{"doc", "trace", "0"},
		{"doc", "rename", "70", " "},
		{"doc", "rename", "70"},
		{"doc", "pages-download", "7", "--type", "pdf"},
		{"doc", "pages-download", "7", "--timeout", "-1"},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input or missing --yes should not send a request: %v", s)
	}
}

func TestDocPagesDownload(t *testing.T) {
	f := docExtraFake(t)
	dest := t.TempDir()
	r := runRoutes(t, f, "doc", "pages-download", "7", "--type", "md", "--dest", dest)
	path := filepath.Join(dest, "7.pages.zip")
	if r.code != ExitOK || r.stdout != path+"\n" {
		t.Fatalf("%d %q %q", r.code, r.stdout, r.stderr)
	}
	if b, _ := os.ReadFile(path); string(b) != "PK\x03\x04pages" {
		t.Errorf("saved content: %q", b)
	}
	if s := f.seen(); s[len(s)-1] != "GET "+docxBase+"/7/download?type=md" {
		t.Errorf("requests: %v", s)
	}
	r = runRoutes(t, f, "--json", "doc", "pages-download", "9", "--dest", dest)
	if e := jsonError(t, r.stderr); r.code != ExitError || e.Code != "api_error" || !strings.Contains(e.Message, "204") {
		t.Errorf("204: %d %q", r.code, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dest, "9.pages.zip")); !os.IsNotExist(err) {
		t.Errorf("no pages should leave no file: %v", err)
	}
}
