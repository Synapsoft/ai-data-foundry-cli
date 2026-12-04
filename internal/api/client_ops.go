package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// MaxZipIDs is the maximum number of IDs in one bulk originals/results/analysis ZIP download request
// (same value as ArrayMaxSize of AIDF DownloadZipDto). AIDF returns 400 beyond it, so it is checked up front.
const MaxZipIDs = 50000

// ZipKind is the kind of ZIP to bulk download.
type ZipKind string

const (
	// ZipOriginals is the bundle of uploaded original files.
	ZipOriginals ZipKind = "originals"
	// ZipResults is the bundle of workflow completed (CONVERTED) results (a zip-in-zip of per-document result ZIPs).
	// Documents awaiting review have no completed result yet, so AIDF leaves them out.
	ZipResults ZipKind = "results"
	// ZipAnalysis is the bundle of ZIPs produced by the document analysis block, as is: auto-corrections applied,
	// review edits not applied, page images and .tex included. A document whose workflow is still running or
	// awaiting review is included once this run's analysis has finished. The response is the same zip-in-zip as results.
	ZipAnalysis ZipKind = "analysis"
)

// StopAllResult is the response of POST /jobs/stop-all.
type StopAllResult struct {
	StoppedCount int `json:"stoppedCount"`
}

// StopAll turns off the project's auto-run and stops all queued and processing documents.
// projectId is sent in the body, not the path (AIDF ProjectIdBodyDto).
func (c *Client) StopAll(ctx context.Context, projectID string) (*StopAllResult, error) {
	body, err := c.postJSON(ctx, "/api/v1/jobs/stop-all", opStopAll, map[string]any{
		"projectId": projectID,
	})
	if err != nil {
		return nil, err
	}
	var out StopAllResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse stop-all response: %w", err)
	}
	return &out, nil
}

// ResumeAll turns on the project's auto-run and dispatches unprocessed documents to the workflow.
// ⚠️ Side effect: sets projects.workflow_running to true so later uploads trigger automatically.
// sentCount==0 is not an error — there may be no unprocessed documents, or no active flow (KTD9).
func (c *Client) ResumeAll(ctx context.Context, projectID string) (*RunSelectedResult, error) {
	body, err := c.postJSON(ctx, "/api/v1/jobs/resume-all", opResumeAll, map[string]any{
		"projectId": projectID,
	})
	if err != nil {
		return nil, err
	}
	var out RunSelectedResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse resume-all response: %w", err)
	}
	return &out, nil
}

// DownloadZipTo downloads the originals, results or analysis output of a set of documents and folders as a single ZIP and streams it to w.
// The IDs go in the (JSON) body to avoid URL length limits. AIDF includes folders' descendants recursively.
// The body is never loaded into memory, so large downloads use constant memory; if maxBytes>0 only that
// many bytes are written and anything more is rejected with an error (maxBytes<=0 means no limit).
// The caller sets the overall deadline via ctx — it is a large transfer, so it is not bound by the short-request deadline.
// If AIDF has nothing to put in the ZIP it answers 204; nothing is written and an error wrapping ErrEmptyZip is returned.
func (c *Client) DownloadZipTo(ctx context.Context, projectID string, kind ZipKind, documentIDs, folderIDs []int64, w io.Writer, maxBytes int64) error {
	var suffix string
	switch kind {
	case ZipOriginals:
		suffix = "/documents/originals-zip"
	case ZipResults:
		suffix = "/documents/results-zip"
	case ZipAnalysis:
		suffix = "/documents/analysis-zip"
	default:
		return fmt.Errorf("unknown ZIP kind: %q (one of originals, results, analysis)", kind)
	}
	if err := ValidateZipSelection(documentIDs, folderIDs); err != nil {
		return err
	}

	// A nil slice would be sent as JSON null and AIDF's default (empty array) would not apply, so an empty array is sent.
	if documentIDs == nil {
		documentIDs = []int64{}
	}
	if folderIDs == nil {
		folderIDs = []int64{}
	}
	payload, err := json.Marshal(map[string]any{
		"documentIds": documentIDs,
		"folderIds":   folderIDs,
	})
	if err != nil {
		return err
	}

	resp, err := c.openZipStream(ctx, http.MethodPost, projectPath(projectID, suffix),
		"POST /projects/{id}"+suffix, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	// When every selected document is left out, AIDF answers 204 with no body. Saving that empty body would make
	// the ZIP signature check report a permission denial or server error, so it is told apart here.
	if resp.StatusCode == http.StatusNoContent {
		return fmt.Errorf("%w. %s", ErrEmptyZip, emptyZipHint(kind))
	}
	return copyCapped(w, resp.Body, maxBytes)
}

// ErrEmptyZip means a bulk ZIP download had no documents to include, so AIDF returned 204.
// Every selected document was left out for lacking that kind of output, or the selected folders were empty.
var ErrEmptyZip = errors.New("none of the selected documents can be included, so there is nothing to download (204)")

// emptyZipHint explains, per kind, why the ZIP was empty and what to do next.
func emptyZipHint(kind ZipKind) string {
	switch kind {
	case ZipResults:
		return "results include only documents whose workflow has finished; documents awaiting review are left out, so download their pre-review output with the analysis kind"
	case ZipAnalysis:
		return "analysis includes only documents whose analysis in this run has finished; download again after it finishes"
	default:
		return "check that the selected folders are not empty and that the documents have originals"
	}
}

// ValidateZipSelection validates a bulk ZIP download selection.
// The tool layer (pre-checking before the AIDF round trip) and the client (keeping the API contract) use the same
// function so the two layers never diverge in criteria or wording.
func ValidateZipSelection(documentIDs, folderIDs []int64) error {
	if len(documentIDs) == 0 && len(folderIDs) == 0 {
		return fmt.Errorf("at least one of document_ids or folder_ids is required")
	}
	if len(documentIDs) > MaxZipIDs || len(folderIDs) > MaxZipIDs {
		return fmt.Errorf("at most %d IDs can be given at once", MaxZipIDs)
	}
	return nil
}
