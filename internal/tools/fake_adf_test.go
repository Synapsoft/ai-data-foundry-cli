package tools

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// fakeAIDF is an AIDF backend stub for tools tests. Responses per endpoint are configured as fields.
type fakeAIDF struct {
	mu sync.Mutex

	projectsJSON string // GET /projects/summary
	uploadJSON   string // POST .../documents/upload
	runJSON      string // POST /jobs/run-selected
	runStatus    int    // when non-zero, run-selected answers with this status code

	statusSeq      []string // returned by /status in order (the last value repeats)
	statusIdx      int
	statusHTTPCode int // when !=0, /status answers with this code (error simulation)
	statusFailLeft int // when >0, /status returns 503 this many times (transient error simulation)

	exportZip     []byte        // /export 200 body
	export409Left int           // remaining times /export returns 409
	export409Body string        // body of those 409 responses (empty: no body)
	exportDelay   time.Duration // when >0, /export delays the body this long after the 200 headers (stall simulation)

	// Observation counters and captures
	uploadCalls    int
	runCalls       int
	statusCalls    int
	exportCalls    int
	lastUploadPath string
	lastRunBody    string // last run-selected request body

	// For operational tools: "METHOD /api/v1/..." → response. Unregistered paths are 404.
	ops map[string]opsRoute
	// opsSeen records the calls handled by ops, in order.
	opsSeen []opsCall
}

// opsRoute is the response of an operational route stub. status 0 means 200.
// When delay>0, the 200 headers are sent first and the body is delayed that long to simulate a stall.
type opsRoute struct {
	status      int
	body        string
	delay       time.Duration
	contentType string // response Content-Type. Empty leaves it to net/http sniffing
}

// opsCall is a request observed by the stub (for checking captured body and query).
type opsCall struct {
	method string
	path   string
	query  string
	body   string
}

// route builds an ops map key (matches by path, without query).
func route(method, path string) string { return method + " " + path }

// routeQ builds an ops map key including the query. Use it to verify behavior distinguished only by query,
// such as "which folder was checked": a route registered with this key answers only when the query matches
// exactly, so a regression that queries the wrong id surfaces as a 404.
func routeQ(method, path, query string) string { return method + " " + path + "?" + query }

// seen returns the first call observed for key.
func (f *fakeAIDF) seen(key string) *opsCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.opsSeen {
		if route(f.opsSeen[i].method, f.opsSeen[i].path) == key {
			return &f.opsSeen[i]
		}
	}
	return nil
}

// opsCallCount returns the total number of calls handled by ops.
func (f *fakeAIDF) opsCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opsSeen)
}

func (f *fakeAIDF) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p := req.URL.Path
		switch {
		case p == "/api/v1/projects/summary":
			_, _ = w.Write([]byte(f.projectsJSON))
		case strings.HasSuffix(p, "/documents/upload"):
			f.uploadCalls++
			f.lastUploadPath = p
			_, _ = w.Write([]byte(f.uploadJSON))
		case p == "/api/v1/jobs/run-selected":
			f.runCalls++
			b, _ := io.ReadAll(req.Body)
			f.lastRunBody = string(b)
			if f.runStatus != 0 {
				w.WriteHeader(f.runStatus)
			}
			_, _ = w.Write([]byte(f.runJSON))
		case strings.HasSuffix(p, "/status"):
			f.statusCalls++
			if f.statusFailLeft > 0 {
				f.statusFailLeft--
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if f.statusHTTPCode != 0 {
				w.WriteHeader(f.statusHTTPCode)
				return
			}
			idx := f.statusIdx
			if idx >= len(f.statusSeq) {
				idx = len(f.statusSeq) - 1
			}
			f.statusIdx++
			fmt.Fprintf(w, `{"status":%q}`, f.statusSeq[idx])
		case strings.HasSuffix(p, "/export"):
			f.exportCalls++
			if f.export409Left > 0 {
				f.export409Left--
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, f.export409Body)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			if f.exportDelay > 0 {
				// Send the 200 headers first, then delay the body to simulate a stall.
				w.WriteHeader(http.StatusOK)
				if fl, ok := w.(http.Flusher); ok {
					fl.Flush()
				}
				time.Sleep(f.exportDelay)
			}
			_, _ = w.Write(f.exportZip)
		default:
			// Look up a route with an exact query (routeQ) first, then fall back to the path-only route.
			// In tests that register only query routes, a wrong query surfaces as a 404.
			r, ok := f.ops[routeQ(req.Method, p, req.URL.RawQuery)]
			if !ok {
				r, ok = f.ops[route(req.Method, p)]
			}
			if ok {
				b, _ := io.ReadAll(req.Body)
				f.opsSeen = append(f.opsSeen, opsCall{method: req.Method, path: p, query: req.URL.RawQuery, body: string(b)})
				if r.contentType != "" {
					w.Header().Set("Content-Type", r.contentType)
				}
				if r.status != 0 {
					w.WriteHeader(r.status)
				}
				if r.delay > 0 {
					// Send the headers first, then delay the body to create a stall (same approach as the export path).
					if fl, fok := w.(http.Flusher); fok {
						fl.Flush()
					}
					time.Sleep(r.delay)
				}
				_, _ = w.Write([]byte(r.body))
				return
			}
			http.Error(w, "unexpected path: "+p+"?"+req.URL.RawQuery, http.StatusNotFound)
		}
	}
}

// start brings up the fake server and returns an api.Client pointing at it, plus cleanup.
func (f *fakeAIDF) start(t *testing.T) *api.Client {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "test-key", 2*time.Second, false)
}

// zipWith builds the bytes of a single-entry ZIP.
func zipWith(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fastCfg builds a test config with fast polling.
func fastCfg(outputDir string, pollTimeout time.Duration) *config.Config {
	return &config.Config{
		OutputDir:    outputDir,
		PollTimeout:  pollTimeout,
		PollInterval: time.Millisecond,
		HTTPTimeout:  2 * time.Second,
	}
}

// writeInput creates a temporary input file for upload and returns its path.
func writeInput(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
