// Package archive safely extracts result ZIPs (zip-slip protection).
package archive

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxZipEntries caps the number of ZIP entries extracted (defense against file-count zip bombs). Zero-byte entries
// do not consume the cumulative byte cap, so the byte cap alone cannot stop an attack that exhausts inodes
// with millions of empty entries. AIDF results are a semi-trusted source, so the cap is generous (a var so tests can lower it).
var maxZipEntries = 10000

// ExtractFile extracts the ZIP file at zipPath under destDir and returns the absolute paths
// of the regular files created. The ZIP body is not loaded into memory (zip.OpenReader), so large
// results are extracted with constant memory.
//
// Security: each entry's final path must stay within destDir (zip-slip protection); `..` and absolute-path
// entries are rejected. destDir is assumed to be normalized and absolute by the caller (tools).
// If maxBytes>0, extraction stops with an error as soon as cumulative output exceeds the cap (zip-bomb defense).
// The check uses bytes actually written, not sizes declared in entry headers (defends against forged headers). maxBytes<=0 means unlimited.
func ExtractFile(zipPath, destDir string, maxBytes int64) ([]string, error) {
	return extractFile(zipPath, destDir, &budget{maxBytes: maxBytes})
}

// ExtractNested extracts like ExtractFile, then unpacks each resulting .zip file one more level
// into a sibling directory named <the name without .zip> and deletes that .zip. AIDF export
// nests text_results.zip and image_results.zip inside the ZIP.
// Byte and entry caps are shared by outer and inner archives. Recursion is one level only, so a ZIP inside an inner ZIP stays a file (zip-bomb protection).
func ExtractNested(zipPath, destDir string, maxBytes int64) ([]string, error) {
	b := &budget{maxBytes: maxBytes}
	outer, err := extractFile(zipPath, destDir, b)
	if err != nil {
		return outer, err
	}
	var files []string
	for _, f := range outer {
		if !strings.EqualFold(filepath.Ext(f), ".zip") {
			files = append(files, f)
			continue
		}
		inner, err := extractFile(f, strings.TrimSuffix(f, filepath.Ext(f)), b)
		if err != nil {
			return files, fmt.Errorf("failed to extract nested ZIP %s: %w", filepath.Base(f), err)
		}
		if err := os.Remove(f); err != nil {
			return files, err
		}
		files = append(files, inner...)
	}
	return files, nil
}

// budget is the bytes and entries left for one extraction (including nested ones).
type budget struct {
	maxBytes int64 // <=0 means unlimited
	written  int64
	entries  int
}

func extractFile(zipPath, destDir string, b *budget) ([]string, error) {
	zrc, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open ZIP: %w", err)
	}
	defer func() { _ = zrc.Close() }()
	return extractReader(&zrc.Reader, destDir, b)
}

// extractReader is the extraction core (with zip-slip and zip-bomb defenses).
func extractReader(zr *zip.Reader, destDir string, b *budget) ([]string, error) {
	cleanDest := filepath.Clean(destDir)
	prefix := cleanDest + string(os.PathSeparator)
	var extracted []string

	for _, f := range zr.File {
		// Stop when the entry count exceeds the cap (file-count zip-bomb defense). Files are created only until the cap is reached.
		if b.entries >= maxZipEntries {
			return extracted, fmt.Errorf("ZIP entry count exceeded the limit (%d) (suspected file-count zip bomb)", maxZipEntries)
		}
		b.entries++
		// Always reject absolute-path entries (defensive).
		if filepath.IsAbs(f.Name) || strings.HasPrefix(f.Name, "/") {
			return extracted, fmt.Errorf("ZIP entry has an absolute path (rejected): %q", f.Name)
		}
		target := filepath.Join(cleanDest, f.Name)
		// zip-slip protection: reject if target escapes destDir.
		if target != cleanDest && !strings.HasPrefix(target, prefix) {
			return extracted, fmt.Errorf("ZIP entry escapes the destination directory (zip-slip rejected): %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return extracted, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return extracted, err
		}
		// Remaining budget: -1 (unlimited) if maxBytes<=0, otherwise the cap minus the running total.
		remaining := int64(-1)
		if b.maxBytes > 0 {
			remaining = b.maxBytes - b.written
		}
		n, werr := writeEntry(f, target, remaining)
		b.written += n
		if werr != nil {
			return extracted, werr
		}
		extracted = append(extracted, target)
	}
	return extracted, nil
}

// writeEntry writes one ZIP entry to target and returns the number of bytes written.
// remaining<0 means unlimited; remaining>=0 allows at most that many bytes and errors on excess (zip-bomb defense).
func writeEntry(f *zip.File, target string, remaining int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = rc.Close() }()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer func() { _ = out.Close() }()

	if remaining < 0 { // unlimited
		return io.Copy(out, rc)
	}
	// Copy up to remaining+1 to detect excess (exactly remaining passes).
	// If remaining is MaxInt64, +1 overflows to negative, LimitReader reads 0 bytes, and
	// the file is silently truncated, so treat that case as effectively unlimited.
	limit := remaining + 1
	if limit <= 0 { // overflow → unlimited
		return io.Copy(out, rc)
	}
	n, err := io.Copy(out, io.LimitReader(rc, limit))
	if err != nil {
		return n, err
	}
	if n > remaining {
		return n, fmt.Errorf("extracted output exceeded the limit (suspected zip bomb). Adjust AIDF_MAX_RESULT_BYTES")
	}
	return n, nil
}
