package cli

import (
	"net/http"
	"strings"
	"testing"
)

const boardBase = "/api/v1/projects/P1/review"

func boardFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + boardBase + "/summary":              {0, `{"reviewerAssignedPages":3,"approverAssignedPages":1,"rejectedPages":0,"completionRatePercent":null,"myTotalFiles":2,"myPendingFiles":1,"totalFiles":5,"pendingFiles":4,"totalRejectedPages":2,"totalCompletionRatePercent":12.5,"reviewerAssignedTotal":10,"reviewerUnassignedPages":6,"approverAssignedTotal":4,"approverUnassignedPages":12}`},
		"GET " + boardBase + "/folders":              {0, `{"path":[{"id":3,"name":"법령"}],"folders":[{"id":9,"name":"2026","fileCount":4}]}`},
		"GET " + boardBase + "/files":                {0, `{"items":[{"projectDocumentId":7,"documentName":"a.pdf","documentType":"pdf","totalPages":4,"stateCounts":{"IN_PROGRESS":1,"SUBMITTED":1,"REJECTED":0,"DONE":2},"progressPercent":50,"myAssignedPages":2,"assignees":{"reviewers":[],"approvers":[]},"updatedAt":"2026-11-19T01:00:00.000Z","approvalEnabled":true,"categoryName":null}],"total":3}`},
		"GET " + boardBase + "/7/assignable-members": {0, `[{"userId":"u1","name":"홍길동","profileImageUrl":null,"status":"ACTIVE","role":null,"isAdmin":true,"rbacRoleId":1,"rbacRoleKind":"OWNER","rbacRoleName":"소유자"}]`},
		"PATCH " + boardBase + "/files/7/settings":   {0, `{"approvalEnabled":false}`},
		"PATCH " + boardBase + "/files/8/settings":   {http.StatusForbidden, `{"statusCode":403,"message":"Admin permission required for this project"}`},
	})
}

func TestReviewSummaryAndFolders(t *testing.T) {
	f := boardFake(t)
	r := runRoutes(t, f, "review", "summary", "--folder", "3")
	if r.code != ExitOK || !strings.Contains(r.stdout, "completion_percent         -     12.5") || !strings.Contains(r.stderr, "for the API key user") {
		t.Errorf("summary: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "review", "summary", "--json")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `{"reviewerAssignedPages":3,`) {
		t.Errorf("summary --json: %q", r.stdout)
	}
	r = runRoutes(t, f, "review", "folders", "--folder", "3", "--tab", "my-approvals")
	if r.code != ExitOK || !strings.Contains(r.stdout, "9          2026  4") || !strings.Contains(r.stderr, "path: /법령") {
		t.Errorf("folders: %d %q %q", r.code, r.stdout, r.stderr)
	}
	s := f.seen()
	if s[0] != "GET "+boardBase+"/summary?folderId=3" || s[1] != "GET "+boardBase+"/summary" || s[2] != "GET "+boardBase+"/folders?folderId=3&tab=myApprovals" {
		t.Errorf("requests: %v", s)
	}
}

func TestReviewFiles(t *testing.T) {
	f := boardFake(t)
	r := runRoutes(t, f, "review", "files", "--tab", "mine", "--search", "법", "--folder", "3", "--scope", "direct",
		"--order-by", "progress", "--order", "asc", "--limit", "1", "--offset", "1")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PROJECT_DOCUMENT_ID") || !strings.Contains(r.stdout, "a.pdf") || !strings.Contains(r.stderr, "next page: --offset 2") {
		t.Errorf("files: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != "GET "+boardBase+"/files?folderId=3&folderScope=direct&limit=1&offset=1&order=asc&orderBy=progressPercent&q=%EB%B2%95&tab=mine" {
		t.Errorf("requests: %v", s)
	}
	r = runRoutes(t, f, "review", "files", "--json")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `{"items":[{"projectDocumentId":7`) {
		t.Errorf("files --json: %q", r.stdout)
	}
}

func TestReviewFilesSearchCountsCharacters(t *testing.T) {
	f := boardFake(t)
	// 70 Hangul characters are 210 bytes but 70 by the server's UTF-16 length, so they pass.
	if r := runRoutes(t, f, "review", "files", "--search", strings.Repeat("법", 70)); r.code != ExitOK {
		t.Errorf("70 Hangul chars: %d %q", r.code, r.stderr)
	}
	if r := runRoutes(t, f, "review", "files", "--search", strings.Repeat("법", 200)); r.code != ExitOK {
		t.Errorf("200 Hangul chars: %d %q", r.code, r.stderr)
	}
	// 4-byte characters (emoji) count as 2 UTF-16 code units.
	for _, q := range []string{strings.Repeat("법", 201), strings.Repeat("😀", 101)} {
		if r := runRoutes(t, f, "review", "files", "--search", q); r.code != ExitUsage || !strings.Contains(r.stderr, "at most 200 characters") {
			t.Errorf("over limit: %d %q", r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 2 {
		t.Errorf("request count: %v", s)
	}
}

func TestReviewBoardNamesOneLine(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + boardBase + "/folders": {0, `{"path":[{"id":3,"name":"법\n령"}],"folders":[{"id":9,"name":"20\t26\n하반기","fileCount":4}]}`},
		"GET " + boardBase + "/files":   {0, `{"items":[{"projectDocumentId":7,"documentName":"a\tb\n.pdf","totalPages":4,"stateCounts":{},"progressPercent":0,"myAssignedPages":0,"updatedAt":"u","approvalEnabled":false}],"total":1}`},
	})
	r := runRoutes(t, f, "review", "folders")
	if r.code != ExitOK || !strings.Contains(r.stdout, "20 26 하반기") || !strings.Contains(r.stderr, "path: /법 령") || strings.Count(r.stdout, "\n") != 2 {
		t.Errorf("folders: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "review", "files")
	if r.code != ExitOK || !strings.Contains(r.stdout, "a b .pdf") || strings.Count(r.stdout, "\n") != 2 {
		t.Errorf("files: %d %q", r.code, r.stdout)
	}
}

func TestReviewBoardUsageErrors(t *testing.T) {
	f := boardFake(t)
	for _, args := range [][]string{
		{"review", "files", "--tab", "myApprovals"},
		{"review", "files", "--limit", "201"},
		{"review", "files", "--offset", "-1"},
		{"review", "files", "--order-by", "documentName"},
		{"review", "files", "--scope", "all"},
		{"review", "folders", "--folder", "-1"},
		{"review", "summary", "x"},
		{"review", "assignees", "x"},
		{"review", "assignees", "2147483648"},
		{"review", "settings", "7"},
		{"review", "settings", "7", "--approval", "false"},
		{"review", "settings", "7", "--approval", "maybe"},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestReviewAssigneesAndSettings(t *testing.T) {
	f := boardFake(t)
	r := runRoutes(t, f, "review", "assignees", "7")
	if r.code != ExitOK || !strings.Contains(r.stdout, "u1       홍길동") || !strings.Contains(r.stdout, "소유자") {
		t.Errorf("assignees: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "settings", "7", "--approval", "false", "--yes")
	if r.code != ExitOK || r.stdout != "7\tfalse\n" || !strings.Contains(r.stderr, "returned to in progress") {
		t.Errorf("settings: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seenMethod("PATCH"); len(s) != 1 || s[0] != `PATCH `+boardBase+`/files/7/settings {"approvalEnabled":false}` {
		t.Errorf("requests: %v", s)
	}
	r = runRoutes(t, f, "--json", "review", "settings", "8", "--approval", "true")
	if r.code != ExitError || errorCode(t, r.stderr) != "permission_denied" || !strings.Contains(r.stderr, "aidf project access") {
		t.Errorf("403: %d %q", r.code, r.stderr)
	}
}
