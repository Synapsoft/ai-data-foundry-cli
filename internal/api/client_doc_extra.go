package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

const (
	opDocumentSummary       = "GET /projects/{id}/documents/summary"
	opDocumentDetail        = "GET /projects/{id}/documents/{uuid}/detail"
	opDocumentTrace         = "GET /projects/{id}/documents/{projectDocumentId}/trace"
	opRenameDocument        = "PATCH /documents/{id}/rename"
	opRemoveProjectDocument = "DELETE /projects/{id}/documents/{projectDocumentId}"
	opDocumentPages         = "GET /projects/{id}/documents/{projectDocumentId}/download"
	opUploadLimits          = "GET /documents/upload-limits"
)

// Document trace failure codes (getDocumentTrace on the server).
const (
	CodeTraceNotAvailable        = "TRACE_NOT_AVAILABLE"
	CodeTraceNotReady            = "TRACE_NOT_READY"
	CodeTraceUpstreamUnavailable = "TRACE_UPSTREAM_UNAVAILABLE"
)

func init() {
	routeTexts[opDocumentTrace] = routeText{
		notFound:   "Project or document not found (404): check that the project exists and the API key user is a member, that projectDocumentId is a document id in the project (the ID in aidf documents), and that you can access the document's folder and category",
		badGateway: "Could not fetch the run record (502): the trace is not stored yet or the log server is unreachable. Try again shortly",
		codes: map[string]string{
			CodeTraceNotAvailable:        "The document has never run, so there is no run record (404 TRACE_NOT_AVAILABLE)",
			CodeTraceNotReady:            "The run record is not stored on the log server yet (502 TRACE_NOT_READY): try again shortly",
			CodeTraceUpstreamUnavailable: "Could not fetch the run record because the log server is unreachable (502 TRACE_UPSTREAM_UNAVAILABLE): try again shortly",
		},
	}
}

// ErrNoPages means the page download returned 204 (no pages). This happens for documents not analyzed yet.
var ErrNoPages = errors.New("the document has no pages yet, so there is nothing to download (204). Download again after processing finishes")

// DocumentSummaryItem is a recent upload or recent result item in the summary. Same shape as a document list item.
type DocumentSummaryItem struct {
	ID           int64   `json:"id"`
	DocumentID   int64   `json:"documentId"`
	DocumentName string  `json:"documentName"`
	DocumentUUID string  `json:"documentUuid"`
	FlowStatus   *string `json:"flowStatus"`
	CreatedAt    string  `json:"createdAt"`
	LastRunAt    *string `json:"lastRunAt"`
}

// DocumentSummary is the project document summary.
type DocumentSummary struct {
	Total                int64                 `json:"total"`
	CompletedCurrent     int64                 `json:"completedCurrent"`
	HasStartedProcessing bool                  `json:"hasStartedProcessing"`
	RecentUploads        []DocumentSummaryItem `json:"recentUploads"`
	RecentResults        []DocumentSummaryItem `json:"recentResults"`
	Raw                  json.RawMessage       `json:"-"`
}

// FolderPathPart is one segment of a document's folder path. Parent folders you cannot see are omitted.
type FolderPathPart struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// DocumentDetail is a single document's run information. It has no run log.
type DocumentDetail struct {
	ProjectDocumentID int64             `json:"projectDocumentId"`
	DocumentUUID      string            `json:"documentUuid"`
	Name              string            `json:"name"`
	DocumentType      string            `json:"documentType"`
	PageCount         *int64            `json:"pageCount"`
	Status            string            `json:"status"`
	FlowStatus        *string           `json:"flowStatus"`
	UploadedAt        string            `json:"uploadedAt"`
	AddedAt           string            `json:"addedAt"`
	LastRunAt         *string           `json:"lastRunAt"`
	LangflowFlowID    *string           `json:"langflowFlowId"`
	LangflowRunID     *string           `json:"langflowRunId"`
	FlowVersionID     *string           `json:"flowVersionId"`
	FailureStage      *string           `json:"failureStage"`
	FailureCode       *string           `json:"failureCode"`
	FailureSummary    *string           `json:"failureSummary"`
	FlowErrorMessage  *string           `json:"flowErrorMessage"`
	ExternalIDs       map[string]string `json:"externalIds"`
	FolderPath        []FolderPathPart  `json:"folderPath"`
	Raw               json.RawMessage   `json:"-"`
}

// TraceSpan is a single step of a run record. Child steps are nested in Children.
type TraceSpan struct {
	Name      string      `json:"name"`
	Type      string      `json:"type"`
	Status    string      `json:"status"`
	LatencyMs *int64      `json:"latencyMs"`
	Error     *string     `json:"error"`
	Children  []TraceSpan `json:"children"`
}

// DocumentTrace is the document's last run record (Langflow trace).
type DocumentTrace struct {
	ID                string          `json:"id"`
	Status            string          `json:"status"`
	StartTime         *string         `json:"startTime"`
	TotalLatencyMs    *int64          `json:"totalLatencyMs"`
	FlowVersionNumber *int            `json:"flowVersionNumber"`
	Spans             []TraceSpan     `json:"spans"`
	Raw               json.RawMessage `json:"-"`
}

// DocumentRenamed is the result of a rename.
type DocumentRenamed struct {
	ID   int64           `json:"id"`
	Name string          `json:"name"`
	Raw  json.RawMessage `json:"-"`
}

// UploadLimits is the maximum upload size (bytes).
type UploadLimits struct {
	MaxFileSize int64           `json:"maxFileSize"`
	Raw         json.RawMessage `json:"-"`
}

func projectDocumentPath(projectID string, projectDocumentID int64, suffix string) string {
	return projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+suffix)
}

// GetDocumentSummary returns the project document summary. Without permission the server returns 200 {dataAccessDenied}, which is turned into a permission error.
func (c *Client) GetDocumentSummary(ctx context.Context, projectID string) (*DocumentSummary, error) {
	body, err := c.getGated(ctx, projectPath(projectID, "/documents/summary"), opDocumentSummary)
	if err != nil {
		return nil, err
	}
	var out DocumentSummary
	if err := parseRaw(body, &out, &out.Raw, "document summary"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDocumentDetail returns details by document uuid. Missing, other project and no permission all return 404.
func (c *Client) GetDocumentDetail(ctx context.Context, projectID, documentUUID string) (*DocumentDetail, error) {
	var out DocumentDetail
	path := projectPath(projectID, "/documents/"+url.PathEscape(documentUUID)+"/detail")
	if err := c.getRaw(ctx, path, opDocumentDetail, &out, &out.Raw, "document details"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetDocumentTrace returns the trace of the document's last run. 404 if it never ran, 502 if the trace is not ready yet.
func (c *Client) GetDocumentTrace(ctx context.Context, projectID string, projectDocumentID int64) (*DocumentTrace, error) {
	var out DocumentTrace
	if err := c.getRaw(ctx, projectDocumentPath(projectID, projectDocumentID, "/trace"), opDocumentTrace, &out, &out.Raw, "document run record"); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenameDocument renames a document by documents.id. The path is not project-scoped.
func (c *Client) RenameDocument(ctx context.Context, documentID int64, name string) (*DocumentRenamed, error) {
	path := "/api/v1/documents/" + strconv.FormatInt(documentID, 10) + "/rename"
	body, err := c.patchJSON(ctx, path, opRenameDocument, map[string]string{"name": name})
	if err != nil {
		return nil, err
	}
	var out DocumentRenamed
	if err := parseRaw(body, &out, &out.Raw, "document rename response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveProjectDocument removes a document from the project (soft-deletes project_documents).
// ⚠️ The path name is documentId, but the server looks it up by project_documents.id. The original document and file remain.
func (c *Client) RemoveProjectDocument(ctx context.Context, projectID string, projectDocumentID int64) (json.RawMessage, error) {
	return c.deleteJSON(ctx, projectDocumentPath(projectID, projectDocumentID, ""), opRemoveProjectDocument)
}

// DownloadDocumentPagesTo streams a ZIP of the latest version of each page (excluding rejected) to w and returns the bytes written.
// An empty typ means the server default (all). If there are no pages the server returns 204 and ErrNoPages is returned.
func (c *Client) DownloadDocumentPagesTo(ctx context.Context, projectID string, projectDocumentID int64, typ string, w io.Writer, maxBytes int64) (int64, error) {
	v := url.Values{}
	if typ != "" {
		v.Set("type", typ)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+withQuery(projectDocumentPath(projectID, projectDocumentID, "/download"), v), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/zip")
	resp, err := c.do(req, opDocumentPages)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNoContent {
		return 0, ErrNoPages
	}
	cw := &countingWriter{w: w}
	err = copyCapped(cw, resp.Body, maxBytes)
	return cw.n, err
}

// GetUploadLimits returns the maximum file size used by upload validation.
func (c *Client) GetUploadLimits(ctx context.Context) (*UploadLimits, error) {
	var out UploadLimits
	if err := c.getRaw(ctx, "/api/v1/documents/upload-limits", opUploadLimits, &out, &out.Raw, "upload limits"); err != nil {
		return nil, err
	}
	return &out, nil
}
