package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const foldersPath = "/api/v1/projects/P1/folders"

const twoFolders = `[{"id":5,"name":"계약","parentFolderId":null,"createdAt":"2026-01-01T00:00:00Z"},{"id":7,"name":"2025","parentFolderId":5,"createdAt":"2026-01-02T00:00:00Z"}]`

func TestFolderListTableAndJSON(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + foldersPath:          {http.StatusOK, twoFolders},
		"GET " + foldersPath + "/all": {http.StatusOK, twoFolders},
	})
	r := runRoutes(t, f, "folder", "list", "--parent", "5")
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if r.code != ExitOK || len(lines) != 3 || strings.Join(strings.Fields(lines[1]), " ") != "5 계약 -" || strings.Join(strings.Fields(lines[2]), " ") != "7 2025 5" {
		t.Fatalf("table: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "folder", "list", "--all", "--json")
	var got struct {
		Folders []folderOut `json:"folders"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || len(got.Folders) != 2 || got.Folders[0].ParentFolderID != nil || *got.Folders[1].ParentFolderID != 5 || got.Folders[1].CreatedAt != "2026-01-02T00:00:00Z" {
		t.Fatalf("JSON: %v %q", err, r.stdout)
	}
	if !strings.Contains(r.stdout, `"parent_folder_id":null`) {
		t.Errorf("snake_case fields: %q", r.stdout)
	}
	if s := f.seen(); strings.Join(s, "\n") != "GET "+foldersPath+"?parentFolderId=5\nGET "+foldersPath+"/all" {
		t.Errorf("requests: %v", s)
	}
}

func TestFolderCreateMoveAndPaths(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"POST " + foldersPath:                   {http.StatusCreated, `{"id":9,"name":"새 폴더","parentFolderId":5,"createdAt":"t"}`},
		"POST " + foldersPath + "/create-paths": {http.StatusCreated, `{"folderIdsByPath":{"a/b":21,"c":22}}`},
		"PATCH " + foldersPath + "/7/move":      {http.StatusOK, `{"id":7,"name":"2025","parentFolderId":null}`},
	})
	if r := runRoutes(t, f, "folder", "create", "새 폴더", "--parent", "5"); r.code != ExitOK || r.stdout != "9\n" {
		t.Fatalf("create: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runRoutes(t, f, "folder", "create-path", "/a/b/", "c"); r.code != ExitOK || r.stdout != "/a/b/\t21\nc\t22\n" {
		t.Fatalf("create-path should print in input order with raw input: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runRoutes(t, f, "folder", "create-path", "x/y"); r.stdout != "a/b\t21\nc\t22\n" {
		t.Errorf("missing key should print the whole map in key order: %q", r.stdout)
	}
	if r := runRoutes(t, f, "folder", "create-path", "c", "--json"); strings.TrimSpace(r.stdout) != `{"folder_ids_by_path":{"a/b":21,"c":22}}` {
		t.Errorf("create-path JSON: %q", r.stdout)
	}
	if r := runRoutes(t, f, "folder", "move", "7"); r.code != ExitOK || r.stdout != "7\troot\n" {
		t.Fatalf("move: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runRoutes(t, f, "folder", "move", "7", "--json"); !strings.Contains(r.stdout, `"id":7`) || !strings.Contains(r.stdout, `"parent_folder_id":null`) {
		t.Errorf("move JSON: %q", r.stdout)
	}
	writes := f.seenMethod("POST")
	if len(writes) != 4 || writes[0] != "POST "+foldersPath+` {"name":"새 폴더","parentFolderId":5}` || writes[1] != "POST "+foldersPath+`/create-paths {"paths":[["a","b"],["c"]]}` {
		t.Errorf("POST requests: %v", writes)
	}
	if m := f.seenMethod("PATCH"); len(m) != 2 || m[0] != "PATCH "+foldersPath+`/7/move {"parentFolderId":null}` {
		t.Errorf("PATCH requests: %v", m)
	}
}

func TestFolderInputErrorsSendNothing(t *testing.T) {
	f := newRouteFake(t, nil)
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = "p"
	}
	for _, args := range [][]string{
		{"folder", "list", "--all", "--parent", "0"},
		{"folder", "list", "--parent", "-1"},
		{"folder", "create", " "},
		{"folder", "create-path"},
		{"folder", "create-path", "a/../b"},
		{"folder", "create-path", strings.Repeat("d/", 21)},
		append([]string{"folder", "create-path"}, tooMany...),
		{"folder", "move", "x"},
		{"folder", "delete", "0"},
	} {
		r := runRoutes(t, f, append(args, "--json")...)
		if r.code != ExitUsage || errorCode(t, r.stderr) != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

// folder delete sends DELETE only for an empty folder (precheck in ops.DeleteEmptyFolder).
func TestFolderDelete(t *testing.T) {
	all := `[{"id":5,"name":"계약","parentFolderId":null},{"id":7,"name":"2025","parentFolderId":5},{"id":8,"name":"빈","parentFolderId":null}]`
	countPage := func(n string) string { return `{"items":[],"hasMore":false,"totalCount":` + n + `}` }
	cases := []struct {
		name, id, docs string
		exit           int
		code           string
	}{
		{"has subfolders", "5", "0", ExitConflict, "folder_not_empty"},
		{"has documents", "8", "3", ExitConflict, "folder_not_empty"},
		{"missing folder", "99", "0", ExitUsage, "folder_not_found"},
		{"empty folder", "8", "0", ExitOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRouteFake(t, map[string]stubResponse{
				"GET " + foldersPath + "/all":         {http.StatusOK, all},
				"GET " + documentsPath:                {http.StatusOK, countPage(tc.docs)},
				"DELETE " + foldersPath + "/" + tc.id: {http.StatusOK, `{}`},
			})
			r := runRoutes(t, f, "folder", "delete", tc.id, "--json")
			if r.code != tc.exit {
				t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
			}
			deletes := f.seenMethod("DELETE")
			if tc.exit != ExitOK {
				if errorCode(t, r.stderr) != tc.code || len(deletes) != 0 {
					t.Errorf("code=%q DELETE=%v stderr=%q", errorCode(t, r.stderr), deletes, r.stderr)
				}
				return
			}
			if strings.TrimSpace(r.stdout) != `{"folder_id":8,"deleted":true,"deleted_folders":1,"deleted_documents":0}` || len(deletes) != 1 {
				t.Errorf("stdout=%q DELETE=%v", r.stdout, deletes)
			}
		})
	}
	f := newRouteFake(t, map[string]stubResponse{"GET " + foldersPath + "/all": {http.StatusOK, all}})
	if r := runRoutes(t, f, "folder", "delete", "99"); !strings.Contains(r.stderr, "aidf folder list --all") {
		t.Errorf("missing folder notice: %q", r.stderr)
	}
}

// errorDetails is the whole error object of a --json failure output.
func errorDetails(t *testing.T, stderr string) Error {
	t.Helper()
	var got struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &got); err != nil {
		t.Fatalf("error JSON: %v %q", err, stderr)
	}
	return got.Error
}

// The 5 → 7 → 9 tree plus an unrelated 8. The document count route ignores the query, so each folder has 2.
const nestedFolders = `[{"id":5,"name":"계약","parentFolderId":null},{"id":7,"name":"2025","parentFolderId":5},{"id":9,"name":"1월","parentFolderId":7},{"id":8,"name":"다른","parentFolderId":null}]`

func nestedFolderFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + foldersPath + "/all":  {http.StatusOK, nestedFolders},
		"GET " + documentsPath:         {http.StatusOK, `{"items":[],"hasMore":false,"totalCount":2}`},
		"DELETE " + foldersPath + "/5": {http.StatusOK, `{"success":true}`},
	})
}

// Without --recursive, a non-empty folder reports the counts at every level and points to doc move, doc delete and --recursive.
func TestFolderDeleteNotEmptyHints(t *testing.T) {
	f := nestedFolderFake(t)
	r := runRoutes(t, f, "folder", "delete", "5", "--json")
	e := errorDetails(t, r.stderr)
	if r.code != ExitConflict || e.Code != "folder_not_empty" || len(f.seenMethod("DELETE")) != 0 {
		t.Fatalf("exit=%d stderr=%q DELETE=%v", r.code, r.stderr, f.seenMethod("DELETE"))
	}
	for _, want := range []string{"2 subfolders and 6 documents", "aidf doc move", "aidf doc delete --yes", "folder delete --recursive"} {
		if !strings.Contains(e.Message, want) {
			t.Errorf("message lacks %q: %q", want, e.Message)
		}
	}
	if e.Details == nil || *e.Details.Subfolders != 2 || *e.Details.Documents != 6 {
		t.Errorf("details: %+v", e.Details)
	}
}

// --recursive alone shows the counts to delete and the flags that confirm them, then stops with exit code 2. Sibling folder 8 is not counted.
func TestFolderDeleteRecursiveNeedsConfirmCounts(t *testing.T) {
	f := nestedFolderFake(t)
	r := runRoutes(t, f, "folder", "delete", "5", "--recursive", "--json")
	e := errorDetails(t, r.stderr)
	if r.code != ExitUsage || e.Code != "usage" || len(f.seenMethod("DELETE")) != 0 {
		t.Fatalf("exit=%d stderr=%q DELETE=%v", r.code, r.stderr, f.seenMethod("DELETE"))
	}
	for _, want := range []string{"2 subfolders and 6 documents", "--recursive --confirm-subfolders 2 --confirm-documents 6", "aidf jobs pause"} {
		if !strings.Contains(e.Message, want) {
			t.Errorf("message lacks %q: %q", want, e.Message)
		}
	}
	if e.Details == nil || *e.Details.Subfolders != 2 || *e.Details.Documents != 6 {
		t.Errorf("details: %+v", e.Details)
	}
	var counted []string
	for _, s := range f.seenMethod("GET") {
		if strings.HasPrefix(s, "GET "+documentsPath) {
			counted = append(counted, s)
		}
	}
	if len(counted) != 3 || strings.Contains(strings.Join(counted, " "), "folderId=8") {
		t.Errorf("only folders 5, 7 and 9 should be counted: %v", counted)
	}
}

// When the confirmed counts match the current ones, one DELETE removes it and --json carries the deleted folder and document counts.
func TestFolderDeleteRecursiveConfirmed(t *testing.T) {
	f := nestedFolderFake(t)
	confirm := []string{"--recursive", "--confirm-subfolders", "2", "--confirm-documents", "6"}
	r := runRoutes(t, f, append([]string{"folder", "delete", "5", "--json"}, confirm...)...)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"folder_id":5,"deleted":true,"deleted_folders":3,"deleted_documents":6}` {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if d := f.seenMethod("DELETE"); len(d) != 1 || d[0] != "DELETE "+foldersPath+"/5" {
		t.Errorf("DELETE: %v", d)
	}
	r = runRoutes(t, f, append([]string{"folder", "delete", "5"}, confirm...)...)
	if r.code != ExitOK || r.stdout != "5\n" || !strings.Contains(r.stderr, "2 subfolders and 6 documents") || !strings.Contains(r.stderr, "aidf jobs pause") {
		t.Errorf("human output: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := runRoutes(t, f, append([]string{"folder", "delete", "99", "--json"}, confirm...)...); r.code != ExitUsage || errorCode(t, r.stderr) != "folder_not_found" {
		t.Errorf("nonexistent folder: exit=%d stderr=%q", r.code, r.stderr)
	}
}

// If the folder changed after confirmation and the counts differ, nothing is deleted and confirm_count_mismatch reports the current counts.
func TestFolderDeleteRecursiveRefusesChangedCounts(t *testing.T) {
	f := nestedFolderFake(t)
	for _, counts := range [][2]string{{"2", "5"}, {"1", "6"}} {
		r := runRoutes(t, f, "folder", "delete", "5", "--recursive", "--confirm-subfolders", counts[0], "--confirm-documents", counts[1], "--json")
		e := errorDetails(t, r.stderr)
		if r.code != ExitUsage || e.Code != "confirm_count_mismatch" {
			t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
		}
		if e.Details == nil || *e.Details.Subfolders != 2 || *e.Details.Documents != 6 ||
			!strings.Contains(e.Message, "--confirm-subfolders 2 --confirm-documents 6") {
			t.Errorf("details=%+v message=%q", e.Details, e.Message)
		}
	}
	if d := f.seenMethod("DELETE"); len(d) != 0 {
		t.Errorf("DELETE despite different counts: %v", d)
	}
}

// The confirm flags must come with --recursive, both of them, and be 0 or more. Bad input is rejected before calling the server.
func TestFolderDeleteConfirmFlagChecks(t *testing.T) {
	f := nestedFolderFake(t)
	for _, args := range [][]string{
		{"--confirm-subfolders", "2", "--confirm-documents", "6"},
		{"--recursive", "--confirm-subfolders", "2"},
		{"--recursive", "--confirm-subfolders", "-1", "--confirm-documents", "6"},
		{"--recursive", "--yes"},
	} {
		r := runRoutes(t, f, append([]string{"folder", "delete", "5", "--json"}, args...)...)
		if r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if len(f.seenMethod("GET")) != 0 || len(f.seenMethod("DELETE")) != 0 {
		t.Errorf("called the server despite an input error: GET=%v DELETE=%v", f.seenMethod("GET"), f.seenMethod("DELETE"))
	}
}
