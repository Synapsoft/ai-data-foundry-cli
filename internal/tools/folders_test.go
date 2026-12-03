package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// opsFake builds a fake server for operational tool tests (one project, auto-selected).
func opsFake(t *testing.T, routes map[string]opsRoute) (*fakeAIDF, *api.Client, *config.Config) {
	t.Helper()
	f := &fakeAIDF{
		projectsJSON: `[{"id":"Abc123","name":"법제처"}]`,
		ops:          routes,
	}
	return f, f.start(t), fastCfg(t.TempDir(), 2*time.Second)
}

func TestListFoldersToolRootLevel(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/projects/Abc123/folders"): {body: `[{"id":10,"name":"자치법규","parentFolderId":null}]`},
	})

	_, out, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	if len(out.Folders) != 1 || out.Folders[0].Name != "자치법규" {
		t.Fatalf("folder list mismatch: %+v", out.Folders)
	}
	if out.Count != 1 || out.Truncated {
		t.Errorf("count mismatch: count=%d truncated=%v", out.Count, out.Truncated)
	}
	if c := f.seen(route("GET", "/api/v1/projects/Abc123/folders")); c == nil || c.query != "" {
		t.Errorf("a root listing must be called without a query: %+v", c)
	}
}

func TestListFoldersToolAllFlag(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/projects/Abc123/folders/all"): {body: `[{"id":1,"name":"a","parentFolderId":null}]`},
	})

	_, out, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{All: true})
	if err != nil {
		t.Fatalf("list_folders(all): %v", err)
	}
	if out.Count != 1 {
		t.Errorf("full listing result mismatch: %+v", out)
	}
}

// Output items never exceed 100. When cut, count keeps the full total.
func TestListFoldersToolCapsAt100(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 150; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":`)
		b.WriteString(itoa(i + 1))
		b.WriteString(`,"name":"f","parentFolderId":null}`)
	}
	b.WriteString("]")

	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/projects/Abc123/folders/all"): {body: b.String()},
	})

	_, out, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{All: true})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	if len(out.Folders) != maxToolItems {
		t.Errorf("output items must be cut to %d: %d", maxToolItems, len(out.Folders))
	}
	if out.Count != 150 || !out.Truncated {
		t.Errorf("total count / truncated mismatch: count=%d truncated=%v", out.Count, out.Truncated)
	}
	// A cut result must carry a next-step hint: AIDF folder routes have no paging, so
	// mistaking a cut list for the whole list creates a duplicate tree of same-name folders.
	if !strings.Contains(out.Message, "parent_folder_id") {
		t.Errorf("cut result has no follow-up listing hint: %q", out.Message)
	}
	if !strings.Contains(out.Message, "Do not conclude") {
		t.Errorf("cut result lacks the 'do not conclude it does not exist' warning: %q", out.Message)
	}
}

// An uncut result carries no hint (no needless warning to cloud judgment).
func TestListFoldersToolNoMessageWhenNotTruncated(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/projects/Abc123/folders"): {body: `[{"id":10,"name":"자치법규","parentFolderId":null}]`},
	})

	_, out, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	if out.Message != "" {
		t.Errorf("hint present although nothing was cut: %q", out.Message)
	}
}

func TestCreateFolderTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/folders"): {status: 201, body: `{"id":33,"name":"별표","parentFolderId":10}`},
	})

	_, out, err := createFolderHandler(client, cfg)(context.Background(), nil, CreateFolderInput{Name: "별표", ParentFolderID: 10})
	if err != nil {
		t.Fatalf("create_folder: %v", err)
	}
	if out.Folder.ID != 33 {
		t.Errorf("response mismatch: %+v", out.Folder)
	}
	c := f.seen(route("POST", "/api/v1/projects/Abc123/folders"))
	if c == nil || !strings.Contains(c.body, `"parentFolderId":10`) {
		t.Errorf("body mismatch: %+v", c)
	}
}

func TestCreateFolderToolRequiresName(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	if _, _, err := createFolderHandler(client, cfg)(context.Background(), nil, CreateFolderInput{}); err == nil {
		t.Fatal("expected an error for a missing name, got nil")
	}
}

// create_folder_path calls the create-paths route with the exact body.
func TestCreateFolderPathToolSplitsPath(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/folders/create-paths"): {status: 201, body: `{"folderIdsByPath":{"자치법규/연혁/별표":77}}`},
	})

	_, out, err := createFolderPathHandler(client, cfg)(context.Background(), nil, CreateFolderPathInput{
		Paths: []string{"/자치법규/연혁/별표"},
	})
	if err != nil {
		t.Fatalf("create_folder_path: %v", err)
	}
	c := f.seen(route("POST", "/api/v1/projects/Abc123/folders/create-paths"))
	if c == nil {
		t.Fatal("the create-paths route was not called")
	}
	var sent struct {
		Paths [][]string `json:"paths"`
	}
	if err := json.Unmarshal([]byte(c.body), &sent); err != nil {
		t.Fatalf("parse body: %v (%s)", err, c.body)
	}
	if len(sent.Paths) != 1 || len(sent.Paths[0]) != 3 ||
		sent.Paths[0][0] != "자치법규" || sent.Paths[0][1] != "연혁" || sent.Paths[0][2] != "별표" {
		t.Errorf("path split mismatch: %s", c.body)
	}
	if out.FolderIDsByPath["자치법규/연혁/별표"] != 77 {
		t.Errorf("response mismatch: %+v", out.FolderIDsByPath)
	}
}

func TestCreateFolderPathToolRejectsBadPaths(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	h := createFolderPathHandler(client, cfg)
	cases := map[string][]string{
		"empty list":     {},
		"empty path":     {"/"},
		"empty segment":  {"a//b"},
		"parent ref":     {"a/../b"},
		"blank segment":  {"a/   /b"},
		"too deep":       {strings.Repeat("d/", ops.MaxFolderPathDepth+1)},
		"too many paths": makePaths(maxToolItems + 1),
	}
	for name, paths := range cases {
		if _, _, err := h(context.Background(), nil, CreateFolderPathInput{Paths: paths}); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

func TestMoveFolderToolToRoot(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("PATCH", "/api/v1/projects/Abc123/folders/33/move"): {body: `{"id":33,"name":"별표","parentFolderId":null}`},
	})

	if _, _, err := moveFolderHandler(client, cfg)(context.Background(), nil, MoveFolderInput{FolderID: 33}); err != nil {
		t.Fatalf("move_folder: %v", err)
	}
	c := f.seen(route("PATCH", "/api/v1/projects/Abc123/folders/33/move"))
	if c == nil || !strings.Contains(c.body, `"parentFolderId":null`) {
		t.Errorf("move-to-root body mismatch: %+v", c)
	}
}

func TestMoveFolderToolRequiresFolderID(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	if _, _, err := moveFolderHandler(client, cfg)(context.Background(), nil, MoveFolderInput{}); err == nil {
		t.Fatal("expected an error for a missing folder_id, got nil")
	}
}

// delete_folder pre-check route keys. The document count route is registered with its exact query,
// so a regression that counts documents for the wrong folder id surfaces as a 404 (= delete aborted).
const (
	foldersAllRoute   = "GET /api/v1/projects/Abc123/folders/all"
	documentsPathOnly = "GET /api/v1/projects/Abc123/documents"
	docsCount33Query  = "folderId=33&limit=1"
	deleteFolder33    = "DELETE /api/v1/projects/Abc123/folders/33"
)

// docsCountRoute33 is the route key for folder 33's document count (exact query match).
func docsCountRoute33() string {
	return routeQ("GET", "/api/v1/projects/Abc123/documents", docsCount33Query)
}

// Only empty folders are deleted: DELETE is called only after confirming the folder exists, has 0 subfolders and 0 documents.
func TestDeleteFolderToolEmptyFolder(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		// 33 must be in the full folder list to be an "existing empty folder". 41 is an unrelated sibling.
		foldersAllRoute:    {body: `[{"id":33,"name":"별표","parentFolderId":null},{"id":41,"name":"다른","parentFolderId":null}]`},
		docsCountRoute33(): {body: `{"items":[],"nextCursor":null,"hasMore":false,"totalCount":0}`},
		deleteFolder33:     {body: `{"success":true}`},
	})

	_, out, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err != nil {
		t.Fatalf("delete_folder: %v", err)
	}
	if !out.Deleted {
		t.Errorf("delete result mismatch: %+v", out)
	}
	if f.seen(deleteFolder33) == nil {
		t.Error("DELETE was not called")
	}
	// The pre-check and the delete must target the same folder to be safe; pin folderId in the document count query.
	if c := f.seen(documentsPathOnly); c == nil || c.query != docsCount33Query {
		t.Errorf("document count pre-check did not target folder 33: %+v", c)
	}
	// The existence and subfolder checks take one folders/all call (no extra round trips).
	if c := f.seen(foldersAllRoute); c == nil || c.query != "" {
		t.Errorf("the full folder list must be called without a query: %+v", c)
	}
}

// A folder that is not in the project is not deleted.
// ⚠️ This fixture responds the same as an 'empty folder' (no subfolders + totalCount 0). A pre-check that only
// looks at counts without proof of existence would pass for a mistyped id and report a false success, so it must be stopped here.
func TestDeleteFolderToolRefusesUnknownFolder(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		foldersAllRoute: {body: `[{"id":41,"name":"다른","parentFolderId":null}]`},
		// The two below are deliberately successful so a "counts only" regression would go all the way to delete.
		docsCountRoute33(): {body: `{"items":[],"nextCursor":null,"hasMore":false,"totalCount":0}`},
		deleteFolder33:     {body: `{"success":true}`},
	})

	_, out, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err == nil {
		t.Fatalf("expected an error deleting a missing folder, got nil (out=%+v)", out)
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error does not report 'not found': %v", err)
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called for a folder that does not exist (recursive soft-delete risk)")
	}
}

// If listing folders fails, fail safe: never delete without knowing existence and subfolders.
func TestDeleteFolderToolStopsWhenListingFails(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		foldersAllRoute: {status: 500, body: `boom`},
		deleteFolder33:  {body: `{"success":true}`},
	})

	_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err == nil {
		t.Fatal("expected an error when listing folders fails, got nil")
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called although the pre-check could not run")
	}
}

// A folder that still has documents is not deleted: AIDF's recursive delete also removes documents, so it is blocked.
func TestDeleteFolderToolRefusesNonEmptyDocuments(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		foldersAllRoute:    {body: `[{"id":33,"name":"별표","parentFolderId":null}]`},
		docsCountRoute33(): {body: `{"items":[],"nextCursor":null,"hasMore":false,"totalCount":5}`},
		deleteFolder33:     {body: `{"success":true}`},
	})

	_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err == nil {
		t.Fatal("expected an error deleting a folder with documents, got nil")
	}
	if !strings.Contains(err.Error(), "5") {
		t.Errorf("error lacks the remaining count: %v", err)
	}
	if c := f.seen(documentsPathOnly); c == nil || c.query != docsCount33Query {
		t.Errorf("document count pre-check did not target folder 33: %+v", c)
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called although the pre-check failed (document deletion risk)")
	}
}

// A folder with subfolders is not deleted. Subfolders are counted at every level by following parentFolderId from folders/all.
func TestDeleteFolderToolRefusesChildFolders(t *testing.T) {
	routes := nestedFolderRoutes(0)
	routes[deleteFolder33] = opsRoute{body: `{"success":true}`}
	f, client, cfg := opsFake(t, routes)

	_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err == nil {
		t.Fatal("expected an error deleting a folder with subfolders, got nil")
	}
	// The grandchild (42) is counted too, so there are 2 subfolders. The sibling (50) is not counted.
	if !strings.Contains(err.Error(), "2 subfolders and 0 documents") || !strings.Contains(err.Error(), "recursive=true") {
		t.Errorf("error lacks the subfolder count or the recursive-delete hint: %v", err)
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called although the pre-check failed")
	}
}

// When AIDF answers the delete with 4xx/5xx, that status's message is passed on as the tool error.
func TestDeleteFolderToolPropagatesAPIError(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		foldersAllRoute:    {body: `[{"id":33,"name":"별표","parentFolderId":null}]`},
		docsCountRoute33(): {body: `{"items":[],"nextCursor":null,"hasMore":false,"totalCount":0}`},
		deleteFolder33:     {status: 409, body: `{"message":"폴더가 비어 있지 않습니다"}`},
	})

	_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33})
	if err == nil {
		t.Fatal("expected an error on 409, got nil")
	}
}

// nestedFolderRoutes sets up the 33 → 41 → 42 tree plus an unrelated sibling 50, with docsEach documents in each tree folder.
// The document count routes pin the query, so counting sibling 50 shows up as a 404.
func nestedFolderRoutes(docsEach int) map[string]opsRoute {
	page := fmt.Sprintf(`{"items":[],"nextCursor":null,"hasMore":false,"totalCount":%d}`, docsEach)
	routes := map[string]opsRoute{
		foldersAllRoute: {body: `[{"id":33,"name":"별표","parentFolderId":null},{"id":41,"name":"하위","parentFolderId":33},{"id":42,"name":"손자","parentFolderId":41},{"id":50,"name":"형제","parentFolderId":null}]`},
	}
	for _, id := range []int{33, 41, 42} {
		routes[routeQ("GET", "/api/v1/projects/Abc123/documents", fmt.Sprintf("folderId=%d&limit=1", id))] = opsRoute{body: page}
	}
	return routes
}

// confirmed is a recursive input carrying the counts the user confirmed.
func confirmed(subfolders int, documents int64) DeleteFolderInput {
	return DeleteFolderInput{FolderID: 33, Recursive: true, ConfirmSubfolders: &subfolders, ConfirmDocuments: &documents}
}

// recursive without confirmed counts only reports the counts and deletes nothing.
func TestDeleteFolderToolRecursiveNeedsConfirm(t *testing.T) {
	routes := nestedFolderRoutes(2)
	routes[deleteFolder33] = opsRoute{body: `{"success":true}`}
	f, client, cfg := opsFake(t, routes)

	_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, DeleteFolderInput{FolderID: 33, Recursive: true})
	if err == nil {
		t.Fatal("expected an error for a recursive delete without confirm, got nil")
	}
	for _, want := range []string{"nothing was deleted", "2 subfolders and 6 documents", "confirm_subfolders=2, confirm_documents=6", "not stopped"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called without confirm")
	}
}

// When the confirmed counts match the current ones, one DELETE removes the folder even with subfolders and documents, and the counts are returned.
func TestDeleteFolderToolRecursiveConfirmed(t *testing.T) {
	routes := nestedFolderRoutes(2)
	routes[deleteFolder33] = opsRoute{body: `{"success":true}`}
	f, client, cfg := opsFake(t, routes)

	_, out, err := deleteFolderHandler(client, cfg)(context.Background(), nil, confirmed(2, 6))
	if err != nil {
		t.Fatalf("delete_folder recursive: %v", err)
	}
	if !out.Deleted || out.DeletedFolders != 3 || out.DeletedDocuments != 6 || !strings.Contains(out.Message, "not stopped") {
		t.Errorf("unexpected result: %+v", out)
	}
	if f.seen(deleteFolder33) == nil {
		t.Error("DELETE was not called")
	}
}

// A nonexistent folder is not deleted, even with recursive+confirm.
func TestDeleteFolderToolRecursiveRefusesUnknownFolder(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		foldersAllRoute: {body: `[{"id":41,"name":"다른","parentFolderId":null}]`},
		deleteFolder33:  {body: `{"success":true}`},
	})
	if _, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, confirmed(0, 0)); err == nil {
		t.Fatal("expected an error for a recursive delete of a nonexistent folder, got nil")
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called for a nonexistent folder")
	}
}

// If the documents in a subfolder cannot be counted, nothing is deleted even with recursive+confirm (no report without counts).
func TestDeleteFolderToolRecursiveStopsWhenCountFails(t *testing.T) {
	routes := nestedFolderRoutes(1)
	delete(routes, routeQ("GET", "/api/v1/projects/Abc123/documents", "folderId=42&limit=1"))
	routes[deleteFolder33] = opsRoute{body: `{"success":true}`}
	f, client, cfg := opsFake(t, routes)
	if _, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, confirmed(0, 0)); err == nil {
		t.Fatal("expected an error when the document count lookup fails, got nil")
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called although the document count is unknown")
	}
}

// If the folder changed after confirmation and the counts differ, nothing is deleted and the caller is told to confirm the new counts.
func TestDeleteFolderToolRecursiveRefusesChangedCounts(t *testing.T) {
	routes := nestedFolderRoutes(2)
	routes[deleteFolder33] = opsRoute{body: `{"success":true}`}
	f, client, cfg := opsFake(t, routes)

	for _, in := range []DeleteFolderInput{confirmed(2, 5), confirmed(1, 6)} {
		_, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, in)
		if err == nil {
			t.Fatalf("expected an error for a recursive delete with different counts, got nil: %+v", in)
		}
		for _, want := range []string{"nothing was deleted", "2 subfolders and 6 documents", "confirm_subfolders=2, confirm_documents=6"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error lacks %q: %v", want, err)
			}
		}
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called although the counts differ from the confirmed ones")
	}
}

// The confirm counts must come with recursive, and both must be given. Bad input is rejected before calling the server.
func TestDeleteFolderToolConfirmCountsInputChecks(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{})
	two := 2
	cases := []DeleteFolderInput{
		{FolderID: 33, ConfirmSubfolders: &two, ConfirmDocuments: new(int64)},
		{FolderID: 33, Recursive: true, ConfirmSubfolders: &two},
		confirmed(-1, 0),
	}
	for _, in := range cases {
		if _, _, err := deleteFolderHandler(client, cfg)(context.Background(), nil, in); err == nil {
			t.Errorf("expected an input error, got nil: %+v", in)
		}
	}
	if f.seen(deleteFolder33) != nil {
		t.Error("DELETE was called despite an input error")
	}
}

func TestMoveDocumentTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("PATCH", "/api/v1/projects/Abc123/documents/501/folder"): {body: `{"id":501,"folderId":12}`},
	})

	_, out, err := moveDocumentHandler(client, cfg)(context.Background(), nil, MoveDocumentInput{ProjectDocumentID: 501, FolderID: 12})
	if err != nil {
		t.Fatalf("move_document: %v", err)
	}
	if out.FolderID == nil || *out.FolderID != 12 {
		t.Errorf("response mismatch: %+v", out)
	}
	if f.seen(route("PATCH", "/api/v1/projects/Abc123/documents/501/folder")) == nil {
		t.Error("the move route was not called")
	}
}

func TestMoveDocumentToolRequiresID(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	if _, _, err := moveDocumentHandler(client, cfg)(context.Background(), nil, MoveDocumentInput{}); err == nil {
		t.Fatal("expected an error for a missing project_document_id, got nil")
	}
}

func TestSetDocumentCategoryToolClears(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("PATCH", "/api/v1/projects/Abc123/documents/501/category"): {body: `{"categoryKey":null,"categoryName":null}`},
	})

	_, out, err := setDocumentCategoryHandler(client, cfg)(context.Background(), nil, SetDocumentCategoryInput{ProjectDocumentID: 501})
	if err != nil {
		t.Fatalf("set_document_category: %v", err)
	}
	if out.CategoryKey != nil {
		t.Errorf("category removal result mismatch: %+v", out)
	}
	c := f.seen(route("PATCH", "/api/v1/projects/Abc123/documents/501/category"))
	if c == nil || !strings.Contains(c.body, `"categoryKey":null`) {
		t.Errorf("body mismatch: %+v", c)
	}
}

func TestSetDocumentCategoryToolAssigns(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("PATCH", "/api/v1/projects/Abc123/documents/501/category"): {body: `{"categoryKey":"cat_a1","categoryName":"계약서"}`},
	})

	_, out, err := setDocumentCategoryHandler(client, cfg)(context.Background(), nil, SetDocumentCategoryInput{ProjectDocumentID: 501, CategoryKey: "cat_a1"})
	if err != nil {
		t.Fatalf("set_document_category: %v", err)
	}
	if out.CategoryKey == nil || *out.CategoryKey != "cat_a1" {
		t.Errorf("response mismatch: %+v", out)
	}
	c := f.seen(route("PATCH", "/api/v1/projects/Abc123/documents/501/category"))
	if c == nil || !strings.Contains(c.body, `"categoryKey":"cat_a1"`) {
		t.Errorf("body mismatch: %+v", c)
	}
}

// When AIDF returns 403, the error text does not contain the API key string.
func TestOpsToolsForbiddenHidesAPIKey(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", "/api/v1/projects/Abc123/folders"): {status: 403, body: `forbidden`},
	})

	_, _, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{})
	if err == nil {
		t.Fatal("expected an error on 403, got nil")
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Errorf("the error message exposed the API key: %v", err)
	}
}

// An invalid project_id is rejected before URL interpolation (prevents path escape).
func TestOpsToolsRejectUnsafeProjectID(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	if _, _, err := listFoldersHandler(client, cfg)(context.Background(), nil, ListFoldersInput{ProjectID: "../../etc"}); err == nil {
		t.Fatal("expected an error for an invalid project_id, got nil")
	}
}

// itoa converts integers for test fixtures.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// makePaths builds n distinct single-segment paths.
func makePaths(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "p" + itoa(i)
	}
	return out
}
