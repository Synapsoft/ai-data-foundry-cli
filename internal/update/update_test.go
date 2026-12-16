package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"0.3.0", "0.2.1", true},
		{"v0.3.0", "0.2.1", true},
		{"1.0.0", "0.9.9", true},
		{"0.2.2", "0.2.1", true},
		{"0.2.1", "0.2.1", false},
		{"0.2.0", "0.2.1", false},      // no notice for a downgrade
		{"0.2.1", "0.2.1-next", false}, // pre-release suffix ignored, treated as equal
		{"0.3.0-rc1", "0.2.1", true},   // latest's suffix is ignored too, numeric comparison
		{"", "0.2.1", false},           // unparsable → no notice
		{"0.3.0", "dev", false},        // dev is unparsable → no notice
		{"garbage", "0.2.1", false},
		{"0.3", "0.2.1", false}, // not three parts → unparsable
	}
	for _, c := range cases {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

// waitNotice polls until the asynchronous check completes.
func waitNotice(t *testing.T, c *Checker) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if v, _ := c.notice.Load().(string); v != "" {
			return c.Notice()
		}
		time.Sleep(10 * time.Millisecond)
	}
	return c.Notice()
}

// The release check sends the same User-Agent as AIDF requests, with the caller's surface.
func TestFetchSendsUserAgent(t *testing.T) {
	for _, surface := range []string{useragent.CLI, useragent.MCP} {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("User-Agent")
			w.Write([]byte(`{"version": "0.9.0"}`))
		}))
		if _, err := New("1.2.3", srv.URL, useragent.String("1.2.3", surface)).Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if want := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; " + surface + ")"; got != want {
			t.Errorf("User-Agent = %q, want %q", got, want)
		}
	}
}

func TestCheckerNoticeOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"version": "0.9.0"}`))
	}))
	defer srv.Close()

	c := New("0.2.1", srv.URL, "")
	c.Start(context.Background())

	notice := waitNotice(t, c)
	if !strings.Contains(notice, "v0.9.0") || !strings.Contains(notice, "install.md") {
		t.Fatalf("unexpected notice text: %q", notice)
	}
	if again := c.Notice(); again != "" {
		t.Fatalf("the second Notice must be empty: %q", again)
	}
}

func TestCheckerNoUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"version": "0.2.1"}`))
	}))
	defer srv.Close()

	c := New("0.2.1", srv.URL, "")
	c.check(context.Background()) // synchronous call guarantees completion
	if v := c.Notice(); v != "" {
		t.Fatalf("notice present for the same version: %q", v)
	}
}

func TestCheckerDevSkips(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.Write([]byte(`{"version": "9.9.9"}`))
	}))
	defer srv.Close()

	c := New("dev", srv.URL, "")
	c.Start(context.Background())
	time.Sleep(50 * time.Millisecond)
	if called {
		t.Fatal("dev builds must not fetch the manifest")
	}
	if v := c.Notice(); v != "" {
		t.Fatalf("notice present for a dev build: %q", v)
	}
}

func TestCheckerServerErrorSilent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New("0.2.1", srv.URL, "")
	c.check(context.Background())
	if v := c.Notice(); v != "" {
		t.Fatalf("notice present despite a server error: %q", v)
	}
}
