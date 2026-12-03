package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

func TestLocalFileName(t *testing.T) {
	long := strings.Repeat("가", 100) + ".zip"
	cases := []struct{ name, contentType, want string }{
		{"계약서.zip", "application/zip", "계약서.zip"},
		{"../../etc/passwd", "", "passwd"},
		{`..\..\Windows\win.ini`, "", "win.ini"},
		{"a:b*c?.txt", "", "a_b_c_.txt"},
		{"tab\there", "", "tab_here"},
		{"..", "application/json", "chunks.json"},
		{"dir/", "", "chunks"},
		{"trailing. ", "", "trailing"},
		{"", "application/json; charset=utf-8", "chunks.json"},
	}
	for _, c := range cases {
		if got := localFileName(c.name, "chunks", c.contentType); got != c.want {
			t.Errorf("localFileName(%q) = %q, want %q", c.name, got, c.want)
		}
	}
	got := localFileName(long, "chunks", "")
	if len(got) > maxFileNameBytes || !strings.HasSuffix(got, ".zip") || !strings.HasPrefix(got, "가") || strings.ContainsRune(got, '�') {
		t.Errorf("long names are cut at a character boundary keeping the extension: %q (%d)", got, len(got))
	}
}

func TestNodeOutputRefValidate(t *testing.T) {
	ok := NodeOutputRef{FlowID: "3f0c", RunID: "7c1d", NodeID: "Analyze-m0cN3", OutputName: "category_a.b_result"}
	if err := ok.Validate(); err != nil {
		t.Errorf("valid value: %v", err)
	}
	for _, bad := range []NodeOutputRef{
		{FlowID: "3f0c", RunID: "7c1d", NodeID: "..", OutputName: "x"},
		{FlowID: "3f0c", RunID: "7c1d", NodeID: "n", OutputName: ".hidden"},
		{FlowID: "3f0c", RunID: "7c1d", NodeID: "n/m", OutputName: "x"},
		{FlowID: "3f0c", RunID: "7c1d", NodeID: "n", OutputName: strings.Repeat("a", 161)},
		{FlowID: "a/b", RunID: "7c1d", NodeID: "n", OutputName: "x"},
		{FlowID: "3f0c", RunID: "", NodeID: "n", OutputName: "x"},
	} {
		if bad.Validate() == nil {
			t.Errorf("must reject: %+v", bad)
		}
	}
}

func outputServer(t *testing.T, h http.HandlerFunc) *api.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "k", 5*time.Second, false)
}

var testRef = NodeOutputRef{FlowID: "3f0c", RunID: "7c1d", NodeID: "Analyze-1", OutputName: "zip_file"}

func TestSaveNodeOutputWritesUnderNodeAndOutput(t *testing.T) {
	client := outputServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="../계약서.zip"`)
		_, _ = w.Write([]byte("PK-bytes"))
	})
	dir := t.TempDir()
	saved, err := SaveNodeOutput(context.Background(), client, &config.Config{}, testRef, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "Analyze-1", "zip_file", "계약서.zip")
	if saved.Path != want || saved.SizeBytes != 8 || saved.ContentType != "application/zip" {
		t.Errorf("saved: %+v", saved)
	}
	if b, _ := os.ReadFile(want); string(b) != "PK-bytes" {
		t.Errorf("content: %q", b)
	}
	// Downloading the same output again replaces the file (no temp file remains).
	if _, err := SaveNodeOutput(context.Background(), client, &config.Config{}, testRef, dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(want))
	if len(entries) != 1 {
		t.Errorf("only one file must remain: %v", entries)
	}
}

// On failure, neither a partial file nor the empty directory created this time remains.
func TestSaveNodeOutputCleansUpOnFailure(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"expired": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"code":"NODE_OUTPUT_EXPIRED"}`))
		},
		"oversize": func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			_, _ = w.Write([]byte(strings.Repeat("x", 100)))
		},
	}
	for name, h := range cases {
		dir := t.TempDir()
		_, err := SaveNodeOutput(context.Background(), outputServer(t, h), &config.Config{MaxResultBytes: 10}, testRef, dir)
		if err == nil {
			t.Errorf("%s: must be an error", name)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: leftover entries: %v", name, entries)
		}
	}
}

// The MCP variant downloads under output_dir/<uuid>/ so TTL cleanup covers it, and removes the whole uuid directory on failure.
func TestDownloadNodeOutputUsesResultDir(t *testing.T) {
	client := outputServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"chunks":[]}`))
	})
	out := t.TempDir()
	saved, err := DownloadNodeOutput(context.Background(), client, &config.Config{}, NodeOutputRef{FlowID: "f", RunID: "r", NodeID: "Chunker-c", OutputName: "chunks"}, out, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(out, saved.Path)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 4 || !IsResultDirName(parts[0]) || parts[1] != "Chunker-c" || parts[2] != "chunks" || parts[3] != "chunks.json" {
		t.Errorf("path: %s", rel)
	}

	failing := outputServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"NODE_OUTPUT_PENDING"}`))
	})
	empty := t.TempDir()
	if _, err := DownloadNodeOutput(context.Background(), failing, &config.Config{}, testRef, empty, time.Minute); err == nil {
		t.Fatal("pending must be an error")
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Errorf("the uuid directory must be removed on failure: %v", entries)
	}
}
