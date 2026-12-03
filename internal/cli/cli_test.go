package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"
)

// fakeAIDF is an AIDF stub that only knows /projects/summary. Anything but validKey gets 401.
type fakeAIDF struct {
	*httptest.Server
	mu       sync.Mutex
	validKey string
	lastUA   string
	calls    int
}

func newFakeAIDF(t *testing.T) *fakeAIDF {
	t.Helper()
	f := &fakeAIDF{validKey: "good-key"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls++
		f.lastUA = r.Header.Get("User-Agent")
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+f.validKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/projects/summary" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{"publicId":"P1","name":"계약서"},{"publicId":"P2","name":"리포트"}]`))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeAIDF) seen() (userAgent string, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastUA, f.calls
}

type result struct {
	code           int
	stdout, stderr string
}

// isolate keeps tests away from the real keyring, environment variables and config directory.
func isolate(t *testing.T) string {
	t.Helper()
	keyring.MockInit()
	for _, n := range []string{"API_KEY", "BASE_URL", "DEFAULT_PROJECT_ID"} {
		t.Setenv("AIDF_"+n, "")
		t.Setenv("AIDF_"+n, "")
	}
	return t.TempDir()
}

func run(t *testing.T, dir, stdin string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	app := &App{Version: "1.2.3", Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb, ConfigDir: dir}
	code := app.Run(context.Background(), args)
	return result{code, out.String(), errb.String()}
}

func TestProjectsJSONAgainstFake(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)
	t.Setenv("AIDF_API_KEY", "good-key")

	r := run(t, dir, "", "projects", "--json", "--base-url", f.URL)
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", r.code, r.stderr)
	}
	var got struct {
		Projects []struct{ ID, Name string } `json:"projects"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q", r.stdout)
	}
	if len(got.Projects) != 2 || got.Projects[0].ID != "P1" || got.Projects[1].Name != "리포트" {
		t.Errorf("projects = %+v", got.Projects)
	}
	wantUA := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; cli)"
	if ua, _ := f.seen(); ua != wantUA {
		t.Errorf("User-Agent = %q, want %q", ua, wantUA)
	}
	if r.stderr != "" {
		t.Errorf("stderr should be empty on success: %q", r.stderr)
	}
}

func TestGlobalFlagsBeforeCommand(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)
	t.Setenv("AIDF_API_KEY", "good-key")

	r := run(t, dir, "", "--json", "--base-url", f.URL, "projects")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, `{"projects":`) {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

func TestProjectsWithoutKeyIsAuthError(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)

	r := run(t, dir, "", "projects", "--json", "--base-url", f.URL)
	if r.code != ExitAuth {
		t.Fatalf("exit=%d, want %d", r.code, ExitAuth)
	}
	if r.stdout != "" {
		t.Errorf("stdout should be empty on error: %q", r.stdout)
	}
	var e struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.stderr), &e); err != nil {
		t.Fatalf("stderr is not JSON: %q", r.stderr)
	}
	if e.Error.Code != "auth" || e.Error.Exit != ExitAuth || !strings.Contains(e.Error.Message, "aidf login") {
		t.Errorf("error = %+v", e.Error)
	}
	if _, n := f.seen(); n != 0 {
		t.Errorf("must not call AIDF without a key")
	}
}

func TestRejectedKeyIsAuthError(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)
	t.Setenv("AIDF_API_KEY", "bad-key")

	if r := run(t, dir, "", "projects", "--base-url", f.URL); r.code != ExitAuth {
		t.Fatalf("401 should exit 3, got %d (%s)", r.code, r.stderr)
	}
}

func TestLoginStoresVerifiedKeyAndLogoutRemovesIt(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)

	if r := run(t, dir, "bad-key\n", "login", "--base-url", f.URL); r.code != ExitAuth {
		t.Fatalf("login with rejected key exit=%d", r.code)
	}
	if r := run(t, dir, "", "projects", "--base-url", f.URL); r.code != ExitAuth {
		t.Fatalf("a rejected key must not be saved, projects exit=%d", r.code)
	}

	r := run(t, dir, "good-key\n", "login", "--json", "--base-url", f.URL)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"store":"keyring"}` {
		t.Fatalf("login exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if strings.Contains(r.stderr, "good-key") || strings.Contains(r.stdout, "good-key") {
		t.Errorf("key leaked into output")
	}
	if r := run(t, dir, "", "projects", "--base-url", f.URL); r.code != ExitOK {
		t.Fatalf("projects with the saved key failed: %d %s", r.code, r.stderr)
	}

	if r := run(t, dir, "", "logout"); r.code != ExitOK || !strings.Contains(r.stderr, "removed the saved API key") {
		t.Fatalf("logout exit=%d stderr=%q", r.code, r.stderr)
	}
	if r := run(t, dir, "", "projects", "--base-url", f.URL); r.code != ExitAuth {
		t.Fatalf("no key should remain after logout, exit=%d", r.code)
	}
	// With no key to remove, it must not say it removed one.
	if r := run(t, dir, "", "logout"); r.code != ExitOK || strings.Contains(r.stderr, "removed the saved API key") || !strings.Contains(r.stderr, "No saved API key") {
		t.Errorf("second logout: exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestLoginFallsBackToFileWhenKeyringFails(t *testing.T) {
	dir := isolate(t)
	keyring.MockInitWithError(errors.New("no secret service"))
	f := newFakeAIDF(t)

	r := run(t, dir, "good-key", "login", "--base-url", f.URL)
	if r.code != ExitOK || !strings.Contains(r.stderr, "file ") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if r := run(t, dir, "", "projects", "--base-url", f.URL); r.code != ExitOK {
		t.Fatalf("projects with the file-saved key failed: %d %s", r.code, r.stderr)
	}
}

func TestEmptyLoginInputIsUsageError(t *testing.T) {
	dir := isolate(t)
	if r := run(t, dir, "  \n", "login"); r.code != ExitUsage {
		t.Fatalf("exit=%d", r.code)
	}
}

func TestConfigSetGetListAndBaseURLFromFile(t *testing.T) {
	dir := isolate(t)
	f := newFakeAIDF(t)

	if r := run(t, dir, "", "config", "set", "base_url", f.URL+"/"); r.code != ExitOK {
		t.Fatalf("set exit=%d %s", r.code, r.stderr)
	}
	if r := run(t, dir, "", "config", "set", "project", "P1"); r.code != ExitOK {
		t.Fatalf("set exit=%d %s", r.code, r.stderr)
	}
	if r := run(t, dir, "", "config", "get", "project"); r.stdout != "P1\n" {
		t.Errorf("get project = %q", r.stdout)
	}
	r := run(t, dir, "", "--json", "config", "list")
	want := `{"base_url":"` + f.URL + `/","project":"P1"}`
	if strings.TrimSpace(r.stdout) != want {
		t.Errorf("list = %q, want %q", r.stdout, want)
	}

	t.Setenv("AIDF_API_KEY", "good-key")
	if r := run(t, dir, "", "projects"); r.code != ExitOK {
		t.Fatalf("should use base_url from the config file: %d %s", r.code, r.stderr)
	}
}

func TestUsageErrors(t *testing.T) {
	dir := isolate(t)
	cases := [][]string{
		{},
		{"nope"},
		{"config"},
		{"config", "set", "color", "red"},
		{"config", "set", "base_url", "not-a-url"},
		{"config", "set", "project", "../x"},
		{"version", "extra"},
		{"--bogus", "version"},
	}
	for _, args := range cases {
		if r := run(t, dir, "", args...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d, want %d (stderr=%q)", args, r.code, ExitUsage, r.stderr)
		}
	}
}

func TestVersionJSON(t *testing.T) {
	r := run(t, isolate(t), "", "version", "--json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"version":"1.2.3","schema_version":1}` {
		t.Fatalf("exit=%d stdout=%q", r.code, r.stdout)
	}
}

func TestFlagsAfterPositionalArgs(t *testing.T) {
	dir := isolate(t)
	if r := run(t, dir, "", "config", "set", "project", "P9", "--quiet"); r.code != ExitOK || r.stderr != "" {
		t.Fatalf("set exit=%d stderr=%q", r.code, r.stderr)
	}
	if r := run(t, dir, "", "config", "get", "project", "--json"); strings.TrimSpace(r.stdout) != `{"project":"P9"}` {
		t.Errorf("get = %q (stderr=%q)", r.stdout, r.stderr)
	}
	// "--json" after "--" is an argument, not a flag.
	if r := run(t, dir, "", "config", "get", "--", "--json"); r.code != ExitUsage || !strings.Contains(r.stderr, "--json") {
		t.Errorf("everything after -- should be positional: exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	r := run(t, isolate(t), "", "help")
	for _, c := range commands {
		if !strings.Contains(r.stdout, c.name) {
			t.Errorf("help is missing %q", c.name)
		}
	}
}
