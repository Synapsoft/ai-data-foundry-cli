package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const reviewBase = "/api/v1/projects/P1/documents/42/pages"

func TestReviewReads(t *testing.T) {
	ctx := context.Background()
	var got capture
	c := jsonServer(t, &got, 0, `[{"projectPublicId":"P1","projectName":"계약","documents":[{"projectDocumentId":42,"documentName":"a.pdf","assignedTasks":2,"hasUnreadNew":true,"reviewRequests":1,"hasUnreadReviewRequest":false,"rejectedTasks":0,"hasUnreadRejected":false}]}]`)
	tasks, err := c.GetPendingTasks(ctx)
	if err != nil || got.path != "/api/v1/users/me/pending-tasks" || tasks.Projects[0].Documents[0].AssignedTasks != 2 {
		t.Errorf("tasks: %s %+v %v", got.path, tasks, err)
	}

	c = jsonServer(t, &got, 0, `{"documentName":"a.pdf","reviewEnabled":true,"approvalEnabled":false,"aiConfidenceEnabled":true,"aiConfidenceJudging":false,"documentStatus":"CONVERTED","pages":[{"id":7,"projectDocumentId":42,"pageNum":1,"state":"NEW","lockVersion":3,"reviewerId":"u1","approverId":null,"hasModification":false,"aiConfidence":0.8,"aiConfidenceSkipped":false}]}`)
	pages, err := c.ListReviewPages(ctx, "P1", 42)
	if err != nil || got.path != reviewBase || pages.Pages[0].LockVersion != 3 || *pages.Pages[0].ReviewerID != "u1" || pages.Pages[0].ApproverID != nil {
		t.Errorf("pages: %s %+v %v", got.path, pages, err)
	}

	c = jsonServer(t, &got, 0, `{"stats":[{"state":"NEW","count":"3"},{"state":"DONE","count":2}],"total":5}`)
	stats, err := c.GetReviewPageStats(ctx, "P1", 42)
	if err != nil || got.path != reviewBase+"/stats" || stats.Stats[0].Count != 3 || stats.Stats[1].Count != 2 || stats.Total != 5 {
		t.Errorf("stats: %s %+v %v", got.path, stats, err)
	}

	c = jsonServer(t, &got, 0, `{"result":{"img_path":null,"xml_path":"/api/v1/files/9/download","role":"reviewer","status":"IN_PROGRESS","lock_version":4,"total_pages":10,"approval_enabled":true,"review_enabled":true}}`)
	page, err := c.GetReviewPage(ctx, "P1", 42, 2)
	if err != nil || got.path != reviewBase+"/2" || page.LockVersion != 4 || *page.XMLPath != "/api/v1/files/9/download" || !strings.HasPrefix(string(page.Raw), `{"result"`) {
		t.Errorf("page: %s %+v %v", got.path, page, err)
	}

	c = jsonServer(t, &got, 0, `{"aiConfidenceJudging":true,"pages":[{"id":7,"aiConfidence":null,"aiConfidenceSkipped":true}]}`)
	st, err := c.GetReviewConfidenceStatus(ctx, "P1", 42)
	if err != nil || got.path != reviewBase+"/ai-confidence-status" || !st.Judging || !st.Pages[0].Skipped {
		t.Errorf("confidence: %s %+v %v", got.path, st, err)
	}

	c = jsonServer(t, &got, 0, `{"status":"ready","confidence":0.4,"issues":[{"blockIndex":1,"severity":"severe","category":"text","hint":{"ko":"오타","en":"typo"},"childIndex":3,"tag":"p","anchor":null}],"summary":{"ko":"총평","en":"s"},"documentModified":true}`)
	pc, err := c.GetReviewPageConfidence(ctx, "P1", 42, 2)
	if err != nil || got.path != reviewBase+"/2/ai-confidence" || pc.Issues[0].Hint.Ko != "오타" || *pc.Issues[0].ChildIndex != 3 || !pc.DocumentModified {
		t.Errorf("page confidence: %s %+v %v", got.path, pc, err)
	}
}

func TestReviewHistory(t *testing.T) {
	ctx := context.Background()
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":1,"pageId":7,"actorId":"u1","action":"SUBMIT_REVIEW","basedFileId":1,"submitFileId":2,"comment":null,"createdAt":"2026-11-19T01:00:00.000Z"}]`)
	h, err := c.GetReviewHistory(ctx, "P1", 42, 2, "")
	if err != nil || got.path != reviewBase+"/2/action-history" || len(h.Items) != 1 || h.Items[0].Action != "SUBMIT_REVIEW" {
		t.Errorf("history: %s %+v %v", got.path, h, err)
	}
	c = jsonServer(t, &got, 0, `{"id":3,"pageId":7,"actorId":"u2","action":"REJECT","comment":"다시","createdAt":"t"}`)
	h, err = c.GetReviewHistory(ctx, "P1", 42, 2, "REJECT")
	if err != nil || got.path != reviewBase+"/2/latest-action" || got.query != "type=REJECT" || *h.Items[0].Comment != "다시" {
		t.Errorf("latest: %s?%s %+v %v", got.path, got.query, h, err)
	}
	// Without history, Nest sends null as an empty body.
	c = jsonServer(t, &got, 0, ``)
	h, err = c.GetReviewHistory(ctx, "P1", 42, 2, "SUBMIT_REVIEW")
	if err != nil || len(h.Items) != 0 || string(h.Raw) != "null" {
		t.Errorf("empty latest history: %+v %v", h, err)
	}
}

func TestReviewWrites(t *testing.T) {
	ctx := context.Background()
	var got capture
	c := jsonServer(t, &got, 0, `{"success":true,"lockVersion":5}`)
	w, err := c.WriteReviewPage(ctx, "P1", 42, 2, "draft", ReviewPageInput{LockVersion: 4, XMLContent: "<p/>"})
	if err != nil || got.method != http.MethodPatch || got.path != reviewBase+"/2/draft" || got.body != `{"lockVersion":4,"xmlContent":"\u003cp/\u003e"}` || *w.LockVersion != 5 {
		t.Errorf("draft: %s %s %s %+v %v", got.method, got.path, got.body, w, err)
	}
	c = jsonServer(t, &got, 0, `{"success":true}`)
	w, err = c.WriteReviewPage(ctx, "P1", 42, 2, "approve", ReviewPageInput{LockVersion: 0})
	if err != nil || got.path != reviewBase+"/2/approve" || got.body != `{"lockVersion":0}` || w.LockVersion != nil {
		t.Errorf("approve: %s %s %+v %v", got.path, got.body, w, err)
	}
	c = jsonServer(t, &got, 0, `{"results":[{"pageNum":1,"success":true},{"pageNum":3,"success":true}]}`)
	b, err := c.WriteReviewPages(ctx, "P1", 42, "reject", []int64{1, 3}, "사유")
	if err != nil || got.path != reviewBase+"/reject" || got.body != `{"pageNums":[1,3],"comment":"사유"}` || len(b.Results) != 2 {
		t.Errorf("bulk: %s %s %+v %v", got.path, got.body, b, err)
	}
	c = jsonServer(t, &got, 0, `{"enqueued":true,"judging":true,"targetCount":3}`)
	r, err := c.RejudgeReviewConfidence(ctx, "P1", 42)
	if err != nil || got.method != http.MethodPost || got.path != reviewBase+"/ai-confidence/rejudge" || got.body != "" || r.TargetCount != 3 {
		t.Errorf("rejudge: %s %s %q %+v %v", got.method, got.path, got.body, r, err)
	}
}

func TestReviewWriteErrors(t *testing.T) {
	ctx := context.Background()
	var got capture
	for _, tc := range []struct {
		status int
		body   string
		want   string
		code   string
	}{
		{http.StatusConflict, `{"statusCode":409,"message":"Optimistic lock failed for page 7. "}`, "lockVersion conflict", ""},
		{http.StatusForbidden, `{"statusCode":403,"message":"Insufficient approver permission"}`, "aidf assign list", ""},
		{http.StatusBadRequest, `{"errorCode":"INVALID_STATE_TRANSITION"}`, "check STATUS", CodeInvalidStateTransition},
	} {
		c := jsonServer(t, &got, tc.status, tc.body)
		_, err := c.WriteReviewPage(ctx, "P1", 42, 2, "approve", ReviewPageInput{})
		var ae *APIError
		if !errors.As(err, &ae) || !strings.Contains(ae.Message, tc.want) || ae.Code != tc.code || strings.Contains(ae.Message, "Optimistic") {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
}

func TestDownloadReviewPageXML(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `<page>본문</page>`)
	var buf bytes.Buffer
	if err := c.DownloadReviewPageXML(context.Background(), "/api/v1/files/9/download", &buf); err != nil || got.path != "/api/v1/files/9/download" || buf.String() != "<page>본문</page>" {
		t.Errorf("xml: %s %q %v", got.path, buf.String(), err)
	}
	got = capture{}
	for _, p := range []string{"https://evil/x", "/api/v1/files/9/download?x=1", "/api/v1/files/../x/download"} {
		if err := c.DownloadReviewPageXML(context.Background(), p, &buf); err == nil || got.path != "" {
			t.Errorf("%q must not be followed: %v", p, err)
		}
	}
}
