package ops

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/archive"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// OutputKind is the output name to extract from results (aidf result --output).
type OutputKind string

const (
	OutputMarkdown OutputKind = "md"
	OutputJSON     OutputKind = "json"
	OutputXML      OutputKind = "xml"
	OutputImages   OutputKind = "images"
	OutputAll      OutputKind = "all"
	OutputZip      OutputKind = "zip"
)

// DefaultOutput is the --output default. It keeps the whole extracted tree so no result is discarded.
const DefaultOutput = OutputAll

// OutputKinds lists all accepted output names.
var OutputKinds = []OutputKind{OutputAll, OutputMarkdown, OutputJSON, OutputXML, OutputImages, OutputZip}

// SingleFile reports whether this output produces a single file (<name>.md or <name>.zip). Otherwise it puts multiple files in a directory.
func (k OutputKind) SingleFile() bool {
	return k == OutputMarkdown || k == OutputZip
}

var imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff", ".webp"}

// matches decides by extension whether a file belongs to this output. The server does not guarantee entry names, so extensions are used.
func (k OutputKind) matches(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch k {
	case OutputMarkdown:
		return ext == ".md"
	case OutputJSON:
		return ext == ".json"
	case OutputXML:
		return ext == ".xml"
	case OutputImages:
		return slices.Contains(imageExts, ext)
	default:
		return true
	}
}

// FetchResult downloads a document's result ZIP, extracts nested ZIPs too, places only files matching kind in dest, and returns their paths.
//   - md: concatenates all .md files in natural path order (sort -V) into a single dest/<name>.md. Error if there is no .md.
//   - json, xml, images: places files with that extension directly in dest. If file names collide, all keep their relative paths in the ZIP.
//   - all: places the whole extracted tree in dest with relative paths.
//   - zip: saves the export ZIP unextracted to dest/<name>.zip (nested ZIPs included).
//
// A 409 (not exportable yet) is returned unchanged, so it can be used as the Retriever of PollAndRetrieveWith.
func FetchResult(ctx context.Context, client *api.Client, cfg *config.Config, uuid string, kind OutputKind, dest, name string) ([]string, error) {
	if kind == OutputZip {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return nil, fmt.Errorf("failed to create result directory: %w", err)
		}
		out := filepath.Join(dest, name+".zip")
		if err := exportTo(ctx, client, uuid, out, cfg.MaxResultBytes); err != nil {
			return nil, err
		}
		return []string{out}, nil
	}
	tmp, err := os.MkdirTemp("", "aidf-result-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	zipPath := filepath.Join(tmp, "export.zip")
	if err := exportTo(ctx, client, uuid, zipPath, cfg.MaxResultBytes); err != nil {
		return nil, err
	}
	tree := filepath.Join(tmp, "x")
	files, err := archive.ExtractNested(zipPath, tree, cfg.MaxResultBytes)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create result directory: %w", err)
	}

	var picked []string
	for _, f := range files {
		if kind.matches(f) {
			picked = append(picked, f)
		}
	}
	slices.SortFunc(picked, func(a, b string) int { return naturalCompare(filepath.ToSlash(a), filepath.ToSlash(b)) })

	if kind == OutputMarkdown {
		if len(picked) == 0 {
			return nil, fmt.Errorf("the result has no .md files. Check that the flow produces Markdown (use --output all to get everything)")
		}
		out := filepath.Join(dest, name+".md")
		if err := writeAtomic(out, func(w io.Writer) error { return concatFiles(w, picked) }); err != nil {
			return nil, err
		}
		return []string{out}, nil
	}

	keepTree := kind == OutputAll || hasDuplicateBase(picked)
	written := make([]string, 0, len(picked))
	for _, src := range picked {
		rel := filepath.Base(src)
		if keepTree {
			if rel, err = filepath.Rel(tree, src); err != nil {
				return written, err
			}
		}
		target := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return written, err
		}
		if err := writeAtomic(target, func(w io.Writer) error { return copyFrom(w, src) }); err != nil {
			return written, err
		}
		written = append(written, target)
	}
	return written, nil
}

// DownloadExport saves the result ZIP to path without extracting it.
func DownloadExport(ctx context.Context, client *api.Client, cfg *config.Config, uuid, path string) error {
	return exportTo(ctx, client, uuid, path, cfg.MaxResultBytes)
}

// exportTo atomically writes the export body to path. It does not write anything without a ZIP signature.
func exportTo(ctx context.Context, client *api.Client, uuid, path string, maxBytes int64) error {
	return writeAtomicChecked(path, func(w io.Writer) error {
		return client.ExportDocumentTo(ctx, uuid, w, maxBytes)
	}, verifyZipSignature)
}

func concatFiles(w io.Writer, paths []string) error {
	endsWithNewline := true
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// Keep the last line of one page from joining the first line of the next at page boundaries.
		if !endsWithNewline {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		if len(b) > 0 {
			endsWithNewline = b[len(b)-1] == '\n'
		}
	}
	return nil
}

func copyFrom(w io.Writer, src string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(w, f)
	return err
}

func hasDuplicateBase(paths []string) bool {
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		b := strings.ToLower(filepath.Base(p)) // also collides on case-insensitive file systems (Windows, macOS)
		if seen[b] {
			return true
		}
		seen[b] = true
	}
	return false
}

func writeAtomic(path string, fill func(io.Writer) error) error {
	return writeAtomicChecked(path, fill, nil)
}

// writeAtomicChecked writes to a temp file in the same directory and renames it if check passes.
// Even if cron runs overlap or are interrupted, path only ever shows a complete file.
func writeAtomicChecked(path string, fill func(io.Writer) error, check func(string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".aidf-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if err := fill(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if check != nil {
		if err := check(tmp); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// naturalCompare compares digit runs by numeric value (same order as sort -V: page2 < page10).
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			na, nb := digitPrefix(a), digitPrefix(b)
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if c := cmp.Compare(len(ta), len(tb)); c != 0 {
				return c
			}
			if c := strings.Compare(ta, tb); c != 0 {
				return c
			}
			if c := cmp.Compare(len(na), len(nb)); c != 0 {
				return c
			}
			a, b = a[len(na):], b[len(nb):]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(int(a[0]), int(b[0]))
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func digitPrefix(s string) string {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i]
}
