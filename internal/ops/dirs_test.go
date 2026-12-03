package ops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Real RFC-4122 UUIDs for test fixtures (result directory name = AIDF document_uuid).
const (
	uuidA = "550e8400-e29b-41d4-a716-446655440000"
	uuidB = "6ba7b810-9dad-11d1-80b4-00c04fd430c8"
)

// mkOldDir creates a directory name under parent and sets its mtime age in the past.
func mkOldDir(t *testing.T, parent, name string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(parent, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return age_(t, p, age)
}

// mkOldResultDir is mkOldDir for a directory aidf created (holds ResultDirMarker).
func mkOldResultDir(t *testing.T, parent, name string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(parent, name)
	if err := makeResultDir(p); err != nil {
		t.Fatal(err)
	}
	return age_(t, p, age)
}

func age_(t *testing.T, p string, age time.Duration) string {
	t.Helper()
	old := time.Now().Add(-age)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCleanupExpiredRemovesOldUUIDDirs(t *testing.T) {
	out := t.TempDir()
	oldDir := mkOldResultDir(t, out, uuidA, 48*time.Hour)
	freshDir := filepath.Join(out, uuidB)
	if err := makeResultDir(freshDir); err != nil { // mtime = now
		t.Fatal(err)
	}

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Errorf("expired uuid directory was not deleted")
	}
	if _, err := os.Stat(freshDir); err != nil {
		t.Errorf("fresh directory was deleted: %v", err)
	}
}

func TestCleanupPreservesNonUUIDDirs(t *testing.T) {
	out := t.TempDir()
	nonUUID := mkOldResultDir(t, out, "user docs", 48*time.Hour) // even with the marker // contains a space → not a uuid

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(nonUUID); err != nil {
		t.Errorf("old non-uuid directory was deleted (failed to protect foreign entries): %v", err)
	}
}

func TestCleanupPreservesPlainNamedDirs(t *testing.T) {
	// When output_dir is a shared or existing directory, ordinary subdirectories not owned by aidf
	// (docs, build, .git, ...) must not be deleted even if their mtime exceeds the TTL.
	// safeIDPattern (^[A-Za-z0-9._-]+$) matches all such names, so cleanup must target only strict UUIDs.
	out := t.TempDir()
	names := []string{"docs", "build", "node_modules", ".git"}
	for _, name := range names {
		mkOldResultDir(t, out, name, 48*time.Hour) // even with the marker
	}

	CleanupExpired(out, 24*time.Hour)

	for _, name := range names {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("non-UUID directory %q was deleted (failed to limit to owned artifacts): %v", name, err)
		}
	}
}

func TestCleanupPreservesFiles(t *testing.T) {
	out := t.TempDir()
	fp := filepath.Join(out, uuidA) // UUID-shaped name, but a file, so not a target (protected by the IsDir guard)
	if err := os.WriteFile(fp, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(fp, old, old)

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(fp); err != nil {
		t.Errorf("regular file was deleted (only directories are targets): %v", err)
	}
}

func TestCleanupDisabledWhenTTLZero(t *testing.T) {
	out := t.TempDir()
	oldDir := mkOldResultDir(t, out, uuidA, 48*time.Hour)

	CleanupExpired(out, 0)

	if _, err := os.Stat(oldDir); err != nil {
		t.Errorf("nothing must be deleted when ttl<=0: %v", err)
	}
}

func TestCleanupDoesNotFollowSymlinks(t *testing.T) {
	// Even if a uuid-named directory symlink in output_dir points to an external directory,
	// cleanupExpired must not delete it or touch the external target.
	// (DirEntry.IsDir has Lstat semantics, so a symlink is false → skipped; os.RemoveAll does not follow links either.)
	out := t.TempDir()
	external := t.TempDir()
	externalFile := filepath.Join(external, "keep.txt")
	if err := os.WriteFile(externalFile, []byte("external data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := makeResultDir(external); err != nil { // the target even looks like a result directory
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(external, old, old)
	link := filepath.Join(out, uuidA)
	if err := os.Symlink(external, link); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(external); err != nil {
		t.Errorf("external directory behind the symlink was deleted (escaped the boundary): %v", err)
	}
	if _, err := os.Stat(externalFile); err != nil {
		t.Errorf("external file behind the symlink was deleted: %v", err)
	}
}

func TestCleanupSkipsLockedDir(t *testing.T) {
	// Cleanup must not touch a uuid directory that is being retrieved (retrieveResult).
	// If the uuid lock cannot be taken (retrieval in progress), deletion is skipped, removing the retrieve↔cleanup race.
	out := t.TempDir()
	dir := mkOldResultDir(t, out, uuidA, 48*time.Hour)

	unlock := resultLocks.lock(uuidA) // simulate retrieval in progress (uuid lock held)
	CleanupExpired(out, 24*time.Hour)
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("locked (being retrieved) directory was deleted: %v", err)
	}
	unlock()

	CleanupExpired(out, 24*time.Hour) // must be cleaned up after the lock is released
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("expired directory was not cleaned up after the lock was released")
	}
}

func TestCleanupMissingDirNoPanic(t *testing.T) {
	// A nonexistent directory must be a no-op without panic or error (best-effort).
	CleanupExpired(filepath.Join(t.TempDir(), "does-not-exist"), 24*time.Hour)
}

// writeOld writes a file under dir and then pushes dir's mtime into the past (writing a file refreshes it).
func writeOld(t *testing.T, dir, name, content string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-age)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
}

// output_dir can come from the model, so it may point at a directory such as ~/.claude/file-history whose
// entries happen to be UUID-named. Cleanup must delete only directories aidf created (with the marker file),
// never a UUID-named directory it did not create, however old it is.
func TestCleanupPreservesUnmarkedUUIDDirs(t *testing.T) {
	out := t.TempDir()
	foreign := mkOldDir(t, out, uuidA, 48*time.Hour)
	writeOld(t, foreign, "snapshot", "user data", 48*time.Hour)

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(filepath.Join(foreign, "snapshot")); err != nil {
		t.Errorf("an old UUID directory without the aidf marker was deleted: %v", err)
	}
}

// The marker counts only as a regular file. A directory or symlink with the marker name does not make a foreign
// directory deletable.
func TestCleanupMarkerMustBeRegularFile(t *testing.T) {
	out := t.TempDir()
	asDir := filepath.Join(out, uuidA)
	if err := os.MkdirAll(filepath.Join(asDir, ResultDirMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	age_(t, asDir, 48*time.Hour)

	asLink := filepath.Join(out, uuidB)
	if err := os.MkdirAll(asLink, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(t.TempDir(), "marker")
	if err := os.WriteFile(real, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(real, filepath.Join(asLink, ResultDirMarker)) == nil
	age_(t, asLink, 48*time.Hour)

	CleanupExpired(out, 24*time.Hour)

	if _, err := os.Stat(asDir); err != nil {
		t.Errorf("a directory named like the marker made the parent deletable: %v", err)
	}
	if _, err := os.Stat(asLink); linked && err != nil {
		t.Errorf("a symlinked marker made the parent deletable: %v", err)
	}
}

// Every result directory aidf writes carries the marker, so TTL cleanup still covers it.
func TestResultDirsCarryMarker(t *testing.T) {
	out := t.TempDir()
	client := exportServer(t, 0, zipOf(t, [2]string{"r.md", "ok"}))
	if _, err := retrieveResult(context.Background(), client, uuidA, out, 0); err != nil {
		t.Fatal(err)
	}
	if !hasResultMarker(filepath.Join(out, uuidA)) {
		t.Fatal("retrieveResult did not mark its result directory")
	}
	age_(t, filepath.Join(out, uuidA), 48*time.Hour)
	CleanupExpired(out, 24*time.Hour)
	if _, err := os.Stat(filepath.Join(out, uuidA)); !os.IsNotExist(err) {
		t.Errorf("an expired aidf result directory was not cleaned up: %v", err)
	}
}
