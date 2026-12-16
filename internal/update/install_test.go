package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
)

func TestInstallVerifiesArchiveBeforeReplacingBinary(t *testing.T) {
	var body bytes.Buffer
	gz := gzip.NewWriter(&body)
	archive := tar.NewWriter(gz)
	for _, entry := range []struct{ name, content string }{
		{"../aidf", "ignored"},
		{"aidf", "verified binary"},
	} {
		if err := archive.WriteHeader(&tar.Header{Name: entry.name, Mode: 0755, Size: int64(len(entry.content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	var userAgents []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgents = append(userAgents, r.Header.Get("User-Agent"))
		w.Write(body.Bytes())
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "aidf")
	if err := os.WriteFile(dest, []byte("previous binary"), 0755); err != nil {
		t.Fatal(err)
	}
	checkBinary := func(want string) {
		t.Helper()
		data, err := os.ReadFile(dest)
		if err != nil || string(data) != want {
			t.Fatalf("binary %q, err %v, want %q", data, err, want)
		}
	}
	ctx := context.Background()
	ua := useragent.String("1.2.3", useragent.CLI)
	if err := install(ctx, dest, server.URL, fmt.Sprintf("%064d", 0), "aidf", ua); err == nil {
		t.Fatal("install accepted a mismatched checksum")
	}
	checkBinary("previous binary")
	if err := install(ctx, dest, server.URL, fmt.Sprintf("%x", sha256.Sum256(body.Bytes())), "aidf", ua); err != nil {
		t.Fatal(err)
	}
	checkBinary("verified binary")
	// The binary download sends the same User-Agent as AIDF requests.
	want := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; cli)"
	for _, got := range userAgents {
		if got != want {
			t.Errorf("download User-Agent = %q, want %q", got, want)
		}
	}
	if len(userAgents) != 2 {
		t.Errorf("downloads = %d, want 2", len(userAgents))
	}
}

func TestManifestWithRetiredAssetsCannotUpdateCLI(t *testing.T) {
	m := Manifest{Version: "0.2.2", BaseURL: mirror + "v0.2.2/"}
	m.Assets = append(m.Assets, struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}{Name: "adf-mcp_0.2.2_linux_amd64.tar.gz", SHA256: fmt.Sprintf("%064d", 1)})
	if _, _, err := m.Asset(); err == nil {
		t.Fatal("manifest accepted a retired binary")
	}
}

func TestUpdateLockReleasedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.lock")
	first, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Lock(path); err == nil {
		second.Close()
		t.Error("concurrent update acquired lock")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	retry, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	retry.Close()
}
