package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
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
// AIDF serves it in two steps: POST {kind}-zip returns {ticket}, and GET {kind}-zip/{ticket} streams the ZIP.
// Older servers return the ZIP from the POST directly; both are handled. If AIDF has nothing to put in the ZIP it
// answers 204; nothing is written and an error wrapping ErrEmptyZip is returned.
func (c *Client) DownloadZipTo(ctx context.Context, projectID string, kind ZipKind, documentIDs, folderIDs []int64, w io.Writer, maxBytes int64) error {
	suffix, ok := zipSuffixes[kind]
	if !ok {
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

	// Step 1: AIDF checks permission and the selection and answers with a short-lived, single-use download ticket.
	// Servers from before the ticket flow answer this same POST with the ZIP itself. A JSON Content-Type, or a body
	// starting with '{' after optional whitespace or a BOM (a ZIP never does, and a proxy may rewrite the type),
	// means a ticket.
	resp, err := c.openZipStream(ctx, http.MethodPost, projectPath(projectID, suffix),
		"POST /projects/{id}"+suffix, "application/json, application/zip", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	// 204 has no body whatever its Content-Type says; older servers answered an empty selection that way.
	body := bufio.NewReader(resp.Body)
	head, perr := body.Peek(maxTicketSniff)
	if perr != nil && !errors.Is(perr, io.EOF) && !errors.Is(perr, bufio.ErrBufferFull) {
		// A stalled or cut body: return the read error as is so a deadline still reads as one.
		_ = resp.Body.Close()
		return perr
	}
	if resp.StatusCode == http.StatusNoContent || (!isJSONResponse(resp) && !looksLikeJSONObject(head)) {
		defer func() { _ = resp.Body.Close() }()
		return copyZipBody(resp.StatusCode, body, kind, w, maxBytes)
	}
	ticket, err := readZipTicket("POST /projects/{id}"+suffix, body)
	_ = resp.Body.Close()
	if err != nil {
		return err
	}

	// Step 2: redeem the ticket right away. It expires within a minute and works once.
	getOp := zipTicketOp(suffix)
	resp, err = c.openZipStream(ctx, http.MethodGet, projectPath(projectID, suffix+"/"+url.PathEscape(ticket)),
		getOp, "application/zip", nil)
	if err != nil {
		return redactTicket(err, ticket)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent && isJSONResponse(resp) {
		return zipTicketJSONError(getOp, resp.Body)
	}
	return copyZipBody(resp.StatusCode, resp.Body, kind, w, maxBytes)
}

// redactTicket removes the ticket from transport errors. net/http puts the full request URL, ticket included, into
// *url.Error, and that text reaches stderr and MCP errors. The error is changed in place so wrappers such as
// UnreachableError show the redacted URL too.
func redactTicket(err error, ticket string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = strings.ReplaceAll(ue.URL, ticket, "{ticket}")
	}
	return err
}

// zipTicketJSONError explains a JSON answer where the ticket download should have streamed a ZIP.
func zipTicketJSONError(op string, r io.Reader) error {
	body, _ := io.ReadAll(io.LimitReader(r, maxZipTicketBody))
	if denied := dataAccessDeniedError(op, body); denied != nil {
		return denied
	}
	return fmt.Errorf("AIDF answered the ZIP download with JSON instead of a ZIP. Check the AIDF address (base_url) and server version")
}

// maxTicketSniff is how many leading bytes are looked at to tell a ticket answer from a ZIP.
const maxTicketSniff = 16

// looksLikeJSONObject reports whether head starts with '{' once a UTF-8 BOM and whitespace are skipped.
func looksLikeJSONObject(head []byte) bool {
	head = bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n")
	return len(head) > 0 && head[0] == '{'
}

// zipSuffixes maps each kind to its route. The ticket route texts below use the same table, so a new kind
// cannot miss its expired-ticket guidance.
var zipSuffixes = map[ZipKind]string{
	ZipOriginals: "/documents/originals-zip",
	ZipResults:   "/documents/results-zip",
	ZipAnalysis:  "/documents/analysis-zip",
}

// zipTicketOp is the op label of the ticket redemption route. The ticket is a short-lived secret, so it never
// appears in the label or in messages.
func zipTicketOp(suffix string) string { return "GET /projects/{id}" + suffix + "/{ticket}" }

func init() {
	for _, suffix := range zipSuffixes {
		routeTexts[zipTicketOp(suffix)] = routeText{
			notFound: "The ZIP download ticket expired or was already used, or AIDF could not find it (404). AIDF keeps " +
				"a ticket for about a minute and accepts it once; run the download again. If it keeps failing, check that the " +
				"API key user is still a member of the project",
			forbidden: "AIDF refused the ZIP download (403): permission or the selection was checked again when the " +
				"download started. Check that the API key user can still download from this project",
		}
	}
}

// copyZipBody writes a ZIP response to w. AIDF answers 204 with no body when none of the selected documents can be
// included; that is reported as ErrEmptyZip instead of saving an empty file.
func copyZipBody(status int, body io.Reader, kind ZipKind, w io.Writer, maxBytes int64) error {
	if status == http.StatusNoContent {
		return fmt.Errorf("%w. %s", ErrEmptyZip, emptyZipHint(kind))
	}
	return copyCapped(w, body, maxBytes)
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

// maxZipTicketBody caps the ticket response read. The real body is a few dozen bytes.
const maxZipTicketBody = 64 << 10

// zipTicketPattern is the shape of a ticket (base64url today). It goes into the URL path, so anything else is rejected
// rather than sent.
var zipTicketPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// readZipTicket reads {"ticket": "..."} from the step-1 response. Body text is never copied into messages.
func readZipTicket(op string, r io.Reader) (string, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxZipTicketBody))
	if err != nil {
		return "", fmt.Errorf("failed to read the ZIP download ticket: %w", err)
	}
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")) // encoding/json rejects a BOM
	if denied := dataAccessDeniedError(op, body); denied != nil {
		return "", denied
	}
	var out struct {
		Ticket string `json:"ticket"`
	}
	if json.Unmarshal(body, &out) != nil || !zipTicketPattern.MatchString(out.Ticket) {
		return "", fmt.Errorf("AIDF answered the ZIP download request with JSON that has no download ticket. " +
			"Check the AIDF address (base_url) and server version")
	}
	return out.Ticket, nil
}

// isJSONResponse reports whether the response Content-Type is JSON (application/json or a +json type).
func isJSONResponse(resp *http.Response) bool {
	mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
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
