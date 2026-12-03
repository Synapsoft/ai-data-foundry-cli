package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
)

// Error labels of node output routes. classifyHTTPError picks per-route messages by these labels.
const (
	opNodeOutputs = "GET /external/flows/{id}/runs/{runId}/outputs"
	opNodeOutput  = "GET /external/flows/{id}/runs/{runId}/outputs/{nodeId}/{outputName}"
)

// Rejection reasons of node output downloads (body code).
const (
	CodeNodeOutputFullViewRequired = "NODE_OUTPUT_FULL_VIEW_REQUIRED"
	CodeNodeOutputNotFound         = "NODE_OUTPUT_NOT_FOUND"
	CodeNodeOutputPending          = "NODE_OUTPUT_PENDING"
	CodeNodeOutputTooLarge         = "NODE_OUTPUT_TOO_LARGE"
	CodeNodeOutputExpired          = "NODE_OUTPUT_EXPIRED"
)

// status of a single output. Only stored can be downloaded.
const (
	NodeOutputPending  = "pending"
	NodeOutputStored   = "stored"
	NodeOutputTooLarge = "too_large"
	NodeOutputExpired  = "expired"
)

// NodeOutputs is the list of outputs a run left. CanDownload reports whether raw outputs can be downloaded (project admins).
type NodeOutputs struct {
	RunID       string          `json:"runId"`
	FlowID      string          `json:"flowId"`
	CanDownload bool            `json:"canDownload"`
	Outputs     []NodeOutput    `json:"outputs"`
	Raw         json.RawMessage `json:"-"`
}

// NodeOutput is a single output of a step. NodeID is the spec stage id and OutputName the catalog's output name.
// FileName and StoredAt are empty strings when there is no value (value outputs, not yet stored).
type NodeOutput struct {
	NodeID      string `json:"nodeId"`
	OutputName  string `json:"outputName"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	SizeBytes   int64  `json:"sizeBytes"`
	ContentType string `json:"contentType"`
	FileName    string `json:"fileName"`
	StoredAt    string `json:"storedAt"`
	ExpiresAt   string `json:"expiresAt"`
}

// NodeOutputFile is response information of a downloaded output. FileName is the Content-Disposition value as is,
// so callers sanitize it before using it as a disk name.
type NodeOutputFile struct {
	FileName    string
	ContentType string
	SizeBytes   int64
}

// ListNodeOutputs returns the name, size, status and expiry of the outputs a run left.
func (c *Client) ListNodeOutputs(ctx context.Context, flowID, runID string) (*NodeOutputs, error) {
	var out NodeOutputs
	if err := c.getRaw(ctx, runOutputsPath(flowID, runID, ""), opNodeOutputs, &out, &out.Raw, "output list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadNodeOutputTo streams the raw bytes of a single output to w (downloadTo rules).
func (c *Client) DownloadNodeOutputTo(ctx context.Context, flowID, runID, nodeID, outputName string, w io.Writer, maxBytes int64) (*NodeOutputFile, error) {
	path := runOutputsPath(flowID, runID, "/"+url.PathEscape(nodeID)+"/"+url.PathEscape(outputName))
	header, n, err := c.downloadTo(ctx, path, opNodeOutput, w, maxBytes)
	if err != nil {
		return nil, err
	}
	return &NodeOutputFile{
		FileName:    attachmentName(header.Get("Content-Disposition")),
		ContentType: header.Get("Content-Type"),
		SizeBytes:   n,
	}, nil
}

// downloadTo streams a GET body to w and returns the response headers and bytes written. It never buffers the body in memory
// and applies no short-request deadline (the caller sets the overall lifetime via ctx). If maxBytes>0, bodies larger
// than that are rejected. If Content-Length already exceeds the limit, it stops without reading the body.
func (c *Client) downloadTo(ctx context.Context, path, op string, w io.Writer, maxBytes int64) (http.Header, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	// JSON is listed as well. Without JSON in Accept, AIDF may turn a 401 into a 302 to the login page.
	req.Header.Set("Accept", "application/octet-stream, application/json;q=0.9, */*;q=0.8")
	// Redirects are not followed. The contract returns the body directly; following would make net/http send the API key
	// to a host with the same name but a different port, and save a 200 such as a login page as the result file.
	hc := *c.http
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.doWith(&hc, req, op)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if maxBytes > 0 && resp.ContentLength > maxBytes {
		return nil, 0, fmt.Errorf("the file to download is too large (%d bytes, limit %d bytes). Adjust AIDF_MAX_RESULT_BYTES", resp.ContentLength, maxBytes)
	}
	cw := &countingWriter{w: w}
	if err := copyCapped(cw, resp.Body, maxBytes); err != nil {
		return nil, 0, err
	}
	return resp.Header, cw.n, nil
}

// attachmentName is the file name from Content-Disposition. If filename* is present, mime returns that value as filename.
func attachmentName(header string) string {
	if header == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	return params["filename"]
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (cw *countingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	cw.n += int64(n)
	return n, err
}

func runOutputsPath(flowID, runID, suffix string) string {
	return flowPath(flowID, "/runs/"+url.PathEscape(runID)+"/outputs"+suffix)
}
