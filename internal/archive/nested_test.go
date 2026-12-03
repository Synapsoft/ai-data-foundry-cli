package archive

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func extractNestedBytes(t *testing.T, zipBytes []byte, destDir string, maxBytes int64) ([]string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "export.zip")
	if err := os.WriteFile(p, zipBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	return ExtractNested(p, destDir, maxBytes)
}

func relAll(t *testing.T, base string, files []string) []string {
	t.Helper()
	var out []string
	for _, f := range files {
		r, err := filepath.Rel(base, f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(r))
	}
	slices.Sort(out)
	return out
}

func TestExtractNestedUnpacksInnerZipsOneLevel(t *testing.T) {
	text := makeZip(t, [][2]string{{"doc_0001.md", "p1"}, {"docinfo.xml", "<x/>"}})
	deeper := makeZip(t, [][2]string{{"x.txt", "x"}})
	images := makeZip(t, [][2]string{{"p1.png", "png"}, {"deeper.zip", string(deeper)}})
	outer := makeZip(t, [][2]string{
		{"text_results.zip", string(text)},
		{"image_results.zip", string(images)},
		{"meta.json", "{}"},
	})
	dest := t.TempDir()

	files, err := extractNestedBytes(t, outer, dest, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"image_results/deeper.zip", "image_results/p1.png", "meta.json", "text_results/doc_0001.md", "text_results/docinfo.xml"}
	if got := relAll(t, dest, files); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(dest, "text_results.zip")); !os.IsNotExist(err) {
		t.Errorf("inner ZIPs must be removed after extraction")
	}
}

func TestExtractNestedBudgetIsCumulative(t *testing.T) {
	inner := makeZip(t, [][2]string{{"big.md", strings.Repeat("a", 950)}})
	outer := makeZip(t, [][2]string{{"text_results.zip", string(inner)}})
	if int64(len(inner)) >= 1000 {
		t.Fatalf("fixture precondition: the inner ZIP (%d) must be smaller than the cap", len(inner))
	}
	if _, err := extractNestedBytes(t, outer, t.TempDir(), 1000); err == nil {
		t.Fatal("must error when outer (inner ZIP size) plus inner extracted bytes exceed the cap")
	}
}

func TestExtractNestedRejectsZipSlipInInnerZip(t *testing.T) {
	inner := makeZip(t, [][2]string{{"../../escape.md", "x"}})
	outer := makeZip(t, [][2]string{{"text_results.zip", string(inner)}})
	root := t.TempDir()
	dest := filepath.Join(root, "out")
	if _, err := extractNestedBytes(t, outer, dest, 0); err == nil {
		t.Fatal("zip-slip entries in an inner ZIP must be rejected")
	}
	if _, err := os.Stat(filepath.Join(root, "escape.md")); !os.IsNotExist(err) {
		t.Errorf("a file was created outside the destination")
	}
}
