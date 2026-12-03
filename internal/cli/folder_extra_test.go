package cli

import (
	"net/http"
	"strings"
	"testing"
)

const folderxBase = "/api/v1/projects/P1/folders"

func folderExtraFake(t *testing.T, visibility stubResponse) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + folderxBase + "/tree":                   {0, `{"root":{"documentCount":5,"directDocumentCount":1,"statusCounts":{}},"folders":[{"id":1,"name":"법령","parentFolderId":null,"depth":1,"documentCount":4,"directDocumentCount":2,"statusCounts":{},"children":[{"id":2,"name":"2026","parentFolderId":1,"depth":2,"documentCount":2,"directDocumentCount":2,"statusCounts":{},"children":[]}]}]}`},
		"PATCH " + folderxBase + "/3":                    {0, `{"id":3,"name":"새 폴더","parentFolderId":null,"createdAt":"c"}`},
		"GET " + folderxBase + "/access-overview":        {0, `[{"folderId":1,"parentFolderId":null,"name":"법령","configuredScope":"member","effectiveScope":"member","inherited":false,"grantCount":2,"grantedUserIds":["u1","u2"]}]`},
		"GET " + folderxBase + "/2/inherited-visibility": {0, `{"scope":"member","sourceFolderId":1,"sourceFolderName":"법령","grantedUserIds":["u1","u2"]}`},
		"PATCH " + folderxBase + "/2/visibility":         visibility,
	})
}

func TestFolderTreeRenameAccess(t *testing.T) {
	f := folderExtraFake(t, stubResponse{})
	r := runRoutes(t, f, "folder", "tree", "--depth", "2")
	if r.code != ExitOK || !strings.Contains(r.stdout, "    2026") || !strings.Contains(r.stdout, "/         -   5          1") {
		t.Errorf("tree: %d %q", r.code, r.stdout)
	}
	if s := f.seen(); s[0] != "GET "+folderxBase+"/tree?depth=2" {
		t.Errorf("tree request: %v", s)
	}
	r = runRoutes(t, f, "folder", "rename", "3", "새 폴더")
	if r.code != ExitOK || r.stdout != "3\t새 폴더\n" {
		t.Errorf("rename: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "folder", "access")
	if r.code != ExitOK || !strings.Contains(r.stdout, "EFFECTIVE") || !strings.Contains(r.stdout, "member") {
		t.Errorf("access: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "folder", "inherited-visibility", "2")
	if r.code != ExitOK || !strings.Contains(r.stdout, "u1,u2") {
		t.Errorf("inherited: %d %q", r.code, r.stdout)
	}
}

func TestFolderVisibility(t *testing.T) {
	f := folderExtraFake(t, stubResponse{0, `{"folderId":2,"configuredScope":"member","prunedFolderCount":1}`})
	r := runRoutes(t, f, "folder", "visibility", "2", "--scope", "member", "--grant", "u1,u2", "--grant", "u3", "--yes")
	if r.code != ExitOK || r.stdout != "2\tmember\n" || !strings.Contains(r.stderr, "3 named members") || !strings.Contains(r.stderr, "1 subfolder(s)") {
		t.Errorf("member: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != `PATCH `+folderxBase+`/2/visibility {"grantedUserIds":["u1","u2","u3"],"scope":"member"}` {
		t.Errorf("requests: %v", s)
	}

	f = folderExtraFake(t, stubResponse{0, `{"folderId":2,"configuredScope":null,"prunedFolderCount":0}`})
	r = runRoutes(t, f, "folder", "visibility", "2", "--scope", "all", "--yes")
	if r.code != ExitOK || r.stdout != "2\tnone\n" || !strings.Contains(r.stderr, "named members of folder 2") {
		t.Errorf("all: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != `PATCH `+folderxBase+`/2/visibility {"scope":"all"}` {
		t.Errorf("all should not send grant: %v", s)
	}
}

func TestFolderVisibilityInputAndPermission(t *testing.T) {
	f := folderExtraFake(t, stubResponse{http.StatusForbidden, `{"message":"Permission denied: member.manage"}`})
	for _, args := range [][]string{
		{"folder", "visibility", "2"},
		{"folder", "visibility", "2", "--scope", "public"},
		{"folder", "visibility", "2", "--scope", "owner", "--grant", "u1"},
		{"folder", "visibility", "2", "--scope", "owner"},
		{"folder", "visibility", "x", "--scope", "owner"},
		{"folder", "tree", "--depth", "11"},
		{"folder", "rename", "3", ""},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d %q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
	r := runRoutes(t, f, "folder", "visibility", "2", "--scope", "all")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "named members of subfolders") || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("without --yes: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "--json", "folder", "visibility", "2", "--scope", "owner", "--yes")
	if e := jsonError(t, r.stderr); r.code != ExitError || e.Code != "permission_denied" || !strings.Contains(e.Message, "member.manage permission") || !strings.Contains(e.Message, "aidf project access") {
		t.Errorf("403: %d %q", r.code, r.stderr)
	}
}

func TestFolderRoutesNotFound(t *testing.T) {
	nf := stubResponse{http.StatusNotFound, `{"statusCode":404,"message":"Folder not found."}`}
	f := newRouteFake(t, map[string]stubResponse{
		"PATCH " + folderxBase + "/3":                    nf,
		"GET " + folderxBase + "/3/inherited-visibility": nf,
		"PATCH " + folderxBase + "/3/visibility":         nf,
		"GET " + folderxBase + "/access-overview":        nf,
	})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"folder", "rename", "3", "새"}, "folder is not in the project"},
		{[]string{"folder", "inherited-visibility", "3"}, "folder is not in the project"},
		{[]string{"folder", "visibility", "3", "--scope", "member", "--grant", "u9", "--yes"}, "not project members"},
		{[]string{"folder", "access"}, "Project not found"},
	} {
		r := runRoutes(t, f, append([]string{"--json"}, tc.args...)...)
		e := jsonError(t, r.stderr)
		if r.code != ExitError || !strings.Contains(e.Message, tc.want) || strings.Contains(e.Message, "Document not found") {
			t.Errorf("%v: %d %q", tc.args, r.code, r.stderr)
		}
	}
}
