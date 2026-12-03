package skill

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// The installed folder must be the repository skill source, file for file, plus the marker.
func TestInstallWritesTheSkillSource(t *testing.T) {
	target := Target{Host: "dir", Root: filepath.Join(t.TempDir(), "skills")}
	if err := Install(target, "1.2.3", false); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join("..", "..", "plugins", "aidf", "skills", "aidf")
	count := 0
	err := filepath.WalkDir(source, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(source, p)
		want, _ := os.ReadFile(p)
		got, err := os.ReadFile(filepath.Join(target.Path(), rel))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs from the source: %v", rel, err)
		}
		count++
		return nil
	})
	if err != nil || count == 0 {
		t.Fatalf("walked %d files: %v", count, err)
	}
	version, exists, owned, err := Status(target)
	if err != nil || !exists || !owned || version != "1.2.3" {
		t.Fatalf("status %q %v %v %v", version, exists, owned, err)
	}
}

func TestInstallReplacesOnlyFoldersItOwns(t *testing.T) {
	target := Target{Host: "dir", Root: t.TempDir()}
	if err := os.MkdirAll(target.Path(), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(target.Path(), "SKILL.md")
	if err := os.WriteFile(mine, []byte("user's own skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(target, "1.0.0", false); !errors.Is(err, ErrNotOwned) {
		t.Fatalf("want ErrNotOwned, got %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "user's own skill" {
		t.Fatal("a folder aidf did not write was changed")
	}
	if err := Install(target, "1.0.0", true); err != nil {
		t.Fatal(err)
	}
	// A stale file from the previous copy must not survive the swap.
	stale := filepath.Join(target.Path(), "stale.md")
	if err := os.WriteFile(stale, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(target, "1.0.1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale file survived: %v", err)
	}
	entries, _ := os.ReadDir(target.Root)
	if len(entries) != 1 {
		t.Fatalf("staging folders left behind: %v", entries)
	}
	if v, _, _, _ := Status(target); v != "1.0.1" {
		t.Fatalf("version %q", v)
	}
}

func TestHostFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	claude, found, err := Claude()
	if err != nil || found || claude.Root != filepath.Join(home, ".claude", "skills") {
		t.Fatalf("claude %+v %v %v", claude, found, err)
	}
	codex, found, err := Codex()
	if err != nil || found || codex.Root != filepath.Join(home, ".agents", "skills") {
		t.Fatalf("codex %+v %v %v", codex, found, err)
	}
	custom := filepath.Join(home, "claude-config")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", custom)
	if claude, found, _ := Claude(); !found || claude.Root != filepath.Join(custom, "skills") {
		t.Fatalf("CLAUDE_CONFIG_DIR ignored: %+v %v", claude, found)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := Codex(); !found {
		t.Fatal("~/.codex not detected")
	}
}
