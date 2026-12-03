package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func skillHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("AIDF_UPDATE_CHECK", "false")
	return home
}

func runApp(t *testing.T, version string, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := App{Version: version, ConfigDir: t.TempDir(), Stdout: &stdout, Stderr: &stderr}
	code := app.Run(context.Background(), args)
	return stdout.String(), stderr.String(), code
}

func TestSkillInstallDetectsHosts(t *testing.T) {
	home := skillHome(t)
	if _, stderr, code := runApp(t, "0.4.2", "skill", "install"); code != ExitUsage || !strings.Contains(stderr, "--claude") {
		t.Fatalf("no host: exit %d, %s", code, stderr)
	}
	for _, d := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stdout, stderr, code := runApp(t, "0.4.2", "skill", "install", "--json")
	if code != ExitOK {
		t.Fatalf("exit %d, %s", code, stderr)
	}
	var out struct {
		Version   string
		Installed []skillResult
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Version != "0.4.2" || len(out.Installed) != 2 {
		t.Fatalf("%s %v", stdout, err)
	}
	for _, p := range []string{filepath.Join(home, ".claude", "skills", "aidf", "SKILL.md"), filepath.Join(home, ".agents", "skills", "aidf", "SKILL.md")} {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
}

func TestSkillInstallKeepsForeignFolder(t *testing.T) {
	home := skillHome(t)
	own := filepath.Join(home, ".claude", "skills", "aidf")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runApp(t, "0.4.2", "skill", "install", "--claude"); code == ExitOK || !strings.Contains(stderr, "--force") {
		t.Fatalf("exit %d, %s", code, stderr)
	}
	if _, stderr, code := runApp(t, "0.4.2", "skill", "install", "--claude", "--force"); code != ExitOK {
		t.Fatalf("force: exit %d, %s", code, stderr)
	}
	if _, stderr, code := runApp(t, "0.4.2", "skill", "install", "--refresh", "--claude"); code != ExitUsage {
		t.Fatalf("refresh with target: exit %d, %s", code, stderr)
	}
}

// update refreshes only the skill folders aidf wrote, and only when the version differs.
func TestUpdateRefreshesInstalledSkills(t *testing.T) {
	home := skillHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":"0.2.2","baseUrl":"https://synapfoundry.ai/static/mcp/v0.2.2/","assets":[]}`))
	}))
	defer srv.Close()
	manifestURL = srv.URL
	defer func() { manifestURL = "" }()

	if _, stderr, code := runApp(t, "0.4.1", "skill", "install", "--claude"); code != ExitOK {
		t.Fatalf("exit %d, %s", code, stderr)
	}
	codex := filepath.Join(home, ".agents", "skills", "aidf")
	if err := os.MkdirAll(codex, 0o755); err != nil { // not written by aidf
		t.Fatal(err)
	}
	if stdout, stderr, code := runApp(t, "0.4.2", "update", "--check", "--json"); code != ExitOK || !strings.Contains(stdout, `"skills_updated":[]`) {
		t.Fatalf("--check touched skills: exit %d, %s %s", code, stdout, stderr)
	}
	stdout, stderr, code := runApp(t, "0.4.2", "update", "--json")
	claude := filepath.Join(home, ".claude", "skills", "aidf")
	if code != ExitOK || !strings.Contains(stdout, filepath.ToSlash(claude)) && !strings.Contains(stdout, strings.ReplaceAll(claude, `\`, `\\`)) {
		t.Fatalf("exit %d, %s %s", code, stdout, stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(claude, ".aidf-install")); strings.TrimSpace(string(b)) != "0.4.2" {
		t.Fatalf("marker %q", b)
	}
	if _, err := os.Stat(filepath.Join(codex, ".aidf-install")); err == nil {
		t.Fatal("a folder aidf did not write was refreshed")
	}
	if stdout, _, _ := runApp(t, "0.4.2", "update", "--json"); !strings.Contains(stdout, `"skills_updated":[]`) {
		t.Fatalf("same version refreshed again: %s", stdout)
	}
}
