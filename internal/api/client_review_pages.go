package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

const (
	opPendingTasks         = "GET /users/me/pending-tasks"
	opReviewPages          = "GET /projects/{id}/documents/{pd}/pages"
	opReviewPageStats      = "GET /projects/{id}/documents/{pd}/pages/stats"
	opReviewPage           = "GET /projects/{id}/documents/{pd}/pages/{page}"
	opReviewPageXML        = "GET /files/{id}/download"
	opReviewConfidence     = "GET /projects/{id}/documents/{pd}/pages/ai-confidence-status"
	opReviewPageConfidence = "GET /projects/{id}/documents/{pd}/pages/{page}/ai-confidence"
	opReviewRejudge        = "POST /projects/{id}/documents/{pd}/pages/ai-confidence/rejudge"
	opReviewHistory        = "GET /projects/{id}/documents/{pd}/pages/{page}/action-history|latest-action"
	opReviewWrite          = "PATCH /projects/{id}/documents/{pd}/pages/{page}/draft|submit|approve|reject"
	opReviewWriteBulk      = "PATCH /projects/{id}/documents/{pd}/pages/submit|approve|reject"
)

const (
	reviewReadForbidden  = "No permission to view the page (403): check that the API key user has data.access.all or data.access.category on the project and can access the document's folder and category"
	reviewNotFound       = "Document or page not found (404): check that the API key user is a member of the project, projectDocumentId is the PROJECT_DOCUMENT_ID from aidf documents, and the page number is a PAGE from aidf review pages"
	reviewWriteForbidden = "Could not change the page (403): review is disabled for the document (reviewEnabled in aidf review pages), or the API key user is not assigned as the page's reviewer (draft, submit) or approver (approve, reject). Check assignments with aidf assign list"
	reviewWriteBad       = "Not applied because the action is not allowed in the page's current state (400): check STATUS with aidf review page. Approve and reject only work on SUBMITTED pages"
	reviewLockConflict   = "Not applied because the page was changed elsewhere first (409 lockVersion conflict): re-read STATUS and LOCK_VERSION with aidf review page, then run again"
)

// Status messages for review page routes. Filled here instead of changing the shared table (errors.go).
func init() {
	read := routeText{forbidden: reviewReadForbidden, notFound: reviewNotFound}
	for _, op := range []string{opReviewPages, opReviewPageStats, opReviewPage, opReviewConfidence, opReviewPageConfidence} {
		routeTexts[op] = read
	}
	routeTexts[opReviewHistory] = routeText{
		badRequest: "Invalid history kind (400): --latest must be submit or reject",
		forbidden:  reviewReadForbidden,
		notFound:   reviewNotFound,
	}
	routeTexts[opReviewPageXML] = routeText{
		forbidden: "No permission to download the page XML (403): check that the API key user is a member of the project",
		notFound:  "Page XML file not found (404): it was deleted or the API key user cannot access the document's folder or category",
	}
	routeTexts[opReviewRejudge] = routeText{
		badRequest: "Not rejudged because AI confidence judging is disabled for the document (400): enable it first with aidf analyzer enable-review --ai-confidence true",
		forbidden:  "No permission to rejudge AI confidence (403): the API key user needs flow.edit_run on the project",
		notFound:   reviewNotFound,
	}
	write := routeText{badRequest: reviewWriteBad, forbidden: reviewWriteForbidden, notFound: reviewNotFound, conflict: reviewLockConflict}
	routeTexts[opReviewWrite] = write
	routeTexts[opReviewWriteBulk] = write
}

// 400 errorCode of review page writes.
const (
	CodeInvalidStateTransition = "INVALID_STATE_TRANSITION"
	CodeApproverRequired       = "APPROVER_REQUIRED"
	CodeReviewerRequired       = "REVIEWER_REQUIRED"
)

// reviewCount accepts a number or a numeric string. The server's COUNT aggregates come as strings.
type reviewCount int64

func (n *reviewCount) UnmarshalJSON(b []byte) error {
	b = bytes.Trim(b, `"`)
	if string(b) == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return fmt.Errorf("count is not an integer: %s", b)
	}
	*n = reviewCount(v)
	return nil
}

// PendingDocument is a document with review work assigned to me.
type PendingDocument struct {
	ProjectDocumentID int64  `json:"projectDocumentId"`
	DocumentName      string `json:"documentName"`
	AssignedTasks     int64  `json:"assignedTasks"`  // NEW and IN_PROGRESS pages assigned to me as reviewer
	ReviewRequests    int64  `json:"reviewRequests"` // SUBMITTED pages assigned to me as approver
	RejectedTasks     int64  `json:"rejectedTasks"`  // REJECTED pages assigned to me as reviewer
}

// PendingProject groups pending work by project.
type PendingProject struct {
	ProjectPublicID string            `json:"projectPublicId"`
	ProjectName     string            `json:"projectName"`
	Documents       []PendingDocument `json:"documents"`
}

// PendingTasks is the API key user's pending work.
type PendingTasks struct {
	Projects []PendingProject
	Raw      json.RawMessage
}

// ReviewPage is a row in the page list.
type ReviewPage struct {
	ID                  int64    `json:"id"`
	PageNum             int64    `json:"pageNum"`
	State               string   `json:"state"`
	LockVersion         int64    `json:"lockVersion"`
	ReviewerID          *string  `json:"reviewerId"`
	ApproverID          *string  `json:"approverId"`
	HasModification     bool     `json:"hasModification"`
	AIConfidence        *float64 `json:"aiConfidence"`
	AIConfidenceSkipped bool     `json:"aiConfidenceSkipped"`
	UpdatedAt           string   `json:"updatedAt"`
}

// ReviewPages is the per-page review status of a document.
type ReviewPages struct {
	DocumentName        string          `json:"documentName"`
	ReviewEnabled       bool            `json:"reviewEnabled"`
	ApprovalEnabled     bool            `json:"approvalEnabled"`
	AIConfidenceEnabled bool            `json:"aiConfidenceEnabled"`
	AIConfidenceJudging bool            `json:"aiConfidenceJudging"`
	DocumentStatus      string          `json:"documentStatus"`
	Pages               []ReviewPage    `json:"pages"`
	Raw                 json.RawMessage `json:"-"`
}

// ReviewPageStats is the number of pages per status.
type ReviewPageStats struct {
	Stats []struct {
		State string      `json:"state"`
		Count reviewCount `json:"count"`
	} `json:"stats"`
	Total int64           `json:"total"`
	Raw   json.RawMessage `json:"-"`
}

// ReviewPageDetail is the metadata of a single page. The XML body must be fetched separately via XMLPath.
type ReviewPageDetail struct {
	ImgPath         *string `json:"img_path"`
	XMLPath         *string `json:"xml_path"`
	Role            *string `json:"role"`
	Status          string  `json:"status"`
	LockVersion     int64   `json:"lock_version"`
	TotalPages      int64   `json:"total_pages"`
	ApprovalEnabled bool    `json:"approval_enabled"`
	ReviewEnabled   bool    `json:"review_enabled"`
	ReviewDiff      *struct {
		BasedFileID  int64 `json:"basedFileId"`
		SubmitFileID int64 `json:"submitFileId"`
	} `json:"review_diff"`
	Raw json.RawMessage `json:"-"`
}

// ReviewConfidenceStatus is the per-page AI confidence of a document. Pages come by id, not number.
type ReviewConfidenceStatus struct {
	Judging bool `json:"aiConfidenceJudging"`
	Pages   []struct {
		ID         int64    `json:"id"`
		Confidence *float64 `json:"aiConfidence"`
		Skipped    bool     `json:"aiConfidenceSkipped"`
	} `json:"pages"`
	Raw json.RawMessage `json:"-"`
}

// ReviewText is a message in two languages, ko and en.
type ReviewText struct {
	Ko string `json:"ko"`
	En string `json:"en"`
}

// ReviewPageConfidence is the confidence verdict and flagged blocks of a single page.
// Status is one of disabled, none, judging, not_applicable or ready.
type ReviewPageConfidence struct {
	Status           string      `json:"status"`
	Confidence       *float64    `json:"confidence"`
	DocumentModified bool        `json:"documentModified"`
	Summary          *ReviewText `json:"summary"`
	Issues           []struct {
		Severity   string     `json:"severity"`
		Category   string     `json:"category"`
		Hint       ReviewText `json:"hint"`
		ChildIndex *int64     `json:"childIndex"`
		Tag        *string    `json:"tag"`
	} `json:"issues"`
	Raw json.RawMessage `json:"-"`
}

// ReviewRejudge is the result of a rejudge request. Enqueued false means there was nothing to judge or judging is already in progress.
type ReviewRejudge struct {
	Enqueued    bool            `json:"enqueued"`
	Judging     bool            `json:"judging"`
	TargetCount int64           `json:"targetCount"`
	Raw         json.RawMessage `json:"-"`
}

// ReviewAction is a single review history entry of a page.
type ReviewAction struct {
	ID        int64   `json:"id"`
	ActorID   string  `json:"actorId"`
	Action    string  `json:"action"`
	Comment   *string `json:"comment"`
	CreatedAt string  `json:"createdAt"`
}

// ReviewActions is the history list. Empty when only the latest was asked for and there is none.
type ReviewActions struct {
	Items []ReviewAction
	Raw   json.RawMessage
}

// ReviewWrite is the result of a single write. LockVersion is returned only for draft and submit.
type ReviewWrite struct {
	Success     bool            `json:"success"`
	LockVersion *int64          `json:"lockVersion"`
	Raw         json.RawMessage `json:"-"`
}

// ReviewBulkWrite is the result of a bulk write. Bulk submit omits pages that are already DONE.
type ReviewBulkWrite struct {
	Results []struct {
		PageNum int64 `json:"pageNum"`
		Success bool  `json:"success"`
	} `json:"results"`
	Raw json.RawMessage `json:"-"`
}

// ReviewPageInput is the single-write body. XML and Comment are not sent when empty.
type ReviewPageInput struct {
	LockVersion int64  `json:"lockVersion"`
	XMLContent  string `json:"xmlContent,omitempty"`
	Comment     string `json:"comment,omitempty"`
}

func reviewPagesPath(projectID string, projectDocumentID int64, suffix string) string {
	return projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+"/pages"+suffix)
}

func reviewPagePath(projectID string, projectDocumentID, pageNum int64, suffix string) string {
	return reviewPagesPath(projectID, projectDocumentID, "/"+strconv.FormatInt(pageNum, 10)+suffix)
}

// GetPendingTasks returns review work assigned to the API key user. Independent of project.
func (c *Client) GetPendingTasks(ctx context.Context) (*PendingTasks, error) {
	var out PendingTasks
	if err := c.getRaw(ctx, "/api/v1/users/me/pending-tasks", opPendingTasks, &out.Projects, &out.Raw, "pending tasks"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListReviewPages lists a document's pages. For converted documents without page rows, the server creates them now.
func (c *Client) ListReviewPages(ctx context.Context, projectID string, projectDocumentID int64) (*ReviewPages, error) {
	var out ReviewPages
	if err := c.getRaw(ctx, reviewPagesPath(projectID, projectDocumentID, ""), opReviewPages, &out, &out.Raw, "page list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetReviewPageStats returns the number of pages per status for a document.
func (c *Client) GetReviewPageStats(ctx context.Context, projectID string, projectDocumentID int64) (*ReviewPageStats, error) {
	var out ReviewPageStats
	if err := c.getRaw(ctx, reviewPagesPath(projectID, projectDocumentID, "/stats"), opReviewPageStats, &out, &out.Raw, "page stats"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetReviewPage returns a single page's metadata. The server wraps it in {result:{...}} and Raw keeps the wrapper.
func (c *Client) GetReviewPage(ctx context.Context, projectID string, projectDocumentID, pageNum int64) (*ReviewPageDetail, error) {
	body, err := c.getOp(ctx, reviewPagePath(projectID, projectDocumentID, pageNum, ""), opReviewPage)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Result *ReviewPageDetail `json:"result"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil || wrap.Result == nil {
		return nil, fmt.Errorf("failed to parse page response: result is missing")
	}
	wrap.Result.Raw = body
	return wrap.Result, nil
}

// reviewXMLPath is the shape of the download path the server returns. Other paths are not followed.
var reviewXMLPath = regexp.MustCompile(`^/api/v1/files/[0-9]{1,10}/download$`)

// maxReviewXMLBytes is the size limit of a single page XML.
const maxReviewXMLBytes = 64 << 20

// DownloadReviewPageXML takes the xml_path from GetReviewPage and writes it to w.
func (c *Client) DownloadReviewPageXML(ctx context.Context, xmlPath string, w io.Writer) error {
	if !reviewXMLPath.MatchString(xmlPath) {
		return fmt.Errorf("the XML path from the server is not in the expected shape: %q", xmlPath)
	}
	short, cancel := c.shortCtx(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(short, http.MethodGet, c.baseURL+xmlPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/xml, */*")
	resp, err := c.do(req, opReviewPageXML)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return copyCapped(w, resp.Body, maxReviewXMLBytes)
}

// GetReviewConfidenceStatus returns whether judging is in progress for the document and the per-page confidence.
func (c *Client) GetReviewConfidenceStatus(ctx context.Context, projectID string, projectDocumentID int64) (*ReviewConfidenceStatus, error) {
	var out ReviewConfidenceStatus
	if err := c.getRaw(ctx, reviewPagesPath(projectID, projectDocumentID, "/ai-confidence-status"), opReviewConfidence, &out, &out.Raw, "AI confidence status"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetReviewPageConfidence returns a single page's verdict and flagged blocks.
func (c *Client) GetReviewPageConfidence(ctx context.Context, projectID string, projectDocumentID, pageNum int64) (*ReviewPageConfidence, error) {
	var out ReviewPageConfidence
	if err := c.getRaw(ctx, reviewPagePath(projectID, projectDocumentID, pageNum, "/ai-confidence"), opReviewPageConfidence, &out, &out.Raw, "page AI confidence"); err != nil {
		return nil, err
	}
	return &out, nil
}

// RejudgeReviewConfidence rejudges only pages without a verdict. It costs LLM usage.
func (c *Client) RejudgeReviewConfidence(ctx context.Context, projectID string, projectDocumentID int64) (*ReviewRejudge, error) {
	body, err := c.postJSON(ctx, reviewPagesPath(projectID, projectDocumentID, "/ai-confidence/rejudge"), opReviewRejudge, nil)
	if err != nil {
		return nil, err
	}
	var out ReviewRejudge
	if err := parseRaw(body, &out, &out.Raw, "rejudge response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetReviewHistory returns a page's submit/reject history. If latest is SUBMIT_REVIEW or REJECT, only the latest of that kind is requested.
func (c *Client) GetReviewHistory(ctx context.Context, projectID string, projectDocumentID, pageNum int64, latest string) (*ReviewActions, error) {
	if latest == "" {
		var out ReviewActions
		if err := c.getRaw(ctx, reviewPagePath(projectID, projectDocumentID, pageNum, "/action-history"), opReviewHistory, &out.Items, &out.Raw, "review history"); err != nil {
			return nil, err
		}
		return &out, nil
	}
	path := withQuery(reviewPagePath(projectID, projectDocumentID, pageNum, "/latest-action"), url.Values{"type": {latest}})
	body, err := c.getOp(ctx, path, opReviewHistory)
	if err != nil {
		return nil, err
	}
	out := ReviewActions{Raw: body}
	// The server returns null or an empty body when there is none.
	if t := bytes.TrimSpace(body); len(t) == 0 || string(t) == "null" {
		out.Raw = json.RawMessage("null")
		return &out, nil
	}
	var a ReviewAction
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, fmt.Errorf("failed to parse review history: %w", err)
	}
	out.Items = []ReviewAction{a}
	return &out, nil
}

// WriteReviewPage saves a draft of, submits, approves or rejects a single page.
func (c *Client) WriteReviewPage(ctx context.Context, projectID string, projectDocumentID, pageNum int64, action string, in ReviewPageInput) (*ReviewWrite, error) {
	body, err := c.patchJSON(ctx, reviewPagePath(projectID, projectDocumentID, pageNum, "/"+url.PathEscape(action)), opReviewWrite, in)
	if err != nil {
		return nil, err
	}
	var out ReviewWrite
	if err := parseRaw(body, &out, &out.Raw, "page "+action+" response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// WriteReviewPages submits, approves or rejects several pages at once. The server handles it in one transaction,
// so if any fails none is applied. For bulk approve the server does not save the comment.
func (c *Client) WriteReviewPages(ctx context.Context, projectID string, projectDocumentID int64, action string, pageNums []int64, comment string) (*ReviewBulkWrite, error) {
	payload := struct {
		PageNums []int64 `json:"pageNums"`
		Comment  string  `json:"comment,omitempty"`
	}{pageNums, comment}
	body, err := c.patchJSON(ctx, reviewPagesPath(projectID, projectDocumentID, "/"+url.PathEscape(action)), opReviewWriteBulk, payload)
	if err != nil {
		return nil, err
	}
	var out ReviewBulkWrite
	if err := parseRaw(body, &out, &out.Raw, "bulk "+action+" response"); err != nil {
		return nil, err
	}
	return &out, nil
}
