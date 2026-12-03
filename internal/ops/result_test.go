package ops

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

func zipOf(t *testing.T, entries ...[2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exportServer serves body at /export. If status is non-zero, it responds with that code.
func exportServer(t *testing.T, status int, body []byte) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "k", time.Second, false)
}

// realisticExport has the shape seen in a production end-to-end run (docs/mcp.md usage notes). Pages are not in lexical order.
func realisticExport(t *testing.T) []byte {
	text := zipOf(t,
		[2]string{"docinfo.xml", "<doc/>"},
		[2]string{"doc_10.md", "열"},
		[2]string{"doc_2.md", "둘\n"},
		[2]string{"doc_1.md", "하나"},
		[2]string{"doc_1.json", `{"p":1}`},
		[2]string{"doc_2.json", `{"p":2}`},
		[2]string{"doc_1.xml", "<p/>"},
	)
	images := zipOf(t, [2]string{"doc_1.png", "png1"}, [2]string{"doc_2.PNG", "png2"})
	return zipOf(t, [2]string{"text_results.zip", string(text)}, [2]string{"image_results.zip", string(images)})
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(paths []string) []string {
	var out []string
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}

func TestFetchResultMarkdownConcatenatesInNaturalOrder(t *testing.T) {
	client := exportServer(t, 0, realisticExport(t))
	dest := t.TempDir()
	files, err := FetchResult(context.Background(), client, &config.Config{}, "u1", OutputMarkdown, dest, "계약서")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != filepath.Join(dest, "계약서.md") {
		t.Fatalf("files = %v", files)
	}
	if got := readFile(t, files[0]); got != "하나\n둘\n열" {
		t.Errorf("md = %q, want pages in order 1,2,10", got)
	}
	entries, _ := os.ReadDir(dest)
	if len(entries) != 1 {
		t.Errorf("dest must contain only one md: %d entries", len(entries))
	}
}

func TestFetchResultByExtension(t *testing.T) {
	client := exportServer(t, 0, realisticExport(t))
	cases := map[OutputKind][]string{
		OutputJSON:   {"doc_1.json", "doc_2.json"},
		OutputXML:    {"doc_1.xml", "docinfo.xml"},
		OutputImages: {"doc_1.png", "doc_2.PNG"},
	}
	for kind, want := range cases {
		dest := t.TempDir()
		files, err := FetchResult(context.Background(), client, &config.Config{}, "u1", kind, dest, "x")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if got := names(files); !slices.Equal(got, want) {
			t.Errorf("%s: files = %v, want %v", kind, got, want)
		}
		for _, f := range files {
			if filepath.Dir(f) != dest {
				t.Errorf("%s: without name collisions, files must sit directly under dest: %s", kind, f)
			}
		}
	}
}

func TestFetchResultAllKeepsFlattenedTree(t *testing.T) {
	client := exportServer(t, 0, realisticExport(t))
	dest := t.TempDir()
	files, err := FetchResult(context.Background(), client, &config.Config{}, "u1", OutputAll, dest, "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 9 {
		t.Errorf("file count = %d, want 9 (%v)", len(files), files)
	}
	if got := readFile(t, filepath.Join(dest, "image_results", "doc_1.png")); got != "png1" {
		t.Errorf("image = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dest, "text_results.zip")); !os.IsNotExist(err) {
		t.Errorf("nested ZIPs must not remain")
	}
}

func TestFetchResultZipKeepsExportUnextracted(t *testing.T) {
	body := realisticExport(t)
	dest := filepath.Join(t.TempDir(), "new")
	files, err := FetchResult(context.Background(), exportServer(t, 0, body), &config.Config{}, "u1", OutputZip, dest, "계약서")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dest, "계약서.zip")
	if !slices.Equal(files, []string{want}) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	if readFile(t, want) != string(body) {
		t.Errorf("zip must be the export body as is")
	}
}

func TestFetchResultZipRejectsNonZip(t *testing.T) {
	dest := t.TempDir()
	if _, err := FetchResult(context.Background(), exportServer(t, 0, []byte(`{"dataAccessDenied":true}`)), &config.Config{}, "u1", OutputZip, dest, "x"); err == nil {
		t.Fatal("a non-ZIP response must be an error")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("nothing must be left in dest on failure: %d entries", len(entries))
	}
}

func TestDefaultOutputIsAll(t *testing.T) {
	if DefaultOutput != OutputAll || !slices.Contains(OutputKinds, DefaultOutput) {
		t.Errorf("DefaultOutput = %q", DefaultOutput)
	}
}

func TestFetchResultDuplicateNamesKeepRelativePaths(t *testing.T) {
	body := zipOf(t, [2]string{"a/p.json", "1"}, [2]string{"b/p.json", "2"})
	dest := t.TempDir()
	files, err := FetchResult(context.Background(), exportServer(t, 0, body), &config.Config{}, "u1", OutputJSON, dest, "x")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dest, "a", "p.json"), filepath.Join(dest, "b", "p.json")}
	if !slices.Equal(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
}

func TestFetchResultWithoutMarkdownIsError(t *testing.T) {
	body := zipOf(t, [2]string{"only.json", "{}"})
	dest := t.TempDir()
	if _, err := FetchResult(context.Background(), exportServer(t, 0, body), &config.Config{}, "u1", OutputMarkdown, dest, "x"); err == nil {
		t.Fatal("without .md files it must be an error, not an empty file")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("nothing must be left in dest on failure: %d entries", len(entries))
	}
}

func TestFetchResultPropagatesNotExportable(t *testing.T) {
	client := exportServer(t, http.StatusConflict, []byte(`{"code":"NOT_EXPORTABLE"}`))
	_, err := FetchResult(context.Background(), client, &config.Config{}, "u1", OutputMarkdown, t.TempDir(), "x")
	if !api.IsNotExportable(err) {
		t.Fatalf("409 must come back unchanged as the return-to-polling signal: %v", err)
	}
}

func TestDownloadExportRejectsNonZip(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "u1.zip")
	err := DownloadExport(context.Background(), exportServer(t, 0, []byte(`{"dataAccessDenied":true}`)), &config.Config{}, "u1", dest)
	if err == nil {
		t.Fatal("a non-ZIP body must not be saved")
	}
	if _, serr := os.Stat(dest); !os.IsNotExist(serr) {
		t.Errorf("failed download file was left behind")
	}
}

func TestNaturalCompare(t *testing.T) {
	in := []string{"p10.md", "p2.md", "p1.md", "a/p3.md", "d_0010.md", "d_0002.md"}
	slices.SortFunc(in, naturalCompare)
	want := []string{"a/p3.md", "d_0002.md", "d_0010.md", "p1.md", "p2.md", "p10.md"}
	if !slices.Equal(in, want) {
		t.Errorf("got %v, want %v", in, want)
	}
}
