package api

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strconv"
)

const (
	opStartBatchJob   = "POST /projects/{id}/batch-jobs"
	opListBatchJobs   = "GET /projects/{id}/batch-jobs"
	opBatchJob        = "GET /projects/{id}/batch-jobs/{jobId}"
	opBatchJobResults = "GET /projects/{id}/batch-jobs/{jobId}/results"
	opBatchJobResult  = "GET /projects/{id}/batch-jobs/{jobId}/results/{name}"
	opCancelBatchJob  = "POST /projects/{id}/batch-jobs/{jobId}/cancel"
)

// CodeConfirmCountMismatch is the 400 reason of starting a batch job. The body's currentCount holds the selection's current count.
const CodeConfirmCountMismatch = "CONFIRM_COUNT_MISMATCH"

// JobError is the reason a batch job or selection ended in failure.
type JobError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BatchJob is a batch job handle. InFlightCount and Settled exist only for a single rerun job query and are nil otherwise.
type BatchJob struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Status         string  `json:"status"`
	SelectionID    *string `json:"selectionId"`
	TotalCount     int64   `json:"totalCount"`
	ProcessedCount int64   `json:"processedCount"`
	OutcomeCounts  struct {
		Sent    int64 `json:"sent"`
		Failed  int64 `json:"failed"`
		Skipped int64 `json:"skipped"`
	} `json:"outcomeCounts"`
	SkipBreakdown   map[string]int64 `json:"skipBreakdown"`
	CancelRequested bool             `json:"cancelRequested"`
	InFlightCount   *int64           `json:"inFlightCount"`
	Settled         *bool            `json:"settled"`
	Error           *JobError        `json:"error"`
	CreatedAt       string           `json:"createdAt"`
	StartedAt       *string          `json:"startedAt"`
	CompletedAt     *string          `json:"completedAt"`
	Raw             json.RawMessage  `json:"-"`
}

// BatchJobStart is the batch job start body. The server only accepts the fields of each kind (others are 400), so nil is not sent.
type BatchJobStart struct {
	Kind                string  `json:"kind"`
	SelectionSetID      string  `json:"selectionSetId,omitempty"`
	ConfirmCount        *int64  `json:"confirmCount,omitempty"`
	AllowUnknownVersion *bool   `json:"allowUnknownVersion,omitempty"`
	TargetFolderID      *int64  `json:"targetFolderId,omitempty"`
	TargetPath          *string `json:"targetPath,omitempty"`
	CreatePath          *bool   `json:"createPath,omitempty"`
}

// BatchJobPage is one page of the batch job list.
type BatchJobPage struct {
	Items      []BatchJob      `json:"items"`
	NextCursor *string         `json:"nextCursor"`
	HasMore    bool            `json:"hasMore"`
	Raw        json.RawMessage `json:"-"`
}

// BatchJobResultFile is a single result file. Name is used as is for downloading. PartNo exists only for bundle parts.
type BatchJobResultFile struct {
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	ContentType   string `json:"contentType"`
	PartNo        *int   `json:"partNo"`
	DocumentCount int64  `json:"documentCount"`
}

// BatchJobResults is the result file list.
type BatchJobResults struct {
	Items []BatchJobResultFile `json:"items"`
	Raw   json.RawMessage      `json:"-"`
}

func batchJobPath(projectID, jobID, suffix string) string {
	p := "/batch-jobs"
	if jobID != "" {
		p += "/" + url.PathEscape(jobID)
	}
	return projectPath(projectID, p+suffix)
}

// pageQuery is the cursor/limit query. Empty values are not sent.
func pageQuery(cursor string, limit int) url.Values {
	v := url.Values{}
	if cursor != "" {
		v.Set("cursor", cursor)
	}
	if limit > 0 {
		v.Set("limit", strconv.Itoa(limit))
	}
	return v
}

// StartBatchJob starts a batch job. The response is a queued handle. Sending the same request again would create another job, so it is not retried.
func (c *Client) StartBatchJob(ctx context.Context, projectID string, start BatchJobStart) (*BatchJob, error) {
	body, err := c.postJSON(ctx, batchJobPath(projectID, "", ""), opStartBatchJob, start)
	if err != nil {
		return nil, err
	}
	var out BatchJob
	if err := parseRaw(body, &out, &out.Raw, "batch job start response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBatchJobs returns one page of the batch job list (most recent first).
func (c *Client) ListBatchJobs(ctx context.Context, projectID, cursor string, limit int) (*BatchJobPage, error) {
	var out BatchJobPage
	path := withQuery(batchJobPath(projectID, "", ""), pageQuery(cursor, limit))
	if err := c.getRaw(ctx, path, opListBatchJobs, &out, &out.Raw, "batch job list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetBatchJob returns a single batch job's status and counts.
func (c *Client) GetBatchJob(ctx context.Context, projectID, jobID string) (*BatchJob, error) {
	var out BatchJob
	if err := c.getRaw(ctx, batchJobPath(projectID, jobID, ""), opBatchJob, &out, &out.Raw, "batch job"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBatchJobResults lists result files. While running, the files uploaded so far.
func (c *Client) ListBatchJobResults(ctx context.Context, projectID, jobID string) (*BatchJobResults, error) {
	var out BatchJobResults
	if err := c.getRaw(ctx, batchJobPath(projectID, jobID, "/results"), opBatchJobResults, &out, &out.Raw, "result file list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelBatchJob cancels a batch job. If running, it stops after finishing the current chunk.
func (c *Client) CancelBatchJob(ctx context.Context, projectID, jobID string) (*BatchJob, error) {
	body, err := c.postJSON(ctx, batchJobPath(projectID, jobID, "/cancel"), opCancelBatchJob, nil)
	if err != nil {
		return nil, err
	}
	var out BatchJob
	if err := parseRaw(body, &out, &out.Raw, "batch job cancel response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadBatchJobResultTo streams a single result file to w and returns the bytes written (downloadTo rules).
func (c *Client) DownloadBatchJobResultTo(ctx context.Context, projectID, jobID, name string, w io.Writer, maxBytes int64) (int64, error) {
	_, n, err := c.downloadTo(ctx, batchJobPath(projectID, jobID, "/results/"+url.PathEscape(name)), opBatchJobResult, w, maxBytes)
	return n, err
}
