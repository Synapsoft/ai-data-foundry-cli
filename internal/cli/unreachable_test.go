package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// deadURL is the address of a just-closed server. Connections are refused.
func deadURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}

func decodeError(t *testing.T, stderr string) Error {
	t.Helper()
	var e struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("stderr is not JSON: %q", stderr)
	}
	return e.Error
}

func TestUnreachableServerJSON(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	dead := deadURL(t)

	r := run(t, dir, "", "projects", "--json", "--base-url", dead)
	if r.code != ExitUnreachable {
		t.Fatalf("exit=%d, want %d (stderr=%s)", r.code, ExitUnreachable, r.stderr)
	}
	e := decodeError(t, r.stderr)
	if e.Code != "server_unreachable" || e.Exit != ExitUnreachable {
		t.Errorf("code=%q exit=%d", e.Code, e.Exit)
	}
	if !strings.Contains(e.Message, dead) || !strings.Contains(e.Message, "--base-url flag") || strings.Contains(e.Message, "dial tcp") {
		t.Errorf("message = %q", e.Message)
	}
	d := e.Details
	if d == nil || d.BaseURL != dead || d.BaseURLSource != "flag" || !strings.Contains(d.Cause, "connection refused") {
		t.Errorf("details = %+v", d)
	}
}

func TestUnreachableServerHumanShowsSourceWithoutInternals(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	dead := deadURL(t)
	t.Setenv("AIDF_BASE_URL", dead)

	r := run(t, dir, minimalSpec, "flow", "apply", "-", "--project", "P1", "--dry-run")
	if r.code != ExitUnreachable {
		t.Fatalf("exit=%d, want %d (stderr=%s)", r.code, ExitUnreachable, r.stderr)
	}
	if !strings.Contains(r.stderr, dead) || !strings.Contains(r.stderr, "environment variable AIDF_BASE_URL") {
		t.Errorf("the address and its source should be shown: %q", r.stderr)
	}
	for _, internal := range []string{"dial tcp", "connection refused", "Post "} {
		if strings.Contains(r.stderr, internal) {
			t.Errorf("human output must not contain internal text %q: %q", internal, r.stderr)
		}
	}
}

func TestUnreachableServerStopsBatch(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	work := t.TempDir()
	var files []string
	for _, n := range []string{"a.pdf", "b.pdf"} {
		p := filepath.Join(work, n)
		if err := os.WriteFile(p, []byte("%PDF"), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}

	args := append([]string{"parse"}, files...)
	args = append(args, "--project", "P1", "--dest", work, "--json", "--base-url", deadURL(t))
	r := run(t, dir, "", args...)
	if r.code != ExitUnreachable {
		t.Fatalf("exit=%d, want %d (stderr=%s)", r.code, ExitUnreachable, r.stderr)
	}
	if e := decodeError(t, lastLine(r.stderr)); e.Code != "server_unreachable" {
		t.Errorf("final batch error code = %q", e.Code)
	}
	if strings.Contains(r.stdout, "dial tcp") {
		t.Errorf("item error must not contain internal text: %q", r.stdout)
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
