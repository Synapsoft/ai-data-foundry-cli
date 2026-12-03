package api

import (
	"context"
	"net/http"
	"testing"
)

func TestFolderTreeAndRename(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"root":{"documentCount":5,"directDocumentCount":1,"statusCounts":{}},"folders":[{"id":1,"name":"a","parentFolderId":null,"depth":1,"documentCount":4,"directDocumentCount":2,"statusCounts":{},"children":[{"id":2,"name":"b","parentFolderId":1,"depth":2,"documentCount":2,"directDocumentCount":2,"statusCounts":{},"children":[]}]}]}`)
	tr, err := c.GetFolderTree(context.Background(), "P1", 2)
	if err != nil || got.path != "/api/v1/projects/P1/folders/tree" || got.query != "depth=2" || tr.Root.DocumentCount != 5 || tr.Folders[0].Children[0].ID != 2 {
		t.Errorf("tree: %s?%s %+v %v", got.path, got.query, tr, err)
	}
	if _, err := c.GetFolderTree(context.Background(), "P1", 0); err != nil || got.query != "" {
		t.Errorf("depth 0 sends no query: %q %v", got.query, err)
	}
	c = jsonServer(t, &got, 0, `{"id":3,"name":"새","parentFolderId":null,"createdAt":"c"}`)
	f, err := c.RenameFolder(context.Background(), "P1", 3, "새")
	if err != nil || got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/folders/3" || got.body != `{"name":"새"}` || f.Name != "새" || len(f.Raw) == 0 {
		t.Errorf("rename: %s %s %s %+v %v", got.method, got.path, got.body, f, err)
	}
}

func TestFolderVisibilityRoutes(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"folderId":1,"parentFolderId":null,"name":"a","configuredScope":null,"effectiveScope":"all","inherited":false,"grantCount":0,"grantedUserIds":[]}]`)
	ov, err := c.GetFolderAccessOverview(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/folders/access-overview" || ov.Items[0].EffectiveScope != "all" {
		t.Errorf("overview: %s %+v %v", got.path, ov, err)
	}
	c = jsonServer(t, &got, 0, `{"scope":"member","sourceFolderId":1,"sourceFolderName":"a","grantedUserIds":["u1"]}`)
	iv, err := c.GetInheritedVisibility(context.Background(), "P1", 2)
	if err != nil || got.path != "/api/v1/projects/P1/folders/2/inherited-visibility" || iv.GrantedUserIDs[0] != "u1" {
		t.Errorf("inherited: %s %+v %v", got.path, iv, err)
	}
	c = jsonServer(t, &got, 0, `{"folderId":2,"configuredScope":"member","prunedFolderCount":1}`)
	v, err := c.SetFolderVisibility(context.Background(), "P1", 2, "member", []string{"u1", "u2"})
	if err != nil || got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/folders/2/visibility" || got.body != `{"grantedUserIds":["u1","u2"],"scope":"member"}` || v.PrunedFolderCount != 1 {
		t.Errorf("set: %s %s %s %+v %v", got.method, got.path, got.body, v, err)
	}
	c = jsonServer(t, &got, 0, `{"folderId":2,"configuredScope":null,"prunedFolderCount":0}`)
	v, err = c.SetFolderVisibility(context.Background(), "P1", 2, "all", nil)
	if err != nil || got.body != `{"scope":"all"}` || v.ConfiguredScope != nil {
		t.Errorf("all is sent without grants: %s %+v %v", got.body, v, err)
	}
	_, err = jsonServer(t, &got, http.StatusForbidden, `{"message":"Permission denied: member.manage"}`).SetFolderVisibility(context.Background(), "P1", 2, "owner", nil)
	if !IsPermissionDenied(err) {
		t.Errorf("403: %v", err)
	}
}
