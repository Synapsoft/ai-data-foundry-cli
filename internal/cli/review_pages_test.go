package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rpBase = "/api/v1/projects/P1/documents/42/pages"

func reviewPagesFake(t *testing.T, extra map[string]stubResponse) *routeFake {
	routes := map[string]stubResponse{
		"GET /api/v1/users/me/pending-tasks":        {0, `[{"projectPublicId":"P1","projectName":"계약","documents":[{"projectDocumentId":42,"documentName":"a.pdf","assignedTasks":2,"hasUnreadNew":true,"reviewRequests":1,"hasUnreadReviewRequest":false,"rejectedTasks":0,"hasUnreadRejected":false}]}]`},
		"GET " + rpBase:                             {0, `{"documentName":"a.pdf","reviewEnabled":true,"approvalEnabled":false,"aiConfidenceEnabled":true,"aiConfidenceJudging":true,"documentStatus":"CONVERTED","pages":[{"id":7,"projectDocumentId":42,"pageNum":1,"state":"NEW","lockVersion":3,"reviewerId":"u1","approverId":null,"hasModification":false,"aiConfidence":0.8,"aiConfidenceSkipped":false,"updatedAt":"t1"},{"id":8,"pageNum":2,"state":"DONE","lockVersion":1,"reviewerId":null,"approverId":null,"hasModification":true,"aiConfidence":null,"aiConfidenceSkipped":true,"updatedAt":"t2"}]}`},
		"GET " + rpBase + "/stats":                  {0, `{"stats":[{"state":"NEW","count":"3"}],"total":3}`},
		"GET " + rpBase + "/2":                      {0, `{"result":{"img_path":null,"xml_path":"/api/v1/files/9/download","role":"reviewer","status":"IN_PROGRESS","lock_version":4,"total_pages":10,"approval_enabled":true,"review_enabled":true}}`},
		"GET /api/v1/files/9/download":              {0, `<page>본문</page>`},
		"GET " + rpBase + "/ai-confidence-status":   {0, `{"aiConfidenceJudging":false,"pages":[{"id":7,"aiConfidence":0.5,"aiConfidenceSkipped":false}]}`},
		"GET " + rpBase + "/2/ai-confidence":        {0, `{"status":"ready","confidence":0.4,"issues":[{"blockIndex":1,"severity":"severe","category":"text","hint":{"ko":"오타","en":"typo"},"childIndex":3,"tag":"p","anchor":null}],"summary":{"ko":"총평","en":"s"},"documentModified":false}`},
		"POST " + rpBase + "/ai-confidence/rejudge": {0, `{"enqueued":true,"judging":true,"targetCount":3}`},
		"GET " + rpBase + "/2/action-history":       {0, `[{"id":1,"actorId":"u1","action":"SUBMIT_REVIEW","comment":"수정함","createdAt":"t"}]`},
		"GET " + rpBase + "/2/latest-action":        {0, ``},
		"PATCH " + rpBase + "/2/draft":              {0, `{"success":true,"lockVersion":5}`},
		"PATCH " + rpBase + "/2/submit":             {0, `{"success":true,"lockVersion":5}`},
		"PATCH " + rpBase + "/2/approve":            {0, `{"success":true}`},
		"PATCH " + rpBase + "/2/reject":             {0, `{"success":true}`},
		"PATCH " + rpBase + "/submit":               {0, `{"results":[{"pageNum":1,"success":true}]}`},
		"PATCH " + rpBase + "/approve":              {0, `{"results":[{"pageNum":1,"success":true},{"pageNum":2,"success":true}]}`},
		"PATCH " + rpBase + "/reject":               {0, `{"results":[{"pageNum":1,"success":true},{"pageNum":2,"success":true}]}`},
	}
	for k, v := range extra {
		routes[k] = v
	}
	return newRouteFake(t, routes)
}

func TestReviewReadCommands(t *testing.T) {
	f := reviewPagesFake(t, nil)
	r := runRoutes(t, f, "review", "tasks")
	if r.code != ExitOK || !strings.Contains(r.stdout, "REVIEW_REQUESTS") || !strings.Contains(r.stdout, "P1       42") {
		t.Errorf("tasks: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "pages", "42")
	if r.code != ExitOK || !strings.Contains(r.stderr, "document a.pdf: review on, approval step off, AI confidence on (judging)") ||
		!strings.Contains(r.stdout, "LOCK_VERSION") || !strings.Contains(r.stdout, "u1") || !strings.Contains(r.stdout, "skipped") {
		t.Errorf("pages: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "review", "pages", "42", "--json")
	if !strings.HasPrefix(r.stdout, `{"documentName":"a.pdf"`) || strings.Count(r.stdout, "\n") != 1 {
		t.Errorf("pages --json: %q", r.stdout)
	}
	r = runRoutes(t, f, "review", "stats", "42")
	if r.code != ExitOK || !strings.Contains(r.stdout, "NEW     3") || !strings.Contains(r.stderr, "3 pages total") {
		t.Errorf("stats: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "review", "page", "42", "2")
	if r.code != ExitOK || !strings.Contains(r.stdout, "LOCK_VERSION      4") || !strings.Contains(r.stdout, "IMG_PATH          -") || strings.Contains(r.stdout, "본문") {
		t.Errorf("page: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "confidence", "42")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PAGE_ID") || !strings.Contains(r.stdout, "0.5") {
		t.Errorf("confidence: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "confidence", "42", "2")
	if r.code != ExitOK || !strings.Contains(r.stdout, "severe") || !strings.Contains(r.stdout, "오타") || !strings.Contains(r.stderr, "confidence 0.4") || !strings.Contains(r.stderr, "총평") {
		t.Errorf("page confidence: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "review", "history", "42", "2")
	if r.code != ExitOK || !strings.Contains(r.stdout, "SUBMIT_REVIEW") || !strings.Contains(r.stdout, "수정함") {
		t.Errorf("history: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "history", "42", "2", "--latest", "reject", "--json")
	if r.code != ExitOK || r.stdout != "null\n" || !strings.Contains(r.stderr, "no history") {
		t.Errorf("history --latest: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[len(s)-1] != "GET "+rpBase+"/2/latest-action?type=REJECT" {
		t.Errorf("latest request: %v", s[len(s)-1])
	}
}

func TestReviewPageXMLOut(t *testing.T) {
	f := reviewPagesFake(t, nil)
	r := runRoutes(t, f, "review", "page", "42", "2", "--xml-out", "-")
	if r.code != ExitOK || r.stdout != "<page>본문</page>" || !strings.Contains(r.stderr, "lockVersion 4") {
		t.Errorf("--xml-out -: %d %q %q", r.code, r.stdout, r.stderr)
	}
	file := filepath.Join(t.TempDir(), "p2.xml")
	r = runRoutes(t, f, "review", "page", "42", "2", "--xml-out", file, "--json")
	b, _ := os.ReadFile(file)
	if r.code != ExitOK || string(b) != "<page>본문</page>" || !strings.HasPrefix(r.stdout, `{"result":`) {
		t.Errorf("--xml-out file: %d %q %q", r.code, r.stdout, b)
	}
	if r := runRoutes(t, f, "review", "page", "42", "2", "--xml-out", "-", "--json"); r.code != ExitUsage {
		t.Errorf("--xml-out - with --json: %d", r.code)
	}
}

func TestReviewRejudgeNeedsYes(t *testing.T) {
	f := reviewPagesFake(t, nil)
	if r := runRoutes(t, f, "review", "rejudge", "42"); r.code != ExitUsage || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("without --yes: %d %q", r.code, r.stderr)
	}
	if s := f.seen(); len(s) != 0 {
		t.Fatalf("without --yes no request should be sent: %v", s)
	}
	r := runRoutes(t, f, "review", "rejudge", "42", "--yes")
	if r.code != ExitOK || r.stdout != "true\t3\n" || !strings.Contains(r.stderr, "3 pages") {
		t.Errorf("rejudge: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestReviewInputErrors(t *testing.T) {
	f := reviewPagesFake(t, nil)
	xml := filepath.Join(t.TempDir(), "p.xml")
	_ = os.WriteFile(xml, []byte("<p/>"), 0o644)
	for _, args := range [][]string{
		{"review", "pages"},
		{"review", "pages", "0"},
		{"review", "pages", "x"},
		{"review", "page", "42"},
		{"review", "page", "42", "2147483648"},
		{"review", "confidence", "42", "1", "2"},
		{"review", "history", "42", "2", "--latest", "approve"},
		{"review", "draft", "42", "2"},
		{"review", "draft", "42", "2", "3", "--xml", xml},
		{"review", "submit", "42"},
		{"review", "submit", "42", "-1"},
		{"review", "submit", "42", "1", "2", "--lock-version", "3"},
		{"review", "submit", "42", "1", "2", "--xml", xml},
		{"review", "submit", "42", "1", "--lock-version", "-1"},
		{"review", "approve", "42", "1", "2"},
		{"review", "approve", "42", "1", "2", "--yes", "--comment", "x"},
		{"review", "reject", "42", "1"},
		{"review", "reject", "42", "1", "--comment", "  "},
		{"review", "reject", "42", "1", "2", "--comment", "사유"},
	} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestReviewSingleWrites(t *testing.T) {
	f := reviewPagesFake(t, nil)
	xml := filepath.Join(t.TempDir(), "p.xml")
	_ = os.WriteFile(xml, []byte("<p>x</p>"), 0o644)

	r := runRoutes(t, f, "review", "draft", "42", "2", "--xml", xml, "--lock-version", "4", "--comment", "작업")
	if r.code != ExitOK || r.stdout != "2\t5\n" || strings.Contains(r.stderr, "used the current value") {
		t.Errorf("draft: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `PATCH `+rpBase+`/2/draft {"lockVersion":4,"xmlContent":"\u003cp\u003ex\u003c/p\u003e","comment":"작업"}` {
		t.Errorf("draft request: %v", s)
	}

	// Without --lock-version the page is read, its current value is used, and a notice is printed.
	f = reviewPagesFake(t, nil)
	r = runRoutes(t, f, "review", "approve", "42", "2", "2", "--comment", "좋음")
	if r.code != ExitOK || r.stdout != "2\n" || !strings.Contains(r.stderr, "used the current value 4") || !strings.Contains(r.stderr, "follow-up") {
		t.Errorf("approve: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 2 || s[0] != "GET "+rpBase+"/2" || s[1] != `PATCH `+rpBase+`/2/approve {"lockVersion":4,"comment":"좋음"}` {
		t.Errorf("approve request (duplicate pages collapse to one): %v", s)
	}

	f = reviewPagesFake(t, nil)
	r = runRoutes(t, f, "review", "reject", "42", "2", "--comment", "다시", "--lock-version", "0", "--json")
	if r.code != ExitOK || r.stdout != `{"success":true}`+"\n" {
		t.Errorf("reject: %d %q", r.code, r.stdout)
	}
	if s := f.seen(); s[0] != `PATCH `+rpBase+`/2/reject {"lockVersion":0,"comment":"다시"}` {
		t.Errorf("reject request: %v", s)
	}
}

func TestReviewSubmitXMLFromStdin(t *testing.T) {
	f := reviewPagesFake(t, nil)
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	r := run(t, dir, "<p/>", "review", "submit", "42", "2", "--xml", "-", "--lock-version", "4", "--base-url", f.URL, "--project", "P1")
	if r.code != ExitOK || r.stdout != "2\t5\n" {
		t.Errorf("submit: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); s[0] != `PATCH `+rpBase+`/2/submit {"lockVersion":4,"xmlContent":"\u003cp/\u003e"}` {
		t.Errorf("submit request: %v", s)
	}
}

func TestReviewBulkWrites(t *testing.T) {
	f := reviewPagesFake(t, nil)
	r := runRoutes(t, f, "review", "submit", "42", "1", "2", "--comment", "완료")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "become DONE right away") || !strings.Contains(r.stderr, "wait for approval") || !strings.Contains(r.stderr, "--yes") || len(f.seen()) != 0 {
		t.Errorf("bulk submit without --yes: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "review", "submit", "42", "1", "2", "1", "--comment", "완료", "--yes")
	if r.code != ExitOK || r.stdout != "1\n" || !strings.Contains(r.stderr, "skipped pages already DONE: 2") {
		t.Errorf("bulk submit: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `PATCH `+rpBase+`/submit {"pageNums":[1,2],"comment":"완료"}` {
		t.Errorf("bulk submit request: %v", s)
	}
	r = runRoutes(t, f, "review", "approve", "42", "1", "2", "--yes")
	if r.code != ExitOK || r.stdout != "1\n2\n" {
		t.Errorf("bulk approve: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "review", "reject", "42", "1", "2", "--yes", "--comment", "사유", "--json")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `{"results":`) {
		t.Errorf("bulk reject: %d %q", r.code, r.stdout)
	}
	if s := f.seenMethod("PATCH"); s[1] != `PATCH `+rpBase+`/approve {"pageNums":[1,2]}` || s[2] != `PATCH `+rpBase+`/reject {"pageNums":[1,2],"comment":"사유"}` {
		t.Errorf("bulk requests: %v", s)
	}
}

func TestReviewWriteServerErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		exit   int
		code   string
		want   string
	}{
		{http.StatusConflict, `{"statusCode":409,"message":"Optimistic lock failed for page 7. "}`, ExitConflict, "lock_conflict", "aidf review page"},
		{http.StatusForbidden, `{"statusCode":403,"message":"Insufficient approver permission"}`, ExitError, "permission_denied", "aidf assign list"},
		{http.StatusBadRequest, `{"statusCode":400,"errorCode":"INVALID_STATE_TRANSITION"}`, ExitUsage, "invalid_input", "INVALID_STATE_TRANSITION"},
		{http.StatusBadRequest, `{"statusCode":400,"errorCode":"APPROVER_REQUIRED"}`, ExitUsage, "invalid_input", "approver"},
		{http.StatusNotFound, `{"statusCode":404}`, ExitError, "api_error", "PROJECT_DOCUMENT_ID"},
	} {
		f := reviewPagesFake(t, map[string]stubResponse{"PATCH " + rpBase + "/2/approve": {tc.status, tc.body}})
		r := runRoutes(t, f, "--json", "review", "approve", "42", "2", "--lock-version", "1")
		e := jsonError(t, r.stderr)
		if r.code != tc.exit || e.Code != tc.code || !strings.Contains(e.Message, tc.want) {
			t.Errorf("%d: exit=%d %+v", tc.status, r.code, e)
		}
	}
	// Conflicts on the bulk path are classified the same way.
	f := reviewPagesFake(t, map[string]stubResponse{"PATCH " + rpBase + "/approve": {http.StatusConflict, `{}`}})
	if r := runRoutes(t, f, "review", "approve", "42", "1", "2", "--yes"); r.code != ExitConflict || !strings.Contains(r.stderr, "lockVersion") {
		t.Errorf("bulk 409: %d %q", r.code, r.stderr)
	}
}
