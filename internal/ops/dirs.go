package ops

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// ResolveOutputDir picks the result directory from input, then config, then default, and normalizes it to an absolute path.
func ResolveOutputDir(cfg *config.Config, override string) (string, error) {
	dir := override
	if dir == "" && cfg != nil {
		dir = cfg.OutputDir
	}
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "aidf-mcp")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("failed to normalize output_dir: %w", err)
	}
	return filepath.Clean(abs), nil
}

// uuidDirPattern matches only the RFC-4122 UUID format (36 characters with hyphens).
// Result directory names are AIDF document_uuids (UUIDs), so to limit destructive cleanup to artifacts
// aidf owns, this strict format is used instead of safeIDPattern (for path safety, ^[A-Za-z0-9._-]+$, too loose).
// This prevents accidentally deleting ordinary directories (docs, build, .git, ...) in a shared output_dir.
var uuidDirPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsResultDirName reports whether name is an aidf result directory (UUID format).
// It must match the UUID format exactly (36 hex characters with hyphens; `..` and path separators cannot appear).
func IsResultDirName(name string) bool {
	return uuidDirPattern.MatchString(name)
}

// ResultDirMarker is the file aidf writes into every result directory it creates (output_dir/<uuid>/).
// output_dir can come from a model's tool call, so it may point at a directory that holds UUID-named entries aidf
// did not create (editor histories, simulator devices, ...). TTL cleanup therefore deletes a directory only when it
// holds this marker as a regular file. Result directories written by aidf 0.4.4 or earlier have no marker and are
// no longer cleaned up automatically.
const ResultDirMarker = ".aidf-result"

// resultDirMarkerText is the marker content. It is informational only; cleanup checks the name and file type.
const resultDirMarkerText = "Created by aidf (https://github.com/Synapsoft/ai-data-foundry-cli).\n" +
	"aidf deletes this directory once it is older than AIDF_RESULT_TTL. Remove this file to keep the directory.\n"

// makeResultDir creates a result directory and writes the marker that makes it eligible for TTL cleanup.
func makeResultDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create result directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ResultDirMarker), []byte(resultDirMarkerText), 0o644); err != nil {
		return fmt.Errorf("failed to create result directory: %w", err)
	}
	return nil
}

// hasResultMarker reports whether dir holds the marker as a regular file (a symlink or directory does not count).
func hasResultMarker(dir string) bool {
	fi, err := os.Lstat(filepath.Join(dir, ResultDirMarker))
	return err == nil && fi.Mode().IsRegular()
}

// CleanupExpired deletes only direct subdirectories of outputDir whose names are UUIDs, that hold the aidf marker
// (ResultDirMarker), and whose mtime is older than ttl. Unmarked or non-UUID directories, files, and unexpired
// entries are untouched, and it never leaves outputDir (direct entries only, no recursion).
// Best-effort: no failure is propagated (cleanup failure never blocks parsing). Disabled if ttl<=0.
func CleanupExpired(outputDir string, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return // outputDir missing or inaccessible → no-op
	}
	cutoff := time.Now().Add(-ttl)
	for _, e := range entries {
		// DirEntry.IsDir has Lstat semantics — directory symlinks are false and excluded.
		if !e.IsDir() {
			continue
		}
		// Only uuid directories (cheap name filter; the marker check below decides ownership).
		if !IsResultDirName(e.Name()) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		// Avoid racing with retrieval (retrieveResult): delete only if the uuid lock can be taken without blocking.
		// If not (retrieval in progress), skip — cleanup is best-effort and retries on the next call.
		unlock, ok := resultLocks.tryLock(e.Name())
		if !ok {
			continue
		}
		// It may have been recreated while acquiring the lock, so recheck mtime (blocks TOCTOU, does not follow symlinks).
		// Only directories aidf created (marker present) are deleted, which protects foreign UUID-named entries.
		p := filepath.Join(outputDir, e.Name())
		if fi, serr := os.Lstat(p); serr == nil && fi.IsDir() && fi.ModTime().Before(cutoff) && hasResultMarker(p) {
			_ = os.RemoveAll(p)
		}
		unlock()
	}
}

// NewResultDirName creates an RFC-4122 v4 UUID to use as a result directory name.
// TTL cleanup (CleanupExpired) deletes only UUID-format directories that hold ResultDirMarker,
// so callers create the directory with makeResultDir. Generated with crypto/rand, with no external dependency.
func NewResultDirName() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to create result directory name: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[v>>4], hex[v&0x0f])
	}
	return string(out), nil
}
