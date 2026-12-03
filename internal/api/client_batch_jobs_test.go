package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const batchJobJSON = `{"id":"7a3f0c1e-1111-4222-8333-944455556666","kind":"rerun","status":"running","selectionId":"5b1d0c1e-1111-4222-8333-944455556666","params":{"allowUnknownVersion":false},"totalCount":32000,"processedCount":4000,"outcomeCounts":{"sent":3982,"failed":0,"skipped":18},"skipBreakdown":{"running":15,"latest_success":3},"cancelRequested":false,"inFlightCount":120,"settled":false,"error":null,"createdAt":"2026-11-19T01:00:00.000Z","startedAt":"2026-11-19T01:00:01.000Z","completedAt":null}`

func TestStartBatchJobSendsOnlyGivenFields(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, batchJobJSON)
	n := int64(32000)
	yes := true
	job, err := c.StartBatchJob(context.Background(), "P1", BatchJobStart{Kind: "rerun", SelectionSetID: "sid", ConfirmCount: &n, AllowUnknownVersion: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects/P1/batch-jobs" {
		t.Errorf("request: %s %s", got.method, got.path)
	}
	if got.body != `{"kind":"rerun","selectionSetId":"sid","confirmCount":32000,"allowUnknownVersion":true}` {
		t.Errorf("body: %s", got.body)
	}
	if job.ID != "7a3f0c1e-1111-4222-8333-944455556666" || job.OutcomeCounts.Skipped != 18 || job.InFlightCount == nil || *job.InFlightCount != 120 || len(job.Raw) == 0 {
		t.Errorf("response: %+v", job)
	}

	if _, err := c.StartBatchJob(context.Background(), "P1", BatchJobStart{Kind: "report"}); err != nil || got.body != `{"kind":"report"}` {
		t.Errorf("empty values must be omitted: %s %v", got.body, err)
	}
}

func TestStartBatchJobConfirmCountMismatch(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusBadRequest, `{"message":"확인한 건수(1)가 ...","code":"CONFIRM_COUNT_MISMATCH","currentCount":31990}`)
	n := int64(1)
	_, err := c.StartBatchJob(context.Background(), "P1", BatchJobStart{Kind: "bundle", SelectionSetID: "sid", ConfirmCount: &n})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != CodeConfirmCountMismatch || ae.CurrentCount == nil || *ae.CurrentCount != 31990 {
		t.Fatalf("count mismatch: %#v", err)
	}
	if !strings.Contains(ae.Message, "--confirm-count 31990") || strings.Contains(ae.Message, "확인한 건수(1)") {
		t.Errorf("the message must not copy the server body and must give the current count: %q", ae.Message)
	}
}

func TestBatchJobReadsAndCancel(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"items":[`+batchJobJSON+`],"nextCursor":"eyJrIjoiam9icyIsImEiOjF9","hasMore":true}`)
	page, err := c.ListBatchJobs(context.Background(), "P1", "abc", 20)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v1/projects/P1/batch-jobs" || got.query != "cursor=abc&limit=20" {
		t.Errorf("list request: %s?%s", got.path, got.query)
	}
	if len(page.Items) != 1 || !page.HasMore || page.NextCursor == nil {
		t.Errorf("list: %+v", page)
	}
	if _, _ = c.ListBatchJobs(context.Background(), "P1", "", 0); got.query != "" {
		t.Errorf("empty cursor and limit must be omitted: %q", got.query)
	}

	c = jsonServer(t, &got, 0, batchJobJSON)
	if _, err := c.GetBatchJob(context.Background(), "P1", "J1"); err != nil || got.method != http.MethodGet || got.path != "/api/v1/projects/P1/batch-jobs/J1" {
		t.Errorf("single: %s %s %v", got.method, got.path, err)
	}
	if _, err := c.CancelBatchJob(context.Background(), "P1", "J1"); err != nil || got.method != http.MethodPost || got.path != "/api/v1/projects/P1/batch-jobs/J1/cancel" || got.body != "" {
		t.Errorf("cancel: %s %s %q %v", got.method, got.path, got.body, err)
	}

	c = jsonServer(t, &got, 0, `{"items":[{"name":"part-0001.zip","size":10,"contentType":"application/zip","partNo":1,"documentCount":5},{"name":"manifest.csv","size":3,"contentType":"text/csv","partNo":null,"documentCount":5}]}`)
	res, err := c.ListBatchJobResults(context.Background(), "P1", "J1")
	if err != nil || got.path != "/api/v1/projects/P1/batch-jobs/J1/results" {
		t.Fatalf("result list: %s %v", got.path, err)
	}
	if len(res.Items) != 2 || res.Items[0].PartNo == nil || *res.Items[0].PartNo != 1 || res.Items[1].PartNo != nil {
		t.Errorf("result list: %+v", res.Items)
	}
}

func TestBatchJobRouteErrors(t *testing.T) {
	cases := []struct {
		status int
		call   func(*Client) error
		want   string
	}{
		{409, func(c *Client) error { _, err := c.CancelBatchJob(context.Background(), "P1", "J1"); return err }, "already finished"},
		{409, func(c *Client) error {
			_, err := c.StartBatchJob(context.Background(), "P1", BatchJobStart{Kind: "bundle", SelectionSetID: "s"})
			return err
		}, "not ready"},
		{404, func(c *Client) error { _, err := c.GetBatchJob(context.Background(), "P1", "J1"); return err }, "Batch job not found"},
		{403, func(c *Client) error { _, err := c.ListBatchJobs(context.Background(), "P1", "", 0); return err }, "data.access.all"},
	}
	for _, tc := range cases {
		var got capture
		err := tc.call(jsonServer(t, &got, tc.status, `{"statusCode":1,"message":"server text"}`))
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != tc.status || !strings.Contains(ae.Message, tc.want) || strings.Contains(ae.Message, "server text") {
			t.Errorf("%d: %v", tc.status, err)
		}
	}
}

func TestDownloadBatchJobResult(t *testing.T) {
	var gotPath, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAccept = r.URL.EscapedPath(), r.Header.Get("Accept")
		if strings.HasSuffix(r.URL.Path, "/missing.csv") {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 404})
			return
		}
		_, _ = w.Write([]byte("a,b\n1,2\n"))
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)

	var buf bytes.Buffer
	n, err := c.DownloadBatchJobResultTo(context.Background(), "P1", "J1", "daily.csv", &buf, 100)
	if err != nil || n != 8 || buf.String() != "a,b\n1,2\n" {
		t.Fatalf("download: n=%d %q %v", n, buf.String(), err)
	}
	if gotPath != "/api/v1/projects/P1/batch-jobs/J1/results/daily.csv" || !strings.Contains(gotAccept, "application/json") {
		t.Errorf("request: %s %q", gotPath, gotAccept)
	}
	if _, err := c.DownloadBatchJobResultTo(context.Background(), "P1", "J1", "daily.csv", &bytes.Buffer{}, 3); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("over limit: %v", err)
	}
	_, err = c.DownloadBatchJobResultTo(context.Background(), "P1", "J1", "missing.csv", &bytes.Buffer{}, 0)
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "aidf batch results") {
		t.Errorf("missing name: %v", err)
	}
}
