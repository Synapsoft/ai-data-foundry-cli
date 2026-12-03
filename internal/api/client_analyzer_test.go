package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestAnalyzeByUUIDTo(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, "PK-zip")
	var buf bytes.Buffer
	n, err := c.AnalyzeByUUIDTo(context.Background(), "550e", "P1", []string{"json", "md"}, "docling", &buf, 0)
	if err != nil || n != 6 || buf.String() != "PK-zip" {
		t.Fatalf("n=%d %q %v", n, buf.String(), err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/docu-analyzer/analyze-by-uuid" || got.query != "outputFormats=json&outputFormats=md&parser=docling" {
		t.Errorf("request: %s %s?%s", got.method, got.path, got.query)
	}
	if got.body != `{"documentUuid":"550e","projectId":"P1"}` {
		t.Errorf("body: %s", got.body)
	}
	if _, err := c.AnalyzeByUUIDTo(context.Background(), "550e", "", nil, "", &bytes.Buffer{}, 0); err != nil || got.query != "" || got.body != `{"documentUuid":"550e"}` {
		t.Errorf("empty values must be omitted: %q %s %v", got.query, got.body, err)
	}
}

func TestAnalyzeInsufficientCredit(t *testing.T) {
	var got capture
	_, err := jsonServer(t, &got, http.StatusPaymentRequired, `{"code":"INSUFFICIENT_CREDIT","message":"x","statusCode":402}`).AnalyzeByUUIDTo(context.Background(), "550e", "", nil, "", &bytes.Buffer{}, 0)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != CodeInsufficientCredit || !strings.Contains(ae.Message, "Not enough credits") {
		t.Errorf("402: %v", err)
	}
}

func TestEnableReviewAndStatus(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"success":true}`)
	yes := true
	if err := c.EnableReview(context.Background(), "550e", &yes, nil); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v1/docu-analyzer/enable-review" || got.body != `{"documentUuid":"550e","approvalEnabled":true}` {
		t.Errorf("request: %s %s", got.path, got.body)
	}
	c = jsonServer(t, &got, 0, `{"engine":"ok"}`)
	raw, err := c.AnalyzerStatus(context.Background())
	if err != nil || got.method != http.MethodGet || got.path != "/api/v1/docu-analyzer/status" || string(raw) != `{"engine":"ok"}` {
		t.Errorf("status: %s %s %q %v", got.method, got.path, raw, err)
	}
}
