package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// stubResponse is the response of one routeFake route.
type stubResponse struct {
	status int
	body   string
}

// routeFake is a project P1 stub that returns responses keyed by "METHOD path".
// Received requests are recorded as "METHOD path?query body". Unknown routes return 404.
type routeFake struct {
	*httptest.Server
	mu       sync.Mutex
	routes   map[string]stubResponse
	requests []string
}

func newRouteFake(t *testing.T, routes map[string]stubResponse) *routeFake {
	t.Helper()
	f := &routeFake{routes: routes}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		target := r.URL.Path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		f.mu.Lock()
		f.requests = append(f.requests, strings.TrimSpace(r.Method+" "+target+" "+string(b)))
		resp, ok := f.routes[r.Method+" "+r.URL.Path]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if resp.status == 0 {
			resp.status = http.StatusOK
		}
		if !strings.HasPrefix(resp.body, "PK") {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(resp.status)
		_, _ = w.Write([]byte(resp.body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *routeFake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// seenMethod returns only the requests received with that method.
func (f *routeFake) seenMethod(method string) []string {
	var out []string
	for _, r := range f.seen() {
		if strings.HasPrefix(r, method+" ") {
			out = append(out, r)
		}
	}
	return out
}

func runRoutes(t *testing.T, f *routeFake, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, "", append(args, "--base-url", f.URL, "--project", "P1")...)
}

// errorCode is error.code of --json failure output.
func errorCode(t *testing.T, stderr string) string {
	t.Helper()
	var got struct {
		Error Error `json:"error"`
	}
	_ = json.Unmarshal([]byte(stderr), &got)
	return got.Error.Code
}
