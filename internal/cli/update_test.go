package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Even if the mirror's latest release is older than the current one and has no asset for this platform, there is nothing to download, so it reports up to date and exits 0.
func TestUpdateWhenMirrorIsOlder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":"0.2.2","baseUrl":"https://synapfoundry.ai/static/mcp/v0.2.2/","assets":[]}`))
	}))
	defer srv.Close()
	manifestURL = srv.URL
	defer func() { manifestURL = "" }()
	for _, args := range [][]string{{"update", "--check"}, {"update"}, {"update", "--with-plugin"}, {"update", "--check", "--json"}, {"update", "--with-plugin", "--json"}} {
		var stdout, stderr bytes.Buffer
		app := App{Version: "0.4.0", ConfigDir: t.TempDir(), Stdout: &stdout, Stderr: &stderr}
		if code := app.Run(context.Background(), args); code != ExitOK {
			t.Fatalf("%v: exit %d, stderr: %s", args, code, &stderr)
		}
		if args[len(args)-1] == "--json" {
			if !strings.Contains(stdout.String(), `"update_available":false`) || !strings.Contains(stdout.String(), `"plugin_updated":false`) {
				t.Errorf("%v: %s", args, &stdout)
			}
		} else if !strings.Contains(stdout.String(), "Already up to date") {
			t.Errorf("%v: %s", args, &stdout)
		}
		// With nothing to download, it says the plugin was not changed.
		if slices.Contains(args, "--with-plugin") && !strings.Contains(stderr.String(), "The plugin was not changed") {
			t.Errorf("%v stderr: %s", args, &stderr)
		}
	}
}

// aidf update and the automatic daily check send the CLI User-Agent to the mirror, like AIDF requests.
func TestReleaseChecksSendCLIUserAgent(t *testing.T) {
	t.Setenv("AIDF_UPDATE_CHECK", "true")
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("User-Agent"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"version":"0.2.2","baseUrl":"https://synapfoundry.ai/static/mcp/v0.2.2/","assets":[]}`))
	}))
	defer srv.Close()
	manifestURL = srv.URL
	defer func() { manifestURL = "" }()
	for _, args := range [][]string{{"update", "--check"}, {"config", "list"}} {
		var stdout, stderr bytes.Buffer
		app := App{Version: "1.2.3", ConfigDir: t.TempDir(), AutoUpdateCheck: true, Stdout: &stdout, Stderr: &stderr}
		if code := app.Run(context.Background(), args); code != ExitOK {
			t.Fatalf("%v: exit %d, stderr: %s", args, code, &stderr)
		}
	}
	want := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; cli)"
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("manifest requests = %d, want 2", len(seen))
	}
	for _, got := range seen {
		if got != want {
			t.Errorf("User-Agent = %q, want %q", got, want)
		}
	}
}

func TestReleaseNoticePreservesJSON(t *testing.T) {
	t.Setenv("AIDF_UPDATE_CHECK", "true")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "release-check"), []byte("1.2.3"), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := App{
		Version: "1.2.3-dev", ConfigDir: dir, AutoUpdateCheck: true,
		Stdout: &stdout, Stderr: &stderr,
	}
	if code := app.Run(context.Background(), []string{"config", "list", "--json"}); code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", code, &stderr)
	}
	if !json.Valid(stdout.Bytes()) || !strings.Contains(stderr.String(), "aidf v1.2.3 is available") {
		t.Fatalf("stdout: %s, stderr: %s", &stdout, &stderr)
	}

	stderr.Reset()
	if code := app.Run(context.Background(), []string{"config", "list", "--quiet"}); code != ExitOK || stderr.Len() != 0 {
		t.Fatalf("quiet exit %d, stderr: %s", code, &stderr)
	}
	t.Setenv("AIDF_UPDATE_CHECK", "false")
	if code := app.Run(context.Background(), []string{"config", "list"}); code != ExitOK || stderr.Len() != 0 {
		t.Fatalf("disabled exit %d, stderr: %s", code, &stderr)
	}
}

// A Codex marketplace registered from the legacy GitLab URL (before the move to GitHub) is re-registered at the new URL.
func TestMigratableMarketplace(t *testing.T) {
	for source, want := range map[string]bool{
		marketplaceURL: true,
		"https://dev.synap.co.kr/ai-data-foundry/adf-mcp.git": true,
		"https://example.com/other/marketplace.git":           false,
		"": false,
	} {
		if got := migratableMarketplace(source); got != want {
			t.Errorf("migratableMarketplace(%q) = %v, want %v", source, got, want)
		}
	}
}
