package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
)

func TestRequestsCarryUserAgentAndAccept(t *testing.T) {
	seen := map[string]http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.URL.Path] = r.Header.Clone()
		if r.URL.Path == "/api/v1/projects/summary" {
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "k", 5*time.Second, false)
	c.SetUserAgent(useragent.String("1.2.3", useragent.CLI))
	if _, err := c.ListProjects(context.Background()); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if err := c.ExportDocumentTo(context.Background(), "u1", io.Discard, 0); err != nil {
		t.Fatalf("Export: %v", err)
	}

	wantUA := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; cli)"
	list := seen["/api/v1/projects/summary"]
	if got := list.Get("User-Agent"); got != wantUA {
		t.Errorf("User-Agent = %q, want %q", got, wantUA)
	}
	if got := list.Get("Accept"); got != "application/json" {
		t.Errorf("JSON request Accept = %q", got)
	}
	export := seen["/api/v1/external/documents/u1/export"]
	if got := export.Get("Accept"); got != "application/zip" {
		t.Errorf("an Accept already set must not be overwritten, got %q", got)
	}
	if got := export.Get("User-Agent"); got != wantUA {
		t.Errorf("export User-Agent = %q", got)
	}
}
