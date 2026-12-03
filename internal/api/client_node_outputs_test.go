package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const nodeOutputsJSON = `{"runId":"7c1d","flowId":"3f0c","canDownload":true,"outputs":[
 {"nodeId":"AnalyzeDocument-m0cN3","outputName":"zip_file","kind":"file","status":"stored","sizeBytes":1048576,"contentType":"application/zip","fileName":"계약서.zip","storedAt":"2026-11-16T01:00:00.000Z","expiresAt":"2026-11-23T01:00:00.000Z"},
 {"nodeId":"Chunker-c","outputName":"chunks","kind":"value","status":"too_large","sizeBytes":700000000,"contentType":"application/json","fileName":null,"storedAt":null,"expiresAt":"2026-11-23T01:00:00.000Z"}]}`

func TestListNodeOutputsParsesList(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		_, _ = w.Write([]byte(nodeOutputsJSON))
	}))
	defer srv.Close()

	list, err := New(srv.URL, "k", 5*time.Second, false).ListNodeOutputs(context.Background(), "3f0c", "7c1d")
	if err != nil {
		t.Fatal(err)
	}
	if got != "GET /api/v1/external/flows/3f0c/runs/7c1d/outputs" {
		t.Errorf("request: %s", got)
	}
	if !list.CanDownload || len(list.Outputs) != 2 || len(list.Raw) == 0 {
		t.Fatalf("list: %+v", list)
	}
	want := NodeOutput{NodeID: "Chunker-c", OutputName: "chunks", Kind: "value", Status: NodeOutputTooLarge, SizeBytes: 700000000,
		ContentType: "application/json", ExpiresAt: "2026-11-23T01:00:00.000Z"}
	if list.Outputs[1] != want {
		t.Errorf("null becomes empty: %+v", list.Outputs[1])
	}
}

func TestDownloadNodeOutputStreamsBodyAndName(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.EscapedPath(), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="contract.zip"; filename*=UTF-8''%EA%B3%84%EC%95%BD%EC%84%9C.zip`)
		_, _ = w.Write([]byte("PK-bytes"))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	file, err := New(srv.URL, "k", 5*time.Second, false).DownloadNodeOutputTo(context.Background(), "3f0c", "7c1d", "Analyze-1", "category_a.b_result", &buf, 100)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/external/flows/3f0c/runs/7c1d/outputs/Analyze-1/category_a.b_result" || gotAuth != "Bearer k" {
		t.Errorf("request: %s %q", gotPath, gotAuth)
	}
	if buf.String() != "PK-bytes" || file.SizeBytes != 8 || file.ContentType != "application/zip" || file.FileName != "계약서.zip" {
		t.Errorf("must use the UTF-8 name from filename*: %+v %q", file, buf.String())
	}
}

// Path segments are escaped. Validation is the caller's job, but the client alone keeps the path from changing.
func TestDownloadNodeOutputEscapesSegments(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
	}))
	defer srv.Close()
	_, _ = New(srv.URL, "k", 5*time.Second, false).DownloadNodeOutputTo(context.Background(), "3f0c", "7c1d", "a/../b", "x?y#z", &bytes.Buffer{}, 0)
	if got != "/api/v1/external/flows/3f0c/runs/7c1d/outputs/a%2F..%2Fb/x%3Fy%23z" {
		t.Errorf("escape: %s", got)
	}
}

func TestDownloadNodeOutputRejectsOversize(t *testing.T) {
	for _, chunked := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if chunked {
				w.(http.Flusher).Flush()
			}
			_, _ = w.Write([]byte("0123456789"))
		}))
		var buf bytes.Buffer
		_, err := New(srv.URL, "k", 5*time.Second, false).DownloadNodeOutputTo(context.Background(), "f", "r", "n", "o", &buf, 5)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "too large") {
			t.Errorf("chunked=%v: exceeding the limit is an error: %v", chunked, err)
		}
		if buf.Len() > 6 {
			t.Errorf("chunked=%v: must read only up to limit+1 bytes: %d", chunked, buf.Len())
		}
	}
}

func TestDownloadNodeOutputErrorCodes(t *testing.T) {
	cases := []struct {
		status int
		body   string
		code   string
		want   string
	}{
		{403, `{"code":"NODE_OUTPUT_FULL_VIEW_REQUIRED"}`, CodeNodeOutputFullViewRequired, "Only project admins"},
		{404, `{"code":"NODE_OUTPUT_NOT_FOUND"}`, CodeNodeOutputNotFound, "has no output"},
		{409, `{"code":"NODE_OUTPUT_PENDING"}`, CodeNodeOutputPending, "Try again shortly"},
		{409, `{"code":"NODE_OUTPUT_TOO_LARGE","sizeBytes":700000000}`, CodeNodeOutputTooLarge, "700000000 bytes"},
		{410, `{"code":"NODE_OUTPUT_EXPIRED","expiredAt":"2026-11-23T01:00:00.000Z"}`, CodeNodeOutputExpired, "expired 2026-11-23T01:00:00Z). Run the flow again"},
		{410, `{"code":"NODE_OUTPUT_EXPIRED","expiredAt":"<script>"}`, CodeNodeOutputExpired, "(410 NODE_OUTPUT_EXPIRED). Run the flow again"},
		{404, `{"statusCode":404}`, "", "Run record not found"},
		{404, `{"statusCode":404,"message":"Project not found","error":"Not Found"}`, "", "not a member of the flow's project"},
		{403, `{"statusCode":403}`, "", "No permission to view the flow"},
		{400, `{"statusCode":400}`, "", "Invalid output query"},
		{503, `{"code":"WORKFLOW_UNAVAILABLE"}`, CodeWorkflowUnavailable, "workflow engine"},
		{401, `{}`, "", "authentication failed"},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		var buf bytes.Buffer
		_, err := New(srv.URL, "secret-key", 5*time.Second, false).DownloadNodeOutputTo(context.Background(), "f", "r", "n", "o", &buf, 0)
		srv.Close()
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != c.status || ae.Code != c.code || !strings.Contains(ae.Message, c.want) {
			t.Errorf("%d %s: %#v", c.status, c.body, err)
			continue
		}
		if strings.Contains(ae.Message, "secret-key") || buf.Len() != 0 {
			t.Errorf("%d: key leaked or the error body was written: %q %q", c.status, ae.Message, buf.String())
		}
	}
}

// Redirects are not followed. The key is not sent even to another port of the same host name, and the received body is not written as the output.
func TestDownloadNodeOutputDoesNotFollowRedirect(t *testing.T) {
	var otherCalled bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherCalled = true
		_, _ = w.Write([]byte("<html>login</html>"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/login", http.StatusFound)
	}))
	defer srv.Close()
	var buf bytes.Buffer
	_, err := New(srv.URL, "secret-key", 5*time.Second, false).DownloadNodeOutputTo(context.Background(), "f", "r", "n", "o", &buf, 0)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusFound || !strings.Contains(ae.Message, "redirected") {
		t.Errorf("a redirect is an error: %v", err)
	}
	if otherCalled || buf.Len() != 0 {
		t.Errorf("followed the redirect or wrote the body: called=%v body=%q", otherCalled, buf.String())
	}
}

func TestListNodeOutputsNotFoundText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := New(srv.URL, "k", 5*time.Second, false).ListNodeOutputs(context.Background(), "f", "r")
	if err == nil || !strings.Contains(err.Error(), "running runs have no record yet") {
		t.Errorf("404 message: %v", err)
	}
}
