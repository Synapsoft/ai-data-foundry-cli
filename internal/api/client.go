// Package api is a client for the AIDF backend public REST API (/api/v1).
// It authenticates only with an API key (Bearer) and calls only documented external endpoints (PRD §7).
package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// Project is a project the key's user owns. ID is the publicId used in other endpoint paths.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Client is the AIDF REST client. baseURL is the host root without /api/v1.
type Client struct {
	baseURL     string
	baseSource  string // where baseURL came from. Used only in connection failure hints
	apiKey      string
	http        *http.Client
	httpTimeout time.Duration // per-call deadline for short requests (list/status/run)
	userAgent   string
}

// UserAgent is sent so AIDF can tell callers apart. surface is "cli" or "mcp".
func UserAgent(version, surface string) string {
	return fmt.Sprintf("aidf/%s (%s/%s; %s)", version, runtime.GOOS, runtime.GOARCH, surface)
}

// SetUserAgent sets the User-Agent for all later requests. Each binary's main calls it once.
func (c *Client) SetUserAgent(ua string) { c.userAgent = ua }

// SetBaseURLSource records where the address came from ("flag", "env", "file", "default"). Shown in connection failure hints.
func (c *Client) SetBaseURLSource(src string) { c.baseSource = src }

// New creates an AIDF client. timeout is the per-call deadline for short requests
// (list, status, run). Large transfers such as upload and export are not bound by it and follow the
// parent context's lifetime (KTD10). So http.Client.Timeout (global) is not set.
func New(baseURL, apiKey string, timeout time.Duration, insecureSkipVerify bool) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecureSkipVerify {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // development option
	}
	return &Client{
		baseURL:     baseURL,
		apiKey:      apiKey,
		http:        &http.Client{Transport: tr, CheckRedirect: sameOriginRedirects(baseURL)},
		httpTimeout: timeout,
	}
}

// maxRedirects matches net/http's default limit.
const maxRedirects = 10

// sameOriginRedirects follows a redirect only when its scheme, host and port all match base_url.
// Every request carries the API key, and net/http re-sends Authorization to the same host name on another port
// and on a downgrade from https to http. Refusing those redirects (instead of stripping the header) keeps the key
// on base_url and also keeps a foreign 200 (a login page, say) from being saved as a result.
func sameOriginRedirects(baseURL string) func(*http.Request, []*http.Request) error {
	base, perr := url.Parse(baseURL)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		if perr != nil || !sameOrigin(base, req.URL) {
			return fmt.Errorf("refused to follow a redirect to %s: aidf sends the API key only to base_url (%s). Check base_url", origin(req.URL), origin(base))
		}
		return nil
	}
}

// sameOrigin compares scheme, host name (case-insensitive) and port, filling in the scheme's default port.
func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

// origin is scheme://host[:port] only, so a redirect's path and query (which may hold tokens) never reach an error.
func origin(u *url.URL) string {
	if u == nil {
		return "(invalid base_url)"
	}
	return u.Scheme + "://" + u.Host
}

// ListProjects calls GET /api/v1/projects/summary and returns the projects the key's user owns.
// Current AIDF returns publicId under the publicId key; older responses use the id key. Items with neither stop with an error.
// Skipping them could make it look like there is only one project and auto-select the wrong one.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	body, err := c.get(ctx, "/api/v1/projects/summary")
	if err != nil {
		return nil, err
	}
	var items []struct {
		PublicID string `json:"publicId"`
		ID       string `json:"id"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("failed to parse project list: %w", err)
	}
	projects := make([]Project, 0, len(items))
	for _, it := range items {
		id := it.PublicID
		if id == "" {
			id = it.ID
		}
		if id == "" {
			return nil, fmt.Errorf("the project list response has an item without publicId (name=%q). Check the AIDF server version", it.Name)
		}
		projects = append(projects, Project{ID: id, Name: it.Name})
	}
	return projects, nil
}

// shortCtx applies the per-call deadline to short requests. If httpTimeout<=0 the parent ctx is used as is.
func (c *Client) shortCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.httpTimeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.httpTimeout)
}

// do sends the request with the auth header and turns non-2xx responses into errors via classify (PRD §11).
// On success it returns the response as is; the caller reads and closes the body (JSON or binary).
// Every endpoint goes through this single point to share auth, error classification and key protection.
func (c *Client) do(req *http.Request, op string) (*http.Response, error) {
	return c.doWith(c.http, req, op)
}

// doWith is like do but takes the http.Client to send with. Used by requests that differ only in redirect rules.
func (c *Client) doWith(hc *http.Client, req *http.Request, op string) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	// Without Accept, AIDF may turn a 401 into a 302 to the login page.
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	var connected atomic.Bool // whether a TCP connection to the server was made. Only failures before connecting count as connection failures
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				connected.Store(true)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}))
	resp, err := hc.Do(req)
	if err != nil {
		if unreachable(err, connected.Load()) {
			return nil, &UnreachableError{BaseURL: c.baseURL, Source: c.baseSource, Err: err}
		}
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		err := classifyHTTPError(op, resp.StatusCode, body)
		if ae, ok := err.(*APIError); ok && serverReasonOps[op] {
			setServerReason(ae, body, c.apiKey)
		}
		return nil, err
	}
	return resp, nil
}

// get performs a GET with the short deadline and returns the JSON body bytes.
func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	return c.getOp(ctx, path, "GET "+path)
}

// getOp is like get but takes a separate error label (op). Endpoints that interpolate an id into the path
// must use a stable template label instead of one containing the id (e.g. "GET /projects/{id}/folders").
func (c *Client) getOp(ctx context.Context, path, op string) ([]byte, error) {
	short, cancel := c.shortCtx(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(short, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req, op)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(resp.Body)
}

// sendJSON sends a request with a JSON body and returns the response body bytes (short deadline).
// If payload is nil it sends no body (DELETE etc.). All write endpoints go through this one point
// to share auth, error classification, key protection and the deadline convention.
func (c *Client) sendJSON(ctx context.Context, method, path, op string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(buf)
	}
	short, cancel := c.shortCtx(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(short, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.do(req, op)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(resp.Body)
}

// postJSON, patchJSON and deleteJSON are per-method shorthands for sendJSON.
func (c *Client) postJSON(ctx context.Context, path, op string, payload any) ([]byte, error) {
	return c.sendJSON(ctx, http.MethodPost, path, op, payload)
}

func (c *Client) patchJSON(ctx context.Context, path, op string, payload any) ([]byte, error) {
	return c.sendJSON(ctx, http.MethodPatch, path, op, payload)
}

func (c *Client) deleteJSON(ctx context.Context, path, op string) ([]byte, error) {
	return c.sendJSON(ctx, http.MethodDelete, path, op, nil)
}

// copyCapped copies r to w but rejects with an error once maxBytes is exceeded.
// It copies up to maxBytes+1 to detect overflow (exactly maxBytes passes, more is rejected).
// If maxBytes is the int64 maximum (MaxInt64), +1 overflows to negative and LimitReader reads 0 bytes,
// silently truncating the body, so it is treated as no limit along with maxBytes<=0.
func copyCapped(w io.Writer, r io.Reader, maxBytes int64) error {
	limit := maxBytes + 1
	if maxBytes <= 0 || limit <= 0 {
		_, err := io.Copy(w, r)
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, limit))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return fmt.Errorf("the result file is too large (exceeds the %d-byte limit). Adjust AIDF_MAX_RESULT_BYTES", maxBytes)
	}
	return nil
}

// UploadResult is the response of POST /projects/{publicId}/documents/upload.
// DocumentID (=documents.id) is used as is in run-selected documentIds (KTD1),
// and DocumentUUID as the {uuid} of external status/export.
type UploadResult struct {
	DocumentID   int64  `json:"documentId"`
	DocumentUUID string `json:"documentUuid"`
}

// UploadDocument uploads a file as the multipart file field.
func (c *Client) UploadDocument(ctx context.Context, publicID, path string) (*UploadResult, error) {
	body, err := c.postFile(ctx, "/api/v1/projects/"+url.PathEscape(publicID)+"/documents/upload", "POST /projects/{id}/documents/upload", path)
	if err != nil {
		return nil, err
	}
	var out UploadResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse upload response: %w", err)
	}
	if out.DocumentUUID == "" || out.DocumentID == 0 {
		return nil, fmt.Errorf("invalid upload response (missing documentId/documentUuid)")
	}
	return &out, nil
}

// postFile sends a file as the multipart file field and returns the response body.
// The file is streamed through io.Pipe so large files (up to 100MB) are never fully loaded into memory,
// and the parent ctx is used as is so it is not bound by the short-request deadline (KTD10).
// The original extension is kept in the form filename to help AIDF detect the format (415).
func (c *Client) postFile(ctx context.Context, path, op, filePath string) ([]byte, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("cannot open file: %w", err)
	}
	defer func() { _ = f.Close() }()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		var werr error
		defer func() { _ = pw.CloseWithError(werr) }()
		part, e := mw.CreateFormFile("file", filepath.Base(filePath))
		if e != nil {
			werr = e
			return
		}
		if _, e = io.Copy(part, f); e != nil {
			werr = e
			return
		}
		werr = mw.Close()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.do(req, op)
	if err != nil {
		// Release the writer goroutine explicitly in case the transport did not close the request body.
		_ = pr.CloseWithError(err)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(resp.Body)
}

// blockedReason values of run-selected. Both mean no run was dispatched at all.
const (
	BlockedNoActiveFlow  = "NO_ACTIVE_FLOW"
	BlockedFlowHasErrors = "FLOW_HAS_ERRORS"
)

// RunSelectedResult is the response of POST /jobs/run-selected (resume-all returns the first two fields in the same shape).
// A nil SkippedCounts means the key was missing from the response, i.e. a server without document selection. Such servers
// ignore documentUuids and folderId, so the caller tells nil from an empty map.
type RunSelectedResult struct {
	SentCount             int            `json:"sentCount"`
	DispatchedDocumentIDs []int64        `json:"dispatchedDocumentIds"`
	BlockedReason         string         `json:"blockedReason"`
	Skipped               []RunSkip      `json:"skipped"`
	SkippedCounts         map[string]int `json:"skippedCounts"`
	LimitReached          bool           `json:"limitReached"`
	// NextCursor is the position to pass as cursor in the next call when folder mode hits the limit.
	// nil with limitReached means an older server without cursor support.
	NextCursor *string `json:"nextCursor"`
}

// RunSkip is a document not dispatched in id/uuid mode, with the reason. DocumentID is nil for UUIDs not found.
type RunSkip struct {
	DocumentID   *int64  `json:"documentId"`
	DocumentUUID *string `json:"documentUuid"`
	Reason       string  `json:"reason"`
}

// RunSelected dispatches only the chosen documents to the workflow. It does not touch auto-run mode (PRD §8, strategy A).
// projectID is the resolved publicId. The caller decides what sentCount==0 means (KTD9).
func (c *Client) RunSelected(ctx context.Context, projectID string, target RunTarget) (*RunSelectedResult, error) {
	body, err := c.postJSON(ctx, "/api/v1/jobs/run-selected", opRunSelected, target.payload(projectID))
	if err != nil {
		return nil, err
	}
	var out RunSelectedResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse run-selected response: %w", err)
	}
	return &out, nil
}

// GetStatus fetches the current processing status string via GET /external/documents/{uuid}/status.
// Callers (U5/U6) normalize the status vocabulary and casing before branching.
func (c *Client) GetStatus(ctx context.Context, uuid string) (string, error) {
	st, err := c.GetDocumentStatus(ctx, uuid)
	if err != nil {
		return "", err
	}
	return st.Status, nil
}

// DocumentStatus is the document status response. When failed, the server includes the cause code (STOPPED for a stop, INSUFFICIENT_CREDIT when credits run out).
type DocumentStatus struct {
	Status  string           `json:"status"`
	Failure *DocumentFailure `json:"failure,omitempty"`
}

// DocumentFailure is the failure cause. Message is a fixed English notice the server sets per code.
type DocumentFailure struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// GetDocumentStatus is like GetStatus but also returns the failure cause.
func (c *Client) GetDocumentStatus(ctx context.Context, uuid string) (*DocumentStatus, error) {
	body, err := c.get(ctx, "/api/v1/external/documents/"+url.PathEscape(uuid)+"/status")
	if err != nil {
		return nil, err
	}
	var sr DocumentStatus
	if err := json.Unmarshal(body, &sr); err != nil {
		return nil, fmt.Errorf("failed to parse status response: %w", err)
	}
	return &sr, nil
}

// ExportDocumentTo streams the result ZIP body of GET /external/documents/{uuid}/export to w.
// The body is never loaded into memory, so large results are retrieved in constant memory (disk streaming, deferred from M3).
// 200 writes to w, 409 returns a NotExportable *APIError (back-to-polling signal), 404 means no document.
// The caller sets the overall deadline via ctx (M3). If maxBytes>0 only that many bytes are
// written and anything more is rejected with an error. maxBytes<=0 means no limit.
func (c *Client) ExportDocumentTo(ctx context.Context, uuid string, w io.Writer, maxBytes int64) error {
	path := "/api/v1/external/documents/" + url.PathEscape(uuid) + "/export"
	return c.streamZipTo(ctx, http.MethodGet, path, opExportDocument, nil, w, maxBytes)
}

// streamZipTo streams the response of an endpoint that returns a ZIP body to w.
// The body is never loaded into memory, so large results use constant memory; unlike sendJSON (which reads
// the whole response) it is streaming only. If body is not nil it is sent as the JSON request body.
// No short-request deadline is applied — the caller sets the overall lifetime via ctx.
func (c *Client) streamZipTo(ctx context.Context, method, path, op string, body io.Reader, w io.Writer, maxBytes int64) error {
	resp, err := c.openZipStream(ctx, method, path, op, "application/zip", body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return copyCapped(w, resp.Body, maxBytes)
}

// openZipStream sends a request to an endpoint that answers with a ZIP body (or something that leads to one) and
// returns the 2xx response as is. The caller must close the body. Callers that look at the status code or
// Content-Type first (such as 204, or a JSON download ticket) use it directly.
func (c *Client) openZipStream(ctx context.Context, method, path, op, accept string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", accept)
	return c.do(req, op)
}
