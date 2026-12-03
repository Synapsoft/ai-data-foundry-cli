package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opPauseDocument   = "POST /jobs/pause"
	opJobStatus       = "GET /jobs/{jobId}"
	opWorkflowRunning = "GET /jobs/workflow-status/{id}"
	opStopAll         = "POST /jobs/stop-all"
	opResumeAll       = "POST /jobs/resume-all"
	opRunSelected     = "POST /jobs/run-selected"
)

// jobs routes find the project from the project in the body or path, the document uuid, or the job number. A missing target,
// a project the key owner is not a member of, and another project's document or job all get the same 404; 403 means the member lacks permission.
const jobsEditForbidden = "No permission to change runs (403): the API key user needs flow.edit_run on the project"

func init() {
	routeTexts[opPauseDocument] = routeText{
		forbidden: jobsEditForbidden,
		notFound:  "Document not found (404): the document uuid does not exist or the API key user is not a member of the document's project",
	}
	routeTexts[opJobStatus] = routeText{
		forbidden: "No permission to view the job (403): the API key user needs ingestion.view on the project",
		notFound:  "Job not found (404): the jobId does not exist or the API key user is not a member of the job's project",
	}
	routeTexts[opWorkflowRunning] = routeText{notFound: projectNotFoundText}
	routeTexts[opStopAll] = routeText{forbidden: jobsEditForbidden, notFound: projectNotFoundText}
	routeTexts[opResumeAll] = routeText{forbidden: jobsEditForbidden, notFound: projectNotFoundText}
	routeTexts[opRunSelected] = routeText{forbidden: jobsEditForbidden, notFound: projectNotFoundText}
}

// PausedDocument is the result of stopping a document. DocumentID is documents.id.
type PausedDocument struct {
	DocumentID int64           `json:"documentId"`
	Success    bool            `json:"success"`
	Raw        json.RawMessage `json:"-"`
}

// WorkerJob is a single job in the jobs table (worker tasks such as upload storage and analysis). Different from workflow runs.
type WorkerJob struct {
	ID          int64   `json:"id"`
	FeatureName string  `json:"featureName"`
	Status      string  `json:"status"`
	Description *string `json:"description"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
	StartedAt   *string `json:"startedAt"`
	CompletedAt *string `json:"completedAt"`
	ErrorData   *struct {
		Code string `json:"code"`
	} `json:"errorData"`
	Raw json.RawMessage `json:"-"`
}

// WorkflowStatus is the project's auto-run status. The server counts ProcessingCount in 10-second buckets.
type WorkflowStatus struct {
	IsRunning       bool            `json:"isRunning"`
	ProcessingCount int64           `json:"processingCount"`
	LastRunAt       *string         `json:"lastRunAt"`
	Raw             json.RawMessage `json:"-"`
}

// PauseDocument stops a single document's run. The body field is named documentId but the value is the document uuid.
// Regardless of current state, the server sets it to STOPPED, removes queued jobs and sends a cancel if running.
func (c *Client) PauseDocument(ctx context.Context, documentUUID string) (*PausedDocument, error) {
	body, err := c.postJSON(ctx, "/api/v1/jobs/pause", opPauseDocument, map[string]string{"documentId": documentUUID})
	if err != nil {
		return nil, err
	}
	var out PausedDocument
	if err := parseRaw(body, &out, &out.Raw, "document stop response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWorkerJob returns a single job's status. Errors carry only the code.
func (c *Client) GetWorkerJob(ctx context.Context, jobID int64) (*WorkerJob, error) {
	var out WorkerJob
	if err := c.getRaw(ctx, "/api/v1/jobs/"+strconv.FormatInt(jobID, 10), opJobStatus, &out, &out.Raw, "job status"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWorkflowStatus returns whether the project auto-runs and the number of documents processing.
func (c *Client) GetWorkflowStatus(ctx context.Context, projectID string) (*WorkflowStatus, error) {
	var out WorkflowStatus
	path := "/api/v1/jobs/workflow-status/" + url.PathEscape(projectID)
	if err := c.getRaw(ctx, path, opWorkflowRunning, &out, &out.Raw, "workflow run status"); err != nil {
		return nil, err
	}
	return &out, nil
}
