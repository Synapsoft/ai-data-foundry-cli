package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

const (
	opListAssignments   = "GET /projects/{id}/documents/{projectDocumentId}/assignments"
	opAssignPages       = "POST /projects/{id}/documents/{projectDocumentId}/assignments/pages/{pageNum}|bulk"
	opUpdateAssignments = "PATCH /projects/{id}/documents/{projectDocumentId}/assignments/pages/{pageNum}|bulk"
	opReplaceAssignment = "POST /projects/{id}/documents/{projectDocumentId}/assignments/bulk/replace"
	opApplyAssignments  = "POST /projects/{id}/documents/{projectDocumentId}/assignments/bulk/apply"
)

// Assignment writes reject admin checks, document review being enabled, and the assignee's data access all with 403. The body cannot tell them apart.
const (
	assignForbidden = "Not assigned (403): the API key user must be a project admin (check with aidf project access). " +
		"If you are an admin, check that review is enabled for the document and the assignee can access its folder and category (check with aidf review assignees)"
	assignBadRequest = "Invalid assignment request (400): the reviewer and approver must be different people"
	assignNotFound   = "Not assigned (404): the document or page does not exist, the assignee is not a project member (check with aidf project members), or the API key user is not a member of the project"
)

func init() {
	routeTexts[opListAssignments] = routeText{
		notFound: "Document not found (404): check that projectDocumentId is a document id in the project and the API key user is a project member who can see the document",
	}
	routeTexts[opAssignPages] = routeText{
		badRequest: assignBadRequest,
		forbidden:  assignForbidden,
		notFound:   assignNotFound,
		conflict:   "Nothing was assigned because some pages are already assigned (409): to change them use aidf assign update or aidf assign replace",
	}
	routeTexts[opUpdateAssignments] = routeText{
		badRequest: assignBadRequest,
		forbidden:  assignForbidden,
		notFound:   "Not changed (404): the document or page does not exist, some pages have no assignment (assign them first with aidf assign set), the assignee is not a project member, or the API key user is not a member of the project.",
	}
	routeTexts[opReplaceAssignment] = routeText{badRequest: assignBadRequest, forbidden: assignForbidden, notFound: assignNotFound}
	routeTexts[opApplyAssignments] = routeText{badRequest: assignBadRequest, forbidden: assignForbidden, notFound: assignNotFound}
}

// Assignment is a single page's assignment. PageNum and State are only in list responses; write responses only have PageID.
type Assignment struct {
	PageID     int64   `json:"pageId"`
	PageNum    *int64  `json:"pageNum,omitempty"`
	State      string  `json:"state,omitempty"`
	ReviewerID *string `json:"reviewerId"`
	ApproverID *string `json:"approverId"`
	UpdatedAt  string  `json:"updatedAt"`
}

// Assignments is an assignment list or write result. Raw is the server response as is (a single object for single writes).
type Assignments struct {
	Items []Assignment
	Raw   json.RawMessage
}

// AssignmentItem is a per-page assignment sent to bulk/apply. A nil ApproverID clears the approver.
type AssignmentItem struct {
	PageNum    int64   `json:"pageNum"`
	ReviewerID string  `json:"reviewerId"`
	ApproverID *string `json:"approverId,omitempty"`
}

// AppliedAssignments is the bulk/apply result. Saved counts pages including unchanged ones.
type AppliedAssignments struct {
	Saved int64           `json:"saved"`
	Raw   json.RawMessage `json:"-"`
}

func assignPath(projectID string, projectDocumentID int64, suffix string) string {
	return projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+"/assignments"+suffix)
}

// assignPagePath is pages/{n} for one page and the bulk path for several. pageNums go in the body only for several.
func assignPagePath(pages []int64) (string, bool) {
	if len(pages) == 1 {
		return "/pages/" + strconv.FormatInt(pages[0], 10), false
	}
	return "/bulk", true
}

// ListAssignments lists a document's per-page assignments. If role is reviewer or approver, only pages where the API key user has that role.
func (c *Client) ListAssignments(ctx context.Context, projectID string, projectDocumentID int64, role string) (*Assignments, error) {
	path := assignPath(projectID, projectDocumentID, "")
	if role != "" {
		path += "?role=" + role
	}
	var out Assignments
	if err := c.getRaw(ctx, path, opListAssignments, &out.Items, &out.Raw, "assignment list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// AssignPages assigns a reviewer and approver to unassigned pages. If any page is already assigned, the server returns 409 and assigns none.
func (c *Client) AssignPages(ctx context.Context, projectID string, projectDocumentID int64, pages []int64, reviewerID, approverID string) (*Assignments, error) {
	suffix, bulk := assignPagePath(pages)
	body := map[string]any{"reviewerId": reviewerID, "approverId": approverID}
	if bulk {
		body["pageNums"] = pages
	}
	return c.sendAssignments(ctx, http.MethodPost, assignPath(projectID, projectDocumentID, suffix), opAssignPages, body)
}

// UpdateAssignments changes the reviewer and approver of assigned pages. nil roles are not sent, keeping current values.
func (c *Client) UpdateAssignments(ctx context.Context, projectID string, projectDocumentID int64, pages []int64, reviewerID, approverID *string) (*Assignments, error) {
	suffix, bulk := assignPagePath(pages)
	body := map[string]any{}
	if bulk {
		body["pageNums"] = pages
	}
	if reviewerID != nil {
		body["reviewerId"] = *reviewerID
	}
	if approverID != nil {
		body["approverId"] = *approverID
	}
	return c.sendAssignments(ctx, http.MethodPatch, assignPath(projectID, projectDocumentID, suffix), opUpdateAssignments, body)
}

// ReplaceAssignments overwrites page assignments. Pages without an assignment get a new one.
func (c *Client) ReplaceAssignments(ctx context.Context, projectID string, projectDocumentID int64, pages []int64, reviewerID, approverID string) (*Assignments, error) {
	body := map[string]any{"pageNums": pages, "reviewerId": reviewerID, "approverId": approverID}
	return c.sendAssignments(ctx, http.MethodPost, assignPath(projectID, projectDocumentID, "/bulk/replace"), opReplaceAssignment, body)
}

// ApplyAssignments overwrites different assignments per page at once. Assignments of pages not in the list are kept.
func (c *Client) ApplyAssignments(ctx context.Context, projectID string, projectDocumentID int64, items []AssignmentItem) (*AppliedAssignments, error) {
	body, err := c.postJSON(ctx, assignPath(projectID, projectDocumentID, "/bulk/apply"), opApplyAssignments, struct {
		Assignments []AssignmentItem `json:"assignments"`
	}{items})
	if err != nil {
		return nil, err
	}
	var out AppliedAssignments
	if err := parseRaw(body, &out, &out.Raw, "assignment save response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// sendAssignments sends an assignment write and normalizes the response to a list. Single paths return one object, bulk paths an array.
func (c *Client) sendAssignments(ctx context.Context, method, path, op string, payload any) (*Assignments, error) {
	body, err := c.sendJSON(ctx, method, path, op, payload)
	if err != nil {
		return nil, err
	}
	out := Assignments{Raw: body}
	var one Assignment
	if err := json.Unmarshal(body, &out.Items); err == nil {
		return &out, nil
	}
	if err := parseRaw(body, &one, &out.Raw, "assignment response"); err != nil {
		return nil, err
	}
	out.Items = []Assignment{one}
	return &out, nil
}
