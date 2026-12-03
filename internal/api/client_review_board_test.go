package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestReviewBoardReads(t *testing.T) {
	var got capture
	ctx := context.Background()
	c := jsonServer(t, &got, 0, `{"reviewerAssignedPages":3,"completionRatePercent":null,"totalFiles":5,"totalCompletionRatePercent":12.5}`)
	s, err := c.GetReviewSummary(ctx, "P1", int64p(3))
	if err != nil || got.path != "/api/v1/projects/P1/review/summary" || got.query != "folderId=3" ||
		s.ReviewerAssignedPages != 3 || s.CompletionRatePercent != nil || s.TotalCompletionRatePercent != 12.5 || len(s.Raw) == 0 {
		t.Errorf("summary: %+v %+v %v", got, s, err)
	}

	c = jsonServer(t, &got, 0, `{"path":[{"id":3,"name":"법령"}],"folders":[{"id":9,"name":"2026","fileCount":4}]}`)
	fo, err := c.ListReviewFolders(ctx, "P1", nil, "myApprovals")
	if err != nil || got.path != "/api/v1/projects/P1/review/folders" || got.query != "tab=myApprovals" || fo.Folders[0].FileCount != 4 || fo.Path[0].Name != "법령" {
		t.Errorf("folders: %+v %+v %v", got, fo, err)
	}

	c = jsonServer(t, &got, 0, `{"items":[{"projectDocumentId":7,"documentName":"a.pdf","totalPages":4,"stateCounts":{"DONE":2},"progressPercent":50,"categoryName":null}],"total":9}`)
	fi, err := c.ListReviewFiles(ctx, "P1", ReviewFilesQuery{Tab: "mine", Limit: int64p(5)})
	if err != nil || got.path != "/api/v1/projects/P1/review/files" || got.query != "limit=5&tab=mine" || fi.Total != 9 || fi.Items[0].StateCounts["DONE"] != 2 {
		t.Errorf("documents: %+v %+v %v", got, fi, err)
	}

	c = jsonServer(t, &got, 0, `[{"userId":"u1","name":null,"role":"BOTH","isAdmin":false,"rbacRoleKind":"DEFAULT","rbacRoleName":"멤버"}]`)
	m, err := c.ListAssignableMembers(ctx, "P1", 7)
	if err != nil || got.path != "/api/v1/projects/P1/review/7/assignable-members" || m.Items[0].UserID != "u1" || *m.Items[0].Role != "BOTH" {
		t.Errorf("members: %+v %+v %v", got, m, err)
	}
}

func TestSetReviewApproval(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"approvalEnabled":true}`)
	res, err := c.SetReviewApproval(context.Background(), "P1", 7, true)
	if err != nil || got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/review/files/7/settings" || got.body != `{"approvalEnabled":true}` || !res.ApprovalEnabled {
		t.Errorf("settings: %+v %+v %v", got, res, err)
	}
	_, err = jsonServer(t, &got, http.StatusForbidden, `{"message":"Admin permission required"}`).SetReviewApproval(context.Background(), "P1", 7, false)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusForbidden || !strings.Contains(ae.Message, "admins") {
		t.Errorf("403: %v", err)
	}
}
