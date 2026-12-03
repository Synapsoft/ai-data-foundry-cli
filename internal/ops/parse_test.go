package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// The upload response's documentUuid comes from the server and later names output_dir/<uuid>/, which
// retrieval deletes and recreates. A value such as ".." must stop Submit before anything runs.
func TestSubmitRejectsNonUUIDFromServer(t *testing.T) {
	for _, bad := range []string{"..", ".", ".git", "uuid-42"} {
		var runs atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/documents/upload"):
				_, _ = w.Write([]byte(`{"documentId":7,"documentUuid":"` + bad + `"}`))
			default:
				runs.Add(1)
				_, _ = w.Write([]byte(`{"sentCount":1,"dispatchedDocumentIds":[7]}`))
			}
		}))
		in := filepath.Join(t.TempDir(), "in.pdf")
		if err := os.WriteFile(in, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Submit(context.Background(), api.New(srv.URL, "k", time.Second, false), "P1", in)
		srv.Close()
		if err == nil {
			t.Errorf("documentUuid %q: Submit must fail", bad)
		}
		if runs.Load() != 0 {
			t.Errorf("documentUuid %q: nothing may run after an invalid upload response", bad)
		}
	}
}

// retrieveResult deletes output_dir/<uuid> before extracting. With uuid "..", that would be the parent of output_dir.
func TestRetrieveResultRejectsNonUUID(t *testing.T) {
	parent := t.TempDir()
	keep := filepath.Join(parent, "keep.txt")
	if err := os.WriteFile(keep, []byte("user data"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(parent, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	client := exportServer(t, 0, zipOf(t, [2]string{"r.md", "ok"}))
	for _, bad := range []string{"..", ".", ".git"} {
		if _, err := retrieveResult(context.Background(), client, bad, out, 0); err == nil {
			t.Errorf("uuid %q: retrieveResult must fail", bad)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a file next to output_dir was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, ".git")); !os.IsNotExist(err) {
		t.Errorf("a non-UUID result directory was created: %v", err)
	}
}
