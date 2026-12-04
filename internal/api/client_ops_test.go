package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStopAll(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"stoppedCount":7}`)

	res, err := c.StopAll(context.Background(), "Abc123")
	if err != nil {
		t.Fatalf("StopAll: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/jobs/stop-all" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	// projectId goes in the body, not the path (AIDF ProjectIdBodyDto).
	var sent map[string]any
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v (%s)", err, got.body)
	}
	if sent["projectId"] != "Abc123" {
		t.Errorf("projectId missing from body: %s", got.body)
	}
	if res.StoppedCount != 7 {
		t.Errorf("stoppedCount parse mismatch: %+v", res)
	}
}

func TestResumeAll(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"sentCount":3,"dispatchedDocumentIds":[1,2,3]}`)

	res, err := c.ResumeAll(context.Background(), "Abc123")
	if err != nil {
		t.Fatalf("ResumeAll: %v", err)
	}
	if got.path != "/api/v1/jobs/resume-all" {
		t.Errorf("path mismatch: %q", got.path)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(got.body), &sent)
	if sent["projectId"] != "Abc123" {
		t.Errorf("projectId missing from body: %s", got.body)
	}
	if res.SentCount != 3 || len(res.DispatchedDocumentIDs) != 3 {
		t.Errorf("response parse mismatch: %+v", res)
	}
}

// sentCount==0 of resume-all is not an error (there may be no unprocessed documents, KTD9 family).
func TestResumeAllZeroSentNoError(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"sentCount":0,"dispatchedDocumentIds":[]}`)

	res, err := c.ResumeAll(context.Background(), "Abc123")
	if err != nil {
		t.Fatalf("sentCount==0 must not be a client error: %v", err)
	}
	if res.SentCount != 0 {
		t.Errorf("response mismatch: %+v", res)
	}
}

func TestDownloadZipToOriginals(t *testing.T) {
	var got capture
	payload := []byte("PK\x03\x04fake-zip-body")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1, 2}, []int64{10}, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/Abc123/documents/originals-zip" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
	var sent struct {
		DocumentIDs []int64 `json:"documentIds"`
		FolderIDs   []int64 `json:"folderIds"`
	}
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil {
		t.Fatalf("body parse: %v (%s)", err, got.body)
	}
	if len(sent.DocumentIDs) != 2 || len(sent.FolderIDs) != 1 || sent.FolderIDs[0] != 10 {
		t.Errorf("body mismatch: %s", got.body)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Errorf("the ZIP body was not streamed as is: %q", buf.String())
	}
}

func TestDownloadZipToResultsUsesResultsRoute(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `zip`)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipResults, nil, []int64{10}, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	if got.path != "/api/v1/projects/Abc123/documents/results-zip" {
		t.Errorf("path mismatch: %q", got.path)
	}
}

func TestDownloadZipToAnalysisUsesAnalysisRoute(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `zip`)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipAnalysis, []int64{3}, nil, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/Abc123/documents/analysis-zip" {
		t.Errorf("request mismatch: %s %q", got.method, got.path)
	}
	if got.body != `{"documentIds":[3],"folderIds":[]}` {
		t.Errorf("body mismatch: %s", got.body)
	}
}

// When AIDF has nothing to include it answers 204; the empty body is not written and ErrEmptyZip is returned.
// results leaves out documents awaiting review, so its hint points to the analysis kind.
func TestDownloadZipToNoContentIsEmptyZip(t *testing.T) {
	hints := map[ZipKind]string{
		ZipOriginals: "folders are not empty",
		ZipResults:   "analysis kind",
		ZipAnalysis:  "after it finishes",
	}
	for kind, hint := range hints {
		t.Run(string(kind), func(t *testing.T) {
			var got capture
			c := jsonServer(t, &got, http.StatusNoContent, ``)

			var buf bytes.Buffer
			err := c.DownloadZipTo(context.Background(), "Abc123", kind, []int64{1}, nil, &buf, 0)
			if !errors.Is(err, ErrEmptyZip) {
				t.Fatalf("expected ErrEmptyZip, got %v", err)
			}
			if !strings.Contains(err.Error(), hint) {
				t.Errorf("no kind-specific hint %q: %v", hint, err)
			}
			if buf.Len() != 0 {
				t.Errorf("nothing should be written on 204: %q", buf.String())
			}
		})
	}
}

// An unknown kind is rejected without a request, and the message lists every kind that can be chosen.
func TestDownloadZipToRejectsUnknownKind(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `zip`)

	var buf bytes.Buffer
	err := c.DownloadZipTo(context.Background(), "Abc123", ZipKind("bogus"), []int64{1}, nil, &buf, 0)
	if err == nil {
		t.Fatal("expected an error for an unknown kind, got nil")
	}
	for _, k := range []string{"originals", "results", "analysis"} {
		if !strings.Contains(err.Error(), k) {
			t.Errorf("the message does not mention %s: %v", k, err)
		}
	}
	if got.path != "" {
		t.Errorf("no request should be sent: %q", got.path)
	}
}

// Exceeding the limit is an error — it must fail clearly so the caller can clean up the partial file.
func TestDownloadZipToExceedsCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 100))
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)

	var buf bytes.Buffer
	err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 10)
	if err == nil {
		t.Fatal("expected an error when exceeding the limit, got nil")
	}
	if !strings.Contains(err.Error(), "AIDF_MAX_RESULT_BYTES") {
		t.Errorf("no hint to adjust the limit: %v", err)
	}
}

func TestDownloadZipToWithinCap(t *testing.T) {
	body := bytes.Repeat([]byte("y"), 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 64); err != nil {
		t.Fatalf("a size exactly equal to the limit must pass: %v", err)
	}
	if buf.Len() != 64 {
		t.Errorf("body length mismatch: %d", buf.Len())
	}
}

// If both documentIds and folderIds are empty, the client blocks it before AIDF returns 400.
func TestDownloadZipToRejectsEmptySelection(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `zip`)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, nil, nil, &buf, 0); err == nil {
		t.Fatal("expected an error for an empty selection, got nil")
	}
	if got.path != "" {
		t.Errorf("an empty selection must not send a request: %q", got.path)
	}
}

func TestDownloadZipToRejectsOverMaxIDs(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `zip`)

	ids := make([]int64, MaxZipIDs+1)
	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, ids, nil, &buf, 0); err == nil {
		t.Fatal("expected an error when exceeding the ID limit, got nil")
	}
	if got.path != "" {
		t.Errorf("exceeding the limit must not send a request: %q", got.path)
	}
}
