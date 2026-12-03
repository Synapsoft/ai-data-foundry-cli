package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const documentsPath = "/api/v1/projects/P1/documents"

const documentPage = `{"items":[
 {"id":11,"documentId":101,"documentUuid":"11111111-1111-1111-1111-111111111111","documentName":"a.pdf","folderId":5,"flowStatus":"CONVERTED","lastRunAt":"2026-01-01T00:00:00Z","flowErrorMessage":null,"isOldVersion":false,"pageCount":3},
 {"id":12,"documentId":102,"documentUuid":"22222222-2222-2222-2222-222222222222","documentName":"b.pdf","folderId":null,"flowStatus":null,"lastRunAt":null,"flowErrorMessage":null,"isOldVersion":true,"pageCount":1}
],"nextCursor":"c2","hasMore":true,"totalCount":7}`

func TestDocumentsTableAndQuery(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"GET " + documentsPath: {http.StatusOK, documentPage}})
	r := runRoutes(t, f, "documents", "--folder", "5", "--recursive", "--status", "uploaded, failed", "--search", "계약", "--limit", "20", "--cursor", "c1")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "PROJECT_DOCUMENT_ID") {
		t.Fatalf("table: %q", r.stdout)
	}
	if f := strings.Fields(lines[1]); strings.Join(f, " ") != "11 101 11111111-1111-1111-1111-111111111111 a.pdf 5 CONVERTED" {
		t.Errorf("first row: %q", lines[1])
	}
	if f := strings.Fields(lines[2]); strings.Join(f, " ") != "12 102 22222222-2222-2222-2222-222222222222 b.pdf - -" {
		t.Errorf("root and not-run rows should show -: %q", lines[2])
	}
	if !strings.Contains(r.stderr, "aidf documents --cursor c2 (keep the other options)") {
		t.Errorf("next page notice: %q", r.stderr)
	}
	want := "GET " + documentsPath + "?cursor=c1&flowStatus=UPLOADED%2CFAILED&folderId=5&includeSubfolders=true&limit=20&q=%EA%B3%84%EC%95%BD"
	if s := f.seen(); len(s) != 1 || s[0] != want {
		t.Errorf("requests: %v", s)
	}
}

func TestDocumentsJSON(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"GET " + documentsPath: {http.StatusOK, documentPage}})
	r := runRoutes(t, f, "documents", "--json")
	var got struct {
		Items      []map[string]any `json:"items"`
		NextCursor *string          `json:"next_cursor"`
		HasMore    bool             `json:"has_more"`
		TotalCount *int64           `json:"total_count"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || len(got.Items) != 2 {
		t.Fatalf("JSON: %v %q", err, r.stdout)
	}
	first := got.Items[0]
	if first["project_document_id"] != float64(11) || first["document_uuid"] != "11111111-1111-1111-1111-111111111111" || first["folder_id"] != float64(5) || first["flow_status"] != "CONVERTED" || first["page_count"] != float64(3) {
		t.Errorf("item: %v", first)
	}
	if got.Items[1]["folder_id"] != nil || got.Items[1]["flow_status"] != nil || got.Items[1]["is_old_version"] != true {
		t.Errorf("null should stay null: %v", got.Items[1])
	}
	if got.NextCursor == nil || *got.NextCursor != "c2" || !got.HasMore || got.TotalCount == nil || *got.TotalCount != 7 {
		t.Errorf("page info: %+v", got)
	}
	if s := f.seen(); len(s) != 1 || s[0] != "GET "+documentsPath+"?limit=100" {
		t.Errorf("default request is root with 100 items: %v", s)
	}
}

func TestDocumentsInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"GET " + documentsPath: {http.StatusOK, documentPage}})
	for _, args := range [][]string{
		{"documents", "--status", "DONE"},
		{"documents", "--limit", "0"},
		{"documents", "--limit", "101"},
		{"documents", "--folder", "-1"},
		{"documents", "extra"},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if r.code != ExitUsage || errorCode(t, r.stderr) != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	r := runRoutes(t, f, "documents", "--status", "DONE")
	if !strings.Contains(r.stderr, "invalid value for --status") {
		t.Errorf("message should name the flag: %q", r.stderr)
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestDocMove(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"PATCH " + documentsPath + "/11/folder": {http.StatusOK, `{"id":11,"folderId":5}`},
		"PATCH " + documentsPath + "/12/folder": {http.StatusOK, `{"id":12,"folderId":null}`},
	})
	r := runRoutes(t, f, "doc", "move", "11", "--folder", "5")
	if r.code != ExitOK || r.stdout != "11\t5\n" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "doc", "move", "12", "--json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"project_document_id":12,"folder_id":null}` {
		t.Fatalf("root JSON: exit=%d stdout=%q", r.code, r.stdout)
	}
	if r := runRoutes(t, f, "doc", "move", "12"); r.stdout != "12\troot\n" {
		t.Errorf("root human output: %q", r.stdout)
	}
	want := []string{
		"PATCH " + documentsPath + `/11/folder {"folderId":5}`,
		"PATCH " + documentsPath + `/12/folder {"folderId":null}`,
		"PATCH " + documentsPath + `/12/folder {"folderId":null}`,
	}
	if s := f.seen(); strings.Join(s, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s", strings.Join(s, "\n"))
	}
}

func TestDocCategory(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"PATCH " + documentsPath + "/11/category": {http.StatusOK, `{"categoryKey":"cat_a","categoryName":"계약서"}`},
		"PATCH " + documentsPath + "/12/category": {http.StatusOK, `{"categoryKey":null,"categoryName":null}`},
	})
	r := runRoutes(t, f, "doc", "category", "11", "cat_a")
	if r.code != ExitOK || r.stdout != "cat_a\t계약서\n" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "doc", "category", "12", "--clear")
	if r.code != ExitOK || r.stdout != "" || r.stderr == "" {
		t.Fatalf("--clear should print only a notice, no stdout: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "doc", "category", "12", "--clear", "--json")
	if strings.TrimSpace(r.stdout) != `{"project_document_id":12,"category_key":null,"category_name":null}` {
		t.Errorf("JSON: %q", r.stdout)
	}
	if s := f.seen(); len(s) != 3 || s[0] != "PATCH "+documentsPath+`/11/category {"categoryKey":"cat_a"}` || s[1] != "PATCH "+documentsPath+`/12/category {"categoryKey":null}` {
		t.Errorf("requests: %v", s)
	}
}

func TestDocInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, nil)
	for _, args := range [][]string{
		{"doc", "move", "abc"},
		{"doc", "move", "0"},
		{"doc", "move", "11", "--folder", "-2"},
		{"doc", "category", "11"},
		{"doc", "category", "11", "cat_a", "--clear"},
		{"doc", "category", "0", "cat_a"},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if r.code != ExitUsage || errorCode(t, r.stderr) != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if r := runRoutes(t, f, "doc", "move", "abc"); !strings.Contains(r.stderr, "projectDocumentId is required (positive integer)") {
		t.Errorf("message: %q", r.stderr)
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}
