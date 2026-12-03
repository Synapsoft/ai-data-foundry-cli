package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// Error labels of test run routes. classifyHTTPError picks per-route messages by these labels.
const (
	opStartTestRun = "POST /external/flows/{id}/test-runs"
	opTestRun      = "GET /external/flows/{id}/test-runs/{runId}"
	opStopTestRun  = "POST /external/flows/{id}/test-runs/{runId}/stop"
)

// TestRun is a single test run. RunID is the same as the run record (trace) id.
// Document is the document in the "test" folder the run uses (if an existing document was chosen, it is a copy with a different uuid).
type TestRun struct {
	RunID     string          `json:"runId"`
	FlowID    string          `json:"flowId"`
	Status    string          `json:"status"`
	Document  TestRunDocument `json:"document"`
	LastRunAt *string         `json:"lastRunAt"`
}

// TestRunDocument is the document a test run uses.
type TestRunDocument struct {
	DocumentUUID      string `json:"documentUuid"`
	ProjectDocumentID int64  `json:"projectDocumentId"`
	Name              string `json:"name"`
}

// StartTestRunFile uploads a file and starts a test run. The file is streamed.
// Sending the same request again would create another test document, so it is not retried.
func (c *Client) StartTestRunFile(ctx context.Context, flowID, path string) (*TestRun, error) {
	body, err := c.postFile(ctx, flowPath(flowID, "/test-runs"), opStartTestRun, path)
	if err != nil {
		return nil, err
	}
	return parseStartedTestRun(body)
}

// StartTestRunDocument starts a test run with an existing document in the same project. The original document is not changed.
// Sending the same request again would create another copy, so it is not retried.
func (c *Client) StartTestRunDocument(ctx context.Context, flowID, documentUUID string) (*TestRun, error) {
	body, err := c.postJSON(ctx, flowPath(flowID, "/test-runs"), opStartTestRun, map[string]string{"documentUuid": documentUUID})
	if err != nil {
		return nil, err
	}
	return parseStartedTestRun(body)
}

func parseStartedTestRun(body []byte) (*TestRun, error) {
	run, err := parseTestRun(body)
	if err != nil {
		return nil, err
	}
	if run.RunID == "" {
		return nil, fmt.Errorf("invalid test run start response (missing runId)")
	}
	return run, nil
}

// GetTestRun returns the current state of a test run.
func (c *Client) GetTestRun(ctx context.Context, flowID, runID string) (*TestRun, error) {
	body, err := c.getOp(ctx, testRunPath(flowID, runID, ""), opTestRun)
	if err != nil {
		return nil, err
	}
	return parseTestRun(body)
}

// StopTestRun stops a queued or running test run. Already finished runs are left alone and their current state returned.
func (c *Client) StopTestRun(ctx context.Context, flowID, runID string) (*TestRun, error) {
	body, err := c.postJSON(ctx, testRunPath(flowID, runID, "/stop"), opStopTestRun, nil)
	if err != nil {
		return nil, err
	}
	return parseTestRun(body)
}

func parseTestRun(body []byte) (*TestRun, error) {
	var out TestRun
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse test run response: %w", err)
	}
	return &out, nil
}

func testRunPath(flowID, runID, suffix string) string {
	return flowPath(flowID, "/test-runs/"+url.PathEscape(runID)+suffix)
}
