package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opReviewSummary   = "GET /projects/{id}/review/summary"
	opReviewFolders   = "GET /projects/{id}/review/folders"
	opReviewFiles     = "GET /projects/{id}/review/files"
	opReviewAssignees = "GET /projects/{id}/review/{projectDocumentId}/assignable-members"
	opReviewSettings  = "PATCH /projects/{id}/review/files/{projectDocumentId}/settings"
)

// For review status queries the server returns 404, not 403, when the user is not a project member.
const boardNotFound = "Project or folder not found (404): check that the API key user is a member of the project and that the folder exists and is visible"

func init() {
	routeTexts[opReviewSummary] = routeText{notFound: boardNotFound, badRequest: "Invalid review status query (400): --folder must be a positive integer"}
	routeTexts[opReviewFolders] = routeText{notFound: boardNotFound, badRequest: "Invalid review folder query (400): --folder must be a positive integer and --tab all, mine or my-approvals"}
	routeTexts[opReviewFiles] = routeText{notFound: boardNotFound, badRequest: "Invalid review document query (400): check the --tab, --order-by, --order and --scope values and that --offset is 0 or more"}
	routeTexts[opReviewAssignees] = routeText{notFound: "Document not found (404): check that projectDocumentId is a document id in the project and the API key user is a project member"}
	routeTexts[opReviewSettings] = routeText{
		forbidden: "No permission to change the approval step (403): only project admins can change it. Check permissions with aidf project access",
		notFound:  "Document not found (404): check that projectDocumentId is a document id in the project and the API key user is a project member",
	}
}

// ReviewSummary is the review status KPI. my* and the leading metrics are for the API key user;
// project metrics such as total* are filled only for admins and are 0 for members.
type ReviewSummary struct {
	ReviewerAssignedPages      int64           `json:"reviewerAssignedPages"`
	ApproverAssignedPages      int64           `json:"approverAssignedPages"`
	RejectedPages              int64           `json:"rejectedPages"`
	CompletionRatePercent      *float64        `json:"completionRatePercent"`
	MyTotalFiles               int64           `json:"myTotalFiles"`
	MyPendingFiles             int64           `json:"myPendingFiles"`
	TotalFiles                 int64           `json:"totalFiles"`
	PendingFiles               int64           `json:"pendingFiles"`
	TotalRejectedPages         int64           `json:"totalRejectedPages"`
	TotalCompletionRatePercent float64         `json:"totalCompletionRatePercent"`
	ReviewerAssignedTotal      int64           `json:"reviewerAssignedTotal"`
	ReviewerUnassignedPages    int64           `json:"reviewerUnassignedPages"`
	ApproverAssignedTotal      int64           `json:"approverAssignedTotal"`
	ApproverUnassignedPages    int64           `json:"approverUnassignedPages"`
	Raw                        json.RawMessage `json:"-"`
}

// ReviewFolder is a review folder row. FileCount counts review documents including subfolders.
type ReviewFolder struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	FileCount int64  `json:"fileCount"`
}

// ReviewFolders holds the direct subfolder rows of the current folder and the path from below the root to the current folder.
type ReviewFolders struct {
	Path    []ReviewFolder  `json:"path"`
	Folders []ReviewFolder  `json:"folders"`
	Raw     json.RawMessage `json:"-"`
}

// ReviewFile is a review document row. Per-status counts and progress are for the whole document.
type ReviewFile struct {
	ProjectDocumentID int64            `json:"projectDocumentId"`
	DocumentName      string           `json:"documentName"`
	TotalPages        int64            `json:"totalPages"`
	StateCounts       map[string]int64 `json:"stateCounts"`
	ProgressPercent   float64          `json:"progressPercent"`
	MyAssignedPages   int64            `json:"myAssignedPages"`
	ApprovalEnabled   bool             `json:"approvalEnabled"`
	CategoryName      *string          `json:"categoryName"`
	UpdatedAt         string           `json:"updatedAt"`
}

// ReviewFiles is one page of the review document list. Total is the total number of documents matching the same criteria.
type ReviewFiles struct {
	Items []ReviewFile    `json:"items"`
	Total int64           `json:"total"`
	Raw   json.RawMessage `json:"-"`
}

// ReviewFilesQuery is the review document list query. Empty values and nil are not sent, so server defaults apply.
type ReviewFilesQuery struct {
	Tab, Search, FolderScope, OrderBy, Order string
	FolderID, Limit, Offset                  *int64
}

// AssignableMember is a member that can be assigned to a document. Use UserID as reviewer or approver in assignment commands.
type AssignableMember struct {
	UserID       string  `json:"userId"`
	Name         *string `json:"name"`
	Role         *string `json:"role"`
	IsAdmin      bool    `json:"isAdmin"`
	RbacRoleKind string  `json:"rbacRoleKind"`
	RbacRoleName string  `json:"rbacRoleName"`
}

// AssignableMembers is the list of assignable members.
type AssignableMembers struct {
	Items []AssignableMember
	Raw   json.RawMessage
}

// ReviewSettings is the result of changing a document's review settings.
type ReviewSettings struct {
	ApprovalEnabled bool            `json:"approvalEnabled"`
	Raw             json.RawMessage `json:"-"`
}

func boardPath(projectID, suffix string) string {
	return projectPath(projectID, "/review"+suffix)
}

func boardFolderQuery(folderID *int64) url.Values {
	v := url.Values{}
	if folderID != nil {
		v.Set("folderId", strconv.FormatInt(*folderID, 10))
	}
	return v
}

// GetReviewSummary returns the review status KPI. With folderID it counts documents in that folder and its subfolders.
func (c *Client) GetReviewSummary(ctx context.Context, projectID string, folderID *int64) (*ReviewSummary, error) {
	var out ReviewSummary
	if err := c.getRaw(ctx, withQuery(boardPath(projectID, "/summary"), boardFolderQuery(folderID)), opReviewSummary, &out, &out.Raw, "review status"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListReviewFolders returns subfolder rows containing review documents. An empty tab means the server default (all).
func (c *Client) ListReviewFolders(ctx context.Context, projectID string, folderID *int64, tab string) (*ReviewFolders, error) {
	v := boardFolderQuery(folderID)
	if tab != "" {
		v.Set("tab", tab)
	}
	var out ReviewFolders
	if err := c.getRaw(ctx, withQuery(boardPath(projectID, "/folders"), v), opReviewFolders, &out, &out.Raw, "review folders"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListReviewFiles returns one page of the review document list.
func (c *Client) ListReviewFiles(ctx context.Context, projectID string, q ReviewFilesQuery) (*ReviewFiles, error) {
	v := boardFolderQuery(q.FolderID)
	for k, s := range map[string]string{"tab": q.Tab, "q": q.Search, "folderScope": q.FolderScope, "orderBy": q.OrderBy, "order": q.Order} {
		if s != "" {
			v.Set(k, s)
		}
	}
	for k, n := range map[string]*int64{"limit": q.Limit, "offset": q.Offset} {
		if n != nil {
			v.Set(k, strconv.FormatInt(*n, 10))
		}
	}
	var out ReviewFiles
	if err := c.getRaw(ctx, withQuery(boardPath(projectID, "/files"), v), opReviewFiles, &out, &out.Raw, "review document list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAssignableMembers returns ACTIVE members who can access the document's folder and category.
func (c *Client) ListAssignableMembers(ctx context.Context, projectID string, projectDocumentID int64) (*AssignableMembers, error) {
	var out AssignableMembers
	path := boardPath(projectID, "/"+strconv.FormatInt(projectDocumentID, 10)+"/assignable-members")
	if err := c.getRaw(ctx, path, opReviewAssignees, &out.Items, &out.Raw, "assignable members"); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetReviewApproval turns the document's approval (second review) step on or off. Turning it off makes the server move submitted and rejected pages back to in progress.
func (c *Client) SetReviewApproval(ctx context.Context, projectID string, projectDocumentID int64, enabled bool) (*ReviewSettings, error) {
	path := boardPath(projectID, "/files/"+strconv.FormatInt(projectDocumentID, 10)+"/settings")
	body, err := c.patchJSON(ctx, path, opReviewSettings, struct {
		ApprovalEnabled bool `json:"approvalEnabled"`
	}{enabled})
	if err != nil {
		return nil, err
	}
	var out ReviewSettings
	if err := parseRaw(body, &out, &out.Raw, "review settings response"); err != nil {
		return nil, err
	}
	return &out, nil
}
