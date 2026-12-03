package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDocumentSummaryAndGate(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"total":3,"completedCurrent":1,"hasStartedProcessing":true,"recentUploads":[{"id":7,"documentId":70,"documentName":"a.pdf","documentUuid":"u7","flowStatus":null}],"recentResults":[]}`)
	s, err := c.GetDocumentSummary(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/documents/summary" || s.Total != 3 || s.RecentUploads[0].DocumentID != 70 || len(s.Raw) == 0 {
		t.Fatalf("%s %+v %v", got.path, s, err)
	}
	_, err = jsonServer(t, &got, 0, `{"dataAccessDenied":true}`).GetDocumentSummary(context.Background(), "P1")
	if !IsPermissionDenied(err) {
		t.Errorf("dataAccessDenied is a permission error: %v", err)
	}
}

func TestDocumentDetailTraceRename(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"projectDocumentId":5,"documentUuid":"u","name":"a","folderPath":[{"id":1,"name":"법령"}],"externalIds":{"k":"v"}}`)
	d, err := c.GetDocumentDetail(context.Background(), "P1", "u")
	if err != nil || got.path != "/api/v1/projects/P1/documents/u/detail" || d.FolderPath[0].Name != "법령" || d.ExternalIDs["k"] != "v" {
		t.Errorf("detail: %s %+v %v", got.path, d, err)
	}
	c = jsonServer(t, &got, 0, `{"id":"t1","status":"ok","flowVersionNumber":2,"spans":[{"name":"A","status":"ok","latencyMs":3,"children":[{"name":"B","status":"error","error":"x"}]}]}`)
	tr, err := c.GetDocumentTrace(context.Background(), "P1", 5)
	if err != nil || got.path != "/api/v1/projects/P1/documents/5/trace" || *tr.FlowVersionNumber != 2 || tr.Spans[0].Children[0].Name != "B" {
		t.Errorf("trace: %s %+v %v", got.path, tr, err)
	}
	c = jsonServer(t, &got, 0, `{"id":70,"name":"새 이름"}`)
	r, err := c.RenameDocument(context.Background(), 70, "새 이름")
	if err != nil || got.method != http.MethodPatch || got.path != "/api/v1/documents/70/rename" || got.body != `{"name":"새 이름"}` || r.Name != "새 이름" {
		t.Errorf("rename: %s %s %s %+v %v", got.method, got.path, got.body, r, err)
	}
	c = jsonServer(t, &got, 0, `{"success":true,"projectDocumentId":5,"projectPublicId":"P1"}`)
	raw, err := c.RemoveProjectDocument(context.Background(), "P1", 5)
	if err != nil || got.method != http.MethodDelete || got.path != "/api/v1/projects/P1/documents/5" || got.body != "" || len(raw) == 0 {
		t.Errorf("remove: %s %s %q %v", got.method, got.path, got.body, err)
	}
	c = jsonServer(t, &got, 0, `{"maxFileSize":104857600}`)
	l, err := c.GetUploadLimits(context.Background())
	if err != nil || got.path != "/api/v1/documents/upload-limits" || l.MaxFileSize != 104857600 {
		t.Errorf("limits: %s %+v %v", got.path, l, err)
	}
}

func TestDownloadDocumentPages(t *testing.T) {
	var status int
	var gotURL, accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL, accept = r.URL.String(), r.Header.Get("Accept")
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte("PK\x03\x04zip"))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	n, err := c.DownloadDocumentPagesTo(context.Background(), "P1", 5, "md", &buf, 0)
	if err != nil || n != 7 || buf.String() != "PK\x03\x04zip" || gotURL != "/api/v1/projects/P1/documents/5/download?type=md" || accept != "application/zip" {
		t.Errorf("%d %q %s %s %v", n, buf.String(), gotURL, accept, err)
	}
	status = http.StatusNoContent
	if _, err := c.DownloadDocumentPagesTo(context.Background(), "P1", 5, "", &buf, 0); !errors.Is(err, ErrNoPages) || gotURL != "/api/v1/projects/P1/documents/5/download" {
		t.Errorf("204 is ErrNoPages: %v %s", err, gotURL)
	}
	status = 0
	if _, err := c.DownloadDocumentPagesTo(context.Background(), "P1", 5, "", &bytes.Buffer{}, 3); err == nil {
		t.Error("exceeding the limit must be an error")
	}
}
