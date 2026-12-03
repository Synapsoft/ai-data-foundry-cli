package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// capture is a test helper that records the request method, path, query and body at once.
type capture struct {
	method string
	path   string
	query  string
	body   string
}

// jsonServer starts a stub server that returns fixed JSON and records the request in capture.
func jsonServer(t *testing.T, got *capture, status int, respJSON string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.query, got.body = r.Method, r.URL.Path, r.URL.RawQuery, string(b)
		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(respJSON))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "k", 5*time.Second, false)
}

func int64p(v int64) *int64 { return &v }

func TestListFoldersRootAndChild(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":10,"name":"자치법규","parentFolderId":null,"createdAt":"2026-09-01T00:00:00.000Z"}]`)

	folders, err := c.ListFolders(context.Background(), "Abc123", nil)
	if err != nil {
		t.Fatalf("ListFolders(root): %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/folders" {
		t.Errorf("root query path mismatch: %q", got.path)
	}
	if got.query != "" {
		t.Errorf("root query must not send parentFolderId: %q", got.query)
	}
	if len(folders) != 1 || folders[0].ID != 10 || folders[0].Name != "자치법규" {
		t.Fatalf("response parse mismatch: %+v", folders)
	}
	if folders[0].ParentFolderID != nil {
		t.Errorf("parentFolderId of a root folder must be nil: %v", *folders[0].ParentFolderID)
	}

	if _, err := c.ListFolders(context.Background(), "Abc123", int64p(10)); err != nil {
		t.Fatalf("ListFolders(child): %v", err)
	}
	if got.query != "parentFolderId=10" {
		t.Errorf("child query mismatch: %q", got.query)
	}
}

func TestListAllFolders(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":1,"name":"a","parentFolderId":null},{"id":2,"name":"b","parentFolderId":1}]`)

	folders, err := c.ListAllFolders(context.Background(), "Abc123")
	if err != nil {
		t.Fatalf("ListAllFolders: %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/folders/all" {
		t.Errorf("path mismatch: %q", got.path)
	}
	if len(folders) != 2 || folders[1].ParentFolderID == nil || *folders[1].ParentFolderID != 1 {
		t.Fatalf("response parse mismatch: %+v", folders)
	}
}

// A 200 {dataAccessDenied:true} from a soft-gate route is an explicit permission error, not an empty list (R21, KTD4).
func TestListFoldersDataAccessDeniedBecomesError(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"dataAccessDenied":true,"message":"권한 없음"}`)

	_, err := c.ListFolders(context.Background(), "Abc123", nil)
	if err == nil {
		t.Fatal("expected an error for a dataAccessDenied 200 response, got nil")
	}
	if !IsPermissionDenied(err) {
		t.Errorf("not classified as a permission error: %v", err)
	}
}

func TestCreateFolder(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"id":33,"name":"별표","parentFolderId":10,"createdAt":"2026-09-01T00:00:00.000Z"}`)

	f, err := c.CreateFolder(context.Background(), "Abc123", "별표", int64p(10))
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/Abc123/folders" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v (%s)", err, got.body)
	}
	if sent["name"] != "별표" || sent["parentFolderId"] != float64(10) {
		t.Errorf("body mismatch: %s", got.body)
	}
	if f.ID != 33 {
		t.Errorf("response parse mismatch: %+v", f)
	}
}

// Creating at the root does not send parentFolderId (optional in the AIDF DTO; null may fail validation).
func TestCreateFolderAtRootOmitsParent(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"id":1,"name":"루트폴더","parentFolderId":null}`)

	if _, err := c.CreateFolder(context.Background(), "Abc123", "루트폴더", nil); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(got.body), &sent)
	if _, ok := sent["parentFolderId"]; ok {
		t.Errorf("root creation must not have a parentFolderId key: %s", got.body)
	}
}

// create_folder_path calls the create-paths route with the exact body (U8 test scenario).
func TestCreateFolderPathsSendsExactBody(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"folderIdsByPath":{"자치법규/연혁/별표":77}}`)

	ids, err := c.CreateFolderPaths(context.Background(), "Abc123", [][]string{{"자치법규", "연혁", "별표"}}, nil)
	if err != nil {
		t.Fatalf("CreateFolderPaths: %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/folders/create-paths" {
		t.Errorf("path mismatch: %q", got.path)
	}
	var sent struct {
		Paths          [][]string `json:"paths"`
		ParentFolderID *int64     `json:"parentFolderId"`
	}
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v (%s)", err, got.body)
	}
	if len(sent.Paths) != 1 || len(sent.Paths[0]) != 3 || sent.Paths[0][2] != "별표" {
		t.Errorf("paths body mismatch: %s", got.body)
	}
	if sent.ParentFolderID != nil {
		t.Errorf("parentFolderId must be null/absent when not given: %s", got.body)
	}
	if ids["자치법규/연혁/별표"] != 77 {
		t.Errorf("folderIdsByPath parse mismatch: %+v", ids)
	}
}

func TestMoveFolder(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":33,"name":"별표","parentFolderId":null}`)

	if _, err := c.MoveFolder(context.Background(), "Abc123", 33, nil); err != nil {
		t.Fatalf("MoveFolder: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/Abc123/folders/33/move" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	// Moving to the root must send parentFolderId:null explicitly (omitting it is indistinguishable from "no change").
	var sent map[string]any
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v", err)
	}
	v, ok := sent["parentFolderId"]
	if !ok || v != nil {
		t.Errorf("root move body must be parentFolderId:null: %s", got.body)
	}
}

func TestDeleteFolder(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"success":true}`)

	if err := c.DeleteFolder(context.Background(), "Abc123", 33); err != nil {
		t.Fatalf("DeleteFolder: %v", err)
	}
	if got.method != http.MethodDelete || got.path != "/api/v1/projects/Abc123/folders/33" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
}

func TestCountFolderDocuments(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[],"nextCursor":null,"hasMore":false,"totalCount":12}`)

	n, err := c.CountFolderDocuments(context.Background(), "Abc123", 33)
	if err != nil {
		t.Fatalf("CountFolderDocuments: %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/documents" {
		t.Errorf("path mismatch: %q", got.path)
	}
	// The limit key makes it fall to the page response (with totalCount).
	if got.query != "folderId=33&limit=1" {
		t.Errorf("query mismatch: %q", got.query)
	}
	if n != 12 {
		t.Errorf("totalCount parse mismatch: %d", n)
	}
}

// Mistaking a response without totalCount for 0 (empty folder) would let a document-deleting delete pass — it must be an error.
func TestCountFolderDocumentsMissingTotalIsError(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[],"nextCursor":null,"hasMore":false}`)

	if _, err := c.CountFolderDocuments(context.Background(), "Abc123", 33); err == nil {
		t.Fatal("expected an error for a response missing totalCount, got nil")
	}
}

func TestCountFolderDocumentsDataAccessDenied(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"dataAccessDenied":true}`)

	_, err := c.CountFolderDocuments(context.Background(), "Abc123", 33)
	if !IsPermissionDenied(err) {
		t.Fatalf("expected a permission error, got: %v", err)
	}
}

func TestMoveDocument(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"id":501,"folderId":12}`)

	res, err := c.MoveDocument(context.Background(), "Abc123", 501, int64p(12))
	if err != nil {
		t.Fatalf("MoveDocument: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/Abc123/documents/501/folder" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	if res.ID != 501 || res.FolderID == nil || *res.FolderID != 12 {
		t.Errorf("response parse mismatch: %+v", res)
	}
}

func TestSetDocumentCategoryClearsWithNull(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"categoryName":null,"categoryKey":null,"categoryDeleted":false}`)

	res, err := c.SetDocumentCategory(context.Background(), "Abc123", 501, nil)
	if err != nil {
		t.Fatalf("SetDocumentCategory: %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/documents/501/category" {
		t.Errorf("path mismatch: %q", got.path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v", err)
	}
	v, ok := sent["categoryKey"]
	if !ok || v != nil {
		t.Errorf("removing the category must send categoryKey:null: %s", got.body)
	}
	if res.CategoryKey != nil {
		t.Errorf("response parse mismatch: %+v", res)
	}
}

func TestSetDocumentCategoryAssigns(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"categoryName":"계약서","categoryKey":"cat_a1","categoryDeleted":false}`)

	key := "cat_a1"
	res, err := c.SetDocumentCategory(context.Background(), "Abc123", 501, &key)
	if err != nil {
		t.Fatalf("SetDocumentCategory: %v", err)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(got.body), &sent)
	if sent["categoryKey"] != "cat_a1" {
		t.Errorf("body mismatch: %s", got.body)
	}
	if res.CategoryKey == nil || *res.CategoryKey != "cat_a1" || res.CategoryName == nil {
		t.Errorf("response parse mismatch: %+v", res)
	}
}

// Non-2xx goes through the existing classifyHTTPError and the message must not contain the API key (R21).
func TestFolderRoutesErrorMaskApiKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	c := New(srv.URL, "super-secret-key", 5*time.Second, false)

	_, err := c.CreateFolder(context.Background(), "Abc123", "x", nil)
	if err == nil {
		t.Fatal("expected an error for 403, got nil")
	}
	if strings.Contains(err.Error(), "super-secret-key") {
		t.Errorf("the API key was exposed in the error message: %v", err)
	}
	if !IsPermissionDenied(err) {
		t.Errorf("403 must be classified as a permission error: %v", err)
	}
}
