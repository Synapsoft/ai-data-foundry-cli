package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// authRecorder is a server on another origin (same host, different port) that records the Authorization it receives.
type authRecorder struct {
	mu    sync.Mutex
	auths []string
}

func (a *authRecorder) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.auths = append(a.auths, r.Header.Get("Authorization"))
		a.mu.Unlock()
		_, _ = w.Write([]byte("PK\x03\x04[]"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (a *authRecorder) requests() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.auths...)
}

// redirectingServer answers every request with a 302 to target + the same path.
func redirectingServer(t *testing.T, target string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Public-release review: net/http re-sends Authorization on a redirect to the same host name on another port
// (and on a downgrade to http://). The API key must go only to base_url, so such redirects must not be followed.
func TestRedirectToOtherOriginDoesNotSendAPIKey(t *testing.T) {
	other := &authRecorder{}
	otherSrv := other.start(t)
	base := redirectingServer(t, otherSrv.URL)
	c := New(base.URL, "secret-key", 5*time.Second, false)

	if _, err := c.ListProjects(context.Background()); err == nil {
		t.Error("ListProjects must fail on a redirect to another origin")
	}
	var buf bytes.Buffer
	if err := c.ExportDocumentTo(context.Background(), "550e8400-e29b-41d4-a716-446655440000", &buf, 0); err == nil {
		t.Error("ExportDocumentTo must fail on a redirect to another origin")
	}
	for _, auth := range other.requests() {
		if auth != "" {
			t.Fatalf("the API key was sent to another origin: %q", auth)
		}
	}
}

// Redirects within base_url's origin (same scheme, host and port) keep working.
func TestRedirectWithinOriginIsFollowed(t *testing.T) {
	var gotAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/projects/summary", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/moved", http.StatusFound)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`[{"publicId":"P1","name":"n"}]`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	projects, err := New(srv.URL, "k", 5*time.Second, false).ListProjects(context.Background())
	if err != nil {
		t.Fatalf("same-origin redirect: %v", err)
	}
	if len(projects) != 1 || gotAuth != "Bearer k" {
		t.Errorf("projects=%v auth=%q", projects, gotAuth)
	}
}
