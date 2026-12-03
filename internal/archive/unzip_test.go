package archive

import (
	"archive/zip"
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeZip builds an in-memory ZIP from name→content entries. Names are stored verbatim.
func makeZip(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatalf("zip create %q: %v", e[0], err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatalf("zip write %q: %v", e[0], err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// extractBytes writes an in-memory ZIP to a temp file and extracts it through the production path (ExtractFile).
func extractBytes(t *testing.T, zipBytes []byte, destDir string, maxBytes int64) ([]string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(p, zipBytes, 0o644); err != nil {
		t.Fatalf("write temp ZIP: %v", err)
	}
	return ExtractFile(p, destDir, maxBytes)
}

func TestExtractNormal(t *testing.T) {
	dest := t.TempDir()
	zipBytes := makeZip(t, [][2]string{
		{"report.md", "# 결과"},
		{"sub/data.txt", "DATA"},
	})

	files, err := extractBytes(t, zipBytes, dest, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("extracted file count: want 2, got %d (%v)", len(files), files)
	}
	for _, p := range files {
		if !filepath.IsAbs(p) {
			t.Errorf("returned path is not absolute: %q", p)
		}
		if !strings.HasPrefix(p, dest) {
			t.Errorf("returned path is outside dest: %q", p)
		}
		if _, err := os.Stat(p); err != nil {
			t.Errorf("file not created: %q (%v)", p, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dest, "report.md"))
	if err != nil || string(b) != "# 결과" {
		t.Errorf("report.md content mismatch: %q (%v)", string(b), err)
	}
	b, err = os.ReadFile(filepath.Join(dest, "sub", "data.txt"))
	if err != nil || string(b) != "DATA" {
		t.Errorf("sub/data.txt content mismatch: %q (%v)", string(b), err)
	}
}

func TestExtractFileMissing(t *testing.T) {
	if _, err := ExtractFile(filepath.Join(t.TempDir(), "no-such.zip"), t.TempDir(), 0); err == nil {
		t.Fatal("expected an error for a nonexistent ZIP path, got nil")
	}
}

func TestExtractRejectsZipSlip(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	zipBytes := makeZip(t, [][2]string{{"../escape.txt", "PWNED"}})

	_, err := extractBytes(t, zipBytes, dest, 0)
	if err == nil {
		t.Fatal("expected an error for a zip-slip entry, got nil")
	}
	// No file may be created in dest's parent (the escape target).
	escaped := filepath.Join(filepath.Dir(dest), "escape.txt")
	if _, statErr := os.Stat(escaped); statErr == nil {
		t.Errorf("zip-slip created a file outside dest: %q", escaped)
	}
}

func TestExtractRejectsAbsolutePath(t *testing.T) {
	dest := t.TempDir()
	zipBytes := makeZip(t, [][2]string{{"/etc/evil.txt", "X"}})
	if _, err := extractBytes(t, zipBytes, dest, 0); err == nil {
		t.Fatal("expected an error for an absolute-path entry, got nil")
	}
}

func TestExtractEmptyZip(t *testing.T) {
	dest := t.TempDir()
	zipBytes := makeZip(t, nil)
	files, err := extractBytes(t, zipBytes, dest, 0)
	if err != nil {
		t.Fatalf("empty ZIP: %v", err)
	}
	if len(files) != 0 {
		t.Errorf("empty ZIP returned paths: %v", files)
	}
}

func TestExtractInvalidZip(t *testing.T) {
	dest := t.TempDir()
	if _, err := extractBytes(t, []byte("not a zip"), dest, 0); err == nil {
		t.Fatal("expected an error for an invalid ZIP, got nil")
	}
}

func TestExtractRejectsZipBomb(t *testing.T) {
	dest := t.TempDir()
	// An entry that is small compressed but large extracted (repeated chars compress well with deflate). Confirms blocking by bytes written, not headers.
	zipBytes := makeZip(t, [][2]string{{"bomb.txt", strings.Repeat("A", 100_000)}})
	if _, err := extractBytes(t, zipBytes, dest, 1000); err == nil {
		t.Fatal("expected an error when extraction exceeds the size cap (1000), got nil")
	}
}

func TestExtractCumulativeCapAcrossEntries(t *testing.T) {
	dest := t.TempDir()
	zipBytes := makeZip(t, [][2]string{
		{"a.txt", strings.Repeat("x", 600)},
		{"b.txt", strings.Repeat("y", 600)},
	})
	// The first entry (600) passes; the second brings the total to 1200 > 1000 → error.
	if _, err := extractBytes(t, zipBytes, dest, 1000); err == nil {
		t.Fatal("expected an error when cumulative extraction exceeds the cap, got nil")
	}
}

func TestExtractRejectsTooManyEntries(t *testing.T) {
	// Zero-byte entries do not consume the cumulative byte cap, so without an entry-count cap
	// a file-count zip bomb (millions of empty entries → inode exhaustion) could not be stopped.
	old := maxZipEntries
	maxZipEntries = 5
	defer func() { maxZipEntries = old }()

	dest := t.TempDir()
	var entries [][2]string
	for i := 0; i < 20; i++ {
		entries = append(entries, [2]string{fmt.Sprintf("f%d.txt", i), ""}) // zero bytes → bypasses the byte cap
	}
	zipBytes := makeZip(t, entries)

	if _, err := extractBytes(t, zipBytes, dest, 0); err == nil {
		t.Fatal("expected an error when the entry count exceeds the cap, got nil (file-count zip bomb)")
	}
}

func TestExtractNoTruncationNearMaxInt64Cap(t *testing.T) {
	// With maxBytes near the int64 max, remaining+1 can overflow so io.LimitReader reads 0 bytes and
	// the file is silently truncated without error. With the overflow guard, content must be preserved intact.
	dest := t.TempDir()
	content := strings.Repeat("Z", 2048)
	zipBytes := makeZip(t, [][2]string{{"big.txt", content}})

	files, err := extractBytes(t, zipBytes, dest, math.MaxInt64)
	if err != nil {
		t.Fatalf("an effectively unlimited cap must pass: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("extracted file count: want 1, got %d", len(files))
	}
	b, err := os.ReadFile(filepath.Join(dest, "big.txt"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if len(b) != len(content) {
		t.Errorf("content truncated: want %d bytes, got %d bytes (overflow truncation)", len(content), len(b))
	}
}

func TestExtractWithinCap(t *testing.T) {
	dest := t.TempDir()
	zipBytes := makeZip(t, [][2]string{{"r.md", "# 작은 결과"}})
	files, err := extractBytes(t, zipBytes, dest, 1_000_000)
	if err != nil {
		t.Fatalf("a ZIP under the cap must pass: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("extracted file count: want 1, got %d", len(files))
	}
}
