package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return p
}

func TestUploadDocument(t *testing.T) {
	var gotPath, gotFilename, gotContent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		f, hdr, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer func() { _ = f.Close() }()
		gotFilename = hdr.Filename
		b, _ := io.ReadAll(f)
		gotContent = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"documentId":42,"documentUuid":"550e8400-uuid"}`))
	}))
	defer srv.Close()

	p := writeTempFile(t, "report.pdf", "hello-bytes")
	c := New(srv.URL, "k", 5*time.Second, false)
	res, err := c.UploadDocument(context.Background(), "Abc123", p)
	if err != nil {
		t.Fatalf("UploadDocument: %v", err)
	}
	if res.DocumentID != 42 || res.DocumentUUID != "550e8400-uuid" {
		t.Errorf("response parse mismatch: %+v", res)
	}
	if gotPath != "/api/v1/projects/Abc123/documents/upload" {
		t.Errorf("path mismatch: %q", gotPath)
	}
	if gotFilename != "report.pdf" {
		t.Errorf("filename extension not preserved: %q", gotFilename)
	}
	if gotContent != "hello-bytes" {
		t.Errorf("file content mismatch: %q", gotContent)
	}
}

func TestUploadDocumentErrorMapping(t *testing.T) {
	for _, status := range []int{http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		p := writeTempFile(t, "f.bin", "x")
		c := New(srv.URL, "k", 5*time.Second, false)
		_, err := c.UploadDocument(context.Background(), "P", p)
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: expected an error", status)
		}
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != status {
			t.Errorf("status %d: expected APIError, got %v", status, err)
		}
	}
}

func TestRunSelected(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sentCount":1,"dispatchedDocumentIds":[42]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	res, err := c.RunSelected(context.Background(), "Abc123", ByDocumentIDs([]int64{42}))
	if err != nil {
		t.Fatalf("RunSelected: %v", err)
	}
	if res.SentCount != 1 || len(res.DispatchedDocumentIDs) != 1 || res.DispatchedDocumentIDs[0] != 42 {
		t.Errorf("response mismatch: %+v", res)
	}
	if gotBody["projectId"] != "Abc123" {
		t.Errorf("projectId mismatch: %v", gotBody["projectId"])
	}
	ids, ok := gotBody["documentIds"].([]any)
	if !ok || len(ids) != 1 || ids[0].(float64) != 42 {
		t.Errorf("documentIds serialization mismatch: %v", gotBody["documentIds"])
	}
}

func TestRunSelectedZeroSentNoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sentCount":0,"dispatchedDocumentIds":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	res, err := c.RunSelected(context.Background(), "P", ByDocumentIDs([]int64{42}))
	if err != nil {
		t.Fatalf("sentCount==0 must not be a client error: %v", err)
	}
	if res.SentCount != 0 || len(res.DispatchedDocumentIDs) != 0 {
		t.Errorf("response mismatch: %+v", res)
	}
}

func TestGetStatus(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"succeeded"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	st, err := c.GetStatus(context.Background(), "uuid-1")
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if st != "succeeded" {
		t.Errorf("status mismatch: %q", st)
	}
	if gotPath != "/api/v1/external/documents/uuid-1/status" {
		t.Errorf("path mismatch: %q", gotPath)
	}
}

func TestExportDocumentToStreamsBody(t *testing.T) {
	payload := []byte("PK\x03\x04 fake-zip-bytes \x00\x01\x02")
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	if err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, 0); err != nil {
		t.Fatalf("ExportDocumentTo: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Errorf("ZIP byte round trip mismatch: got %d bytes", buf.Len())
	}
	if gotPath != "/api/v1/external/documents/uuid-1/export" {
		t.Errorf("path mismatch: %q", gotPath)
	}
}

func TestExportDocumentToExceedsCap(t *testing.T) {
	payload := bytes.Repeat([]byte("A"), 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	if err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, 50); err == nil {
		t.Fatal("a body (100) over the limit (50) must be an error")
	}
}

func TestExportDocumentToWithinCap(t *testing.T) {
	payload := []byte("0123456789") // 10 bytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	// A limit exactly equal to the body size passes (boundary).
	var buf bytes.Buffer
	if err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, int64(len(payload))); err != nil {
		t.Fatalf("a body within the limit must pass: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Errorf("byte mismatch: got %d bytes", buf.Len())
	}
}

func TestExportDocumentToNoTruncationNearMaxInt64Cap(t *testing.T) {
	payload := bytes.Repeat([]byte("Z"), 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	// Passing the int64 maximum as maxBytes could overflow maxBytes+1 to negative and silently truncate the body.
	// With the overflow guard it must be written in full.
	var buf bytes.Buffer
	if err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, math.MaxInt64); err != nil {
		t.Fatalf("an effectively unlimited limit must pass: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Errorf("body truncated: want %d bytes, got %d bytes (overflow truncation)", len(payload), buf.Len())
	}
}

func TestExportDocumentToNotExportable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "NOT_EXPORTABLE", http.StatusConflict)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, 0)
	if !IsNotExportable(err) {
		t.Fatalf("409 must be NotExportable: %v", err)
	}
}

func TestExportDocumentToNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	err := c.ExportDocumentTo(context.Background(), "uuid-1", &buf, 0)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
		t.Fatalf("expected a 404 APIError, got %v", err)
	}
}
