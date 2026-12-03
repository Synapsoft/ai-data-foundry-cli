package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
)

const (
	opAnalyzeByUUID  = "POST /docu-analyzer/analyze-by-uuid"
	opEnableReview   = "POST /docu-analyzer/enable-review"
	opAnalyzerStatus = "GET /docu-analyzer/status"
)

// CodeInsufficientCredit is the body code when analysis credits are insufficient (402).
const CodeInsufficientCredit = "INSUFFICIENT_CREDIT"

// AnalyzeByUUIDTo analyzes an already uploaded document, streams the result ZIP to w and returns the bytes written.
// An empty projectID is not sent and the server finds the document's project. Empty formats and parser mean server defaults (json, da).
// The analysis spends credits, so it is not resent on failure. The caller sets the overall lifetime via ctx.
func (c *Client) AnalyzeByUUIDTo(ctx context.Context, documentUUID, projectID string, formats []string, parser string, w io.Writer, maxBytes int64) (int64, error) {
	v := url.Values{}
	for _, f := range formats {
		v.Add("outputFormats", f)
	}
	if parser != "" {
		v.Set("parser", parser)
	}
	payload, err := json.Marshal(struct {
		DocumentUUID string `json:"documentUuid"`
		ProjectID    string `json:"projectId,omitempty"`
	}{documentUUID, projectID})
	if err != nil {
		return 0, err
	}
	cw := &countingWriter{w: w}
	err = c.streamZipTo(ctx, http.MethodPost, withQuery("/api/v1/docu-analyzer/analyze-by-uuid", v), opAnalyzeByUUID, bytes.NewReader(payload), cw, maxBytes)
	return cw.n, err
}

// EnableReview enables review for a document. nil options are not sent, so the server keeps current values.
func (c *Client) EnableReview(ctx context.Context, documentUUID string, approval, aiConfidence *bool) error {
	payload := struct {
		DocumentUUID        string `json:"documentUuid"`
		ApprovalEnabled     *bool  `json:"approvalEnabled,omitempty"`
		AIConfidenceEnabled *bool  `json:"aiConfidenceEnabled,omitempty"`
	}{documentUUID, approval, aiConfidence}
	_, err := c.postJSON(ctx, "/api/v1/docu-analyzer/enable-review", opEnableReview, payload)
	return err
}

// AnalyzerStatus is the analysis engine status. The engine decides the shape, so the body is returned as is.
func (c *Client) AnalyzerStatus(ctx context.Context) (json.RawMessage, error) {
	return c.getOp(ctx, "/api/v1/docu-analyzer/status", opAnalyzerStatus)
}
