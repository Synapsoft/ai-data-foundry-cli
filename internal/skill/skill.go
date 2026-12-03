// Package skill installs the aidf agent skill embedded in the binary into the
// user skill folders of agent hosts (Claude Code, Codex).
package skill

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	aidfplugin "github.com/Synapsoft/ai-data-foundry-cli/plugins/aidf"
)

// Name is the skill folder name inside a skills folder.
const Name = "aidf"

// marker records the CLI version that wrote the folder. Its presence means aidf owns the folder.
const marker = ".aidf-install"

const embedRoot = "skills/aidf"

// Target is one skills folder. The skill goes to Root/aidf.
type Target struct {
	Host string // claude, codex or dir
	Root string
}

// Path is the skill folder.
func (t Target) Path() string { return filepath.Join(t.Root, Name) }

// ErrNotOwned means the skill folder exists but aidf did not write it.
var ErrNotOwned = errors.New("not installed by aidf")

// Claude is the Claude Code user skills folder: $CLAUDE_CONFIG_DIR/skills, default ~/.claude/skills.
// found reports whether Claude Code looks installed (its config folder exists).
func Claude() (t Target, found bool, err error) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Target{}, false, err
		}
		dir = filepath.Join(home, ".claude")
	}
	return Target{Host: "claude", Root: filepath.Join(dir, "skills")}, isDir(dir), nil
}

// Codex is the user skills folder Codex reads, ~/.agents/skills.
// found reports whether Codex looks installed ($CODEX_HOME or ~/.codex exists).
func Codex() (t Target, found bool, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Target{}, false, err
	}
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	return Target{Host: "codex", Root: filepath.Join(home, ".agents", "skills")}, isDir(codexHome), nil
}

// Status reports whether the skill folder exists, whether aidf wrote it, and the CLI version it recorded.
func Status(t Target) (version string, exists, owned bool, err error) {
	info, err := os.Stat(t.Path())
	if errors.Is(err, os.ErrNotExist) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	if !info.IsDir() {
		return "", true, false, nil
	}
	b, err := os.ReadFile(filepath.Join(t.Path(), marker))
	if errors.Is(err, os.ErrNotExist) {
		return "", true, false, nil
	}
	if err != nil {
		return "", true, false, err
	}
	return strings.TrimSpace(string(b)), true, true, nil
}

// Install writes the embedded skill to t.Path() and records version. It replaces a folder
// that aidf wrote before; another folder with the same name is replaced only with force.
// The new folder is staged next to the old one and swapped in by rename.
func Install(t Target, version string, force bool) error {
	dest := t.Path()
	_, exists, owned, err := Status(t)
	if err != nil {
		return err
	}
	if exists && !owned && !force {
		return fmt.Errorf("%s: %w", dest, ErrNotOwned)
	}
	if err := os.MkdirAll(t.Root, 0o755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(t.Root, ".aidf-skill-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := write(staged, version); err != nil {
		return err
	}
	if !exists {
		return os.Rename(staged, dest)
	}
	old := staged + ".old"
	if err := os.Rename(dest, old); err != nil {
		return err
	}
	if err := os.Rename(staged, dest); err != nil {
		if restoreErr := os.Rename(old, dest); restoreErr != nil {
			return fmt.Errorf("%w; restore %s to %s by hand: %v", err, old, dest, restoreErr)
		}
		return err
	}
	return os.RemoveAll(old)
}

func write(dir, version string) error {
	files, err := fs.Sub(aidfplugin.Skill, embedRoot)
	if err != nil {
		return err
	}
	err = fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, marker), []byte(version+"\n"), 0o644)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
