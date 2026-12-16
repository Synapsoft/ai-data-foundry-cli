package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// Servers from before the ticket flow return the ZIP from the POST itself (Content-Type application/zip). It is still saved.
func TestDownloadZipToLegacyDirectZip(t *testing.T) {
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

// zipTicketServer imitates the two-step bulk ZIP download: POST {kind}-zip answers 201 {ticket} and
// GET {kind}-zip/{ticket} answers getStatus with getBody. Requests are recorded in order as "METHOD path body".
func zipTicketServer(t *testing.T, ticket string, getStatus int, getBody string) (*Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, strings.TrimSpace(r.Method+" "+r.URL.EscapedPath()+" "+string(b)))
		mu.Unlock()
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"ticket":"` + ticket + `"}`))
			return
		}
		switch getStatus {
		case http.StatusOK:
			w.Header().Set("Content-Type", "application/zip")
		case http.StatusNoContent:
		default:
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(getStatus)
		_, _ = w.Write([]byte(getBody))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "k", 5*time.Second, false), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// Current AIDF: POST returns a ticket, and the ZIP comes from GET {kind}-zip/{ticket}.
func TestDownloadZipToRedeemsTicket(t *testing.T) {
	payload := "PK\x03\x04fake-zip-body"
	c, seen := zipTicketServer(t, "tk_A-1", http.StatusOK, payload)

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1, 2}, []int64{10}, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	want := []string{
		`POST /api/v1/projects/Abc123/documents/originals-zip {"documentIds":[1,2],"folderIds":[10]}`,
		`GET /api/v1/projects/Abc123/documents/originals-zip/tk_A-1`,
	}
	if got := seen(); !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if buf.String() != payload {
		t.Errorf("the ZIP body was not streamed as is: %q", buf.String())
	}
}

func TestDownloadZipToResultsUsesResultsRoute(t *testing.T) {
	c, seen := zipTicketServer(t, "t1", http.StatusOK, "PK\x03\x04zip")

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipResults, nil, []int64{10}, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	got := seen()
	if len(got) != 2 || !strings.HasPrefix(got[0], "POST /api/v1/projects/Abc123/documents/results-zip ") ||
		got[1] != "GET /api/v1/projects/Abc123/documents/results-zip/t1" {
		t.Errorf("requests: %v", got)
	}
}

// When AIDF has nothing to include it answers 204; the empty body is not written and ErrEmptyZip is returned.
// Current servers send it from the ticket download; older servers sent it from the POST. results leaves out
// documents awaiting review, so its hint points to the analysis kind.
func TestDownloadZipToNoContentIsEmptyZip(t *testing.T) {
	hints := map[ZipKind]string{
		ZipOriginals: "folders are not empty",
		ZipResults:   "analysis kind",
		ZipAnalysis:  "after it finishes",
	}
	for kind, hint := range hints {
		for _, server := range []string{"ticket", "legacy"} {
			t.Run(string(kind)+"/"+server, func(t *testing.T) {
				var c *Client
				if server == "ticket" {
					c, _ = zipTicketServer(t, "t1", http.StatusNoContent, "")
				} else {
					// An older server answered the POST with 204; jsonServer also sets a JSON Content-Type on it.
					var got capture
					c = jsonServer(t, &got, http.StatusNoContent, ``)
				}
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
}

// An expired or already used ticket is 404 on GET. The message says so and never contains the ticket.
func TestDownloadZipToExpiredTicket(t *testing.T) {
	c, _ := zipTicketServer(t, "secret-ticket", http.StatusNotFound, `{"statusCode":404,"message":"gone"}`)
	var buf bytes.Buffer
	err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 0)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
		t.Fatalf("want a 404 APIError, got %v", err)
	}
	if !strings.Contains(ae.Message, "expired or was already used") || !strings.Contains(ae.Message, "run the download again") {
		t.Errorf("message: %q", ae.Message)
	}
	if strings.Contains(ae.Message+ae.Op, "secret-ticket") {
		t.Errorf("the ticket leaked into the error: %q / %q", ae.Message, ae.Op)
	}
}

// A JSON answer without a usable ticket fails without a GET. A ticket that does not fit a URL path segment is not sent.
func TestDownloadZipToRejectsJSONWithoutTicket(t *testing.T) {
	for name, body := range map[string]string{
		"no ticket":    `{"ok":true}`,
		"empty":        `{"ticket":""}`,
		"path escape":  `{"ticket":"../../x"}`,
		"not JSON":     `<html>`,
		"denied (200)": `{"dataAccessDenied":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			var gets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					gets.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			c := New(srv.URL, "k", 5*time.Second, false)
			var buf bytes.Buffer
			err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 0)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if name == "denied (200)" && !IsPermissionDenied(err) {
				t.Errorf("a soft-gate denial must be a permission error: %v", err)
			}
			if n := gets.Load(); n != 0 {
				t.Errorf("no GET may be sent without a valid ticket (%d sent)", n)
			}
		})
	}
}

func TestDownloadZipToAnalysisUsesAnalysisRoute(t *testing.T) {
	c, seen := zipTicketServer(t, "t1", http.StatusOK, "PK\x03\x04zip")

	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipAnalysis, []int64{3}, nil, &buf, 0); err != nil {
		t.Fatalf("DownloadZipTo: %v", err)
	}
	want := []string{
		`POST /api/v1/projects/Abc123/documents/analysis-zip {"documentIds":[3],"folderIds":[]}`,
		`GET /api/v1/projects/Abc123/documents/analysis-zip/t1`,
	}
	if got := seen(); !slices.Equal(got, want) {
		t.Errorf("requests: %v", got)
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

// A proxy may rewrite the ticket answer's Content-Type. A body starting with '{' (after optional whitespace or a
// UTF-8 BOM) is still read as a ticket, because a ZIP never starts that way.
func TestDownloadZipToTicketWithoutJSONType(t *testing.T) {
	for _, answer := range []string{`{"ticket":"t1"}`, " \n" + `{"ticket":"t1"}`, "\xef\xbb\xbf" + `{"ticket":"t1"}`} {
		testTicketWithoutJSONType(t, answer)
	}
}

func testTicketWithoutJSONType(t *testing.T, answer string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(answer))
			return
		}
		if r.URL.Path != "/api/v1/projects/Abc123/documents/originals-zip/t1" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("PK\x03\x04zip"))
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	if err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 0); err != nil {
		t.Fatalf("%q: DownloadZipTo: %v", answer, err)
	}
	if buf.String() != "PK\x03\x04zip" {
		t.Errorf("%q: body: %q", answer, buf.String())
	}
}

// A 403 on the ticket download means permission or the selection was checked again and refused.
func TestDownloadZipToTicketForbidden(t *testing.T) {
	c, _ := zipTicketServer(t, "t1", http.StatusForbidden, `{"statusCode":403}`)
	var buf bytes.Buffer
	err := c.DownloadZipTo(context.Background(), "Abc123", ZipAnalysis, []int64{1}, nil, &buf, 0)
	if !IsPermissionDenied(err) || !strings.Contains(err.Error(), "checked again when the download started") {
		t.Fatalf("want the ticket 403 guidance, got %v", err)
	}
}

// JSON from the ticket download instead of a ZIP: a soft-gate denial is a permission error, anything else says so.
func TestDownloadZipToJSONFromTicketDownload(t *testing.T) {
	for body, check := range map[string]func(error) bool{
		`{"dataAccessDenied":true}`: IsPermissionDenied,
		`{"something":"else"}`: func(err error) bool {
			return err != nil && strings.Contains(err.Error(), "JSON instead of a ZIP")
		},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"ticket":"t1"}`))
				return
			}
			_, _ = w.Write([]byte(body))
		}))
		c := New(srv.URL, "k", 5*time.Second, false)
		var buf bytes.Buffer
		err := c.DownloadZipTo(context.Background(), "Abc123", ZipResults, []int64{1}, nil, &buf, 0)
		srv.Close()
		if !check(err) {
			t.Errorf("%s: unexpected error %v", body, err)
		}
		if buf.Len() != 0 {
			t.Errorf("%s: nothing may be written: %q", body, buf.String())
		}
	}
}

// A transport failure on the ticket download must not print the ticket (net/http puts the URL into the error).
func TestDownloadZipToTransportErrorHidesTicket(t *testing.T) {
	const ticket = "secret-ticket-123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ticket":"` + ticket + `"}`))
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close() // drop the connection before any response
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "k", 5*time.Second, false)
	var buf bytes.Buffer
	err := c.DownloadZipTo(context.Background(), "Abc123", ZipOriginals, []int64{1}, nil, &buf, 0)
	if err == nil {
		t.Fatal("expected a transport error, got nil")
	}
	if strings.Contains(err.Error(), ticket) {
		t.Errorf("the ticket leaked into the error: %v", err)
	}
}
