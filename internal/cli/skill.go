package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/skill"
)

// skillResult is one skill folder that aidf wrote.
type skillResult struct {
	Host     string `json:"host"`
	Path     string `json:"path"`
	Previous string `json:"previous_version,omitempty"`
}

var hostNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "dir": "folder"}

func bindSkillInstall(fs *flag.FlagSet) func(context.Context, *call) error {
	claude := fs.Bool("claude", false, "Install for Claude Code ($CLAUDE_CONFIG_DIR or ~/.claude)/skills")
	codex := fs.Bool("codex", false, "Install for Codex (~/.agents/skills)")
	dir := fs.String("dir", "", "Install into this skills folder (creates <folder>/aidf)")
	refresh := fs.Bool("refresh", false, "Only update skill folders that aidf installed before")
	force := fs.Bool("force", false, "Replace an aidf skill folder that aidf did not install")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		var results []skillResult
		var err error
		if *refresh {
			if *claude || *codex || *dir != "" || *force {
				return usageError("--refresh cannot be combined with --claude, --codex, --dir or --force")
			}
			results, err = refreshSkills(c.app.Version)
		} else {
			results, err = installSkills(c.app.Version, *claude, *codex, *dir, *force)
		}
		if err != nil {
			return err
		}
		if c.g.json {
			if results == nil {
				results = []skillResult{}
			}
			return c.printJSON(map[string]any{"version": c.app.Version, "installed": results})
		}
		if len(results) == 0 {
			fmt.Fprintln(c.app.Stdout, "No aidf skill folder needed an update.")
		}
		for _, r := range results {
			fmt.Fprintf(c.app.Stdout, "aidf skill %s for %s: %s\n", c.app.Version, hostNames[r.Host], r.Path)
		}
		if len(results) > 0 {
			c.notice("Restart the agent (or start a new session) to load the skill.")
		}
		return nil
	}
}

func installSkills(version string, claude, codex bool, dir string, force bool) ([]skillResult, error) {
	var targets []skill.Target
	auto := !claude && !codex && dir == ""
	for _, host := range []struct {
		want bool
		find func() (skill.Target, bool, error)
	}{{claude, skill.Claude}, {codex, skill.Codex}} {
		t, found, err := host.find()
		if err != nil {
			return nil, err
		}
		if host.want || (auto && found) {
			targets = append(targets, t)
		}
	}
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		targets = append(targets, skill.Target{Host: "dir", Root: abs})
	}
	if len(targets) == 0 {
		return nil, usageError("Found neither Claude Code (~/.claude) nor Codex (~/.codex). Choose with --claude, --codex or --dir")
	}
	var results []skillResult
	for _, t := range targets {
		previous, _, _, err := skill.Status(t)
		if err != nil {
			return results, err
		}
		if err := skill.Install(t, version, force); err != nil {
			if errors.Is(err, skill.ErrNotOwned) {
				return results, fmt.Errorf("%s already exists and aidf did not install it. Rerun with --force to replace it: %w", t.Path(), err)
			}
			return results, err
		}
		results = append(results, skillResult{Host: t.Host, Path: t.Path(), Previous: previous})
	}
	return results, nil
}

// refreshSkills updates the default skill folders that aidf wrote for another version.
// Folders aidf did not write and folders installed with --dir are left alone.
func refreshSkills(version string) ([]skillResult, error) {
	var results []skillResult
	for _, find := range []func() (skill.Target, bool, error){skill.Claude, skill.Codex} {
		t, _, err := find()
		if err != nil {
			return results, err
		}
		previous, _, owned, err := skill.Status(t)
		if err != nil {
			return results, err
		}
		if !owned || (previous == version && version != "dev") {
			continue
		}
		if err := skill.Install(t, version, false); err != nil {
			return results, err
		}
		results = append(results, skillResult{Host: t.Host, Path: t.Path(), Previous: previous})
	}
	return results, nil
}

// refreshSkillsWith runs the newly installed binary so the skill it embeds is the one written.
func refreshSkillsWith(ctx context.Context, exe string) ([]skillResult, error) {
	cmd := exec.CommandContext(ctx, exe, "skill", "install", "--refresh", "--json")
	cmd.Env = append(os.Environ(), "AIDF_UPDATE_CHECK=false")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("%s", exit.Stderr)
		}
		return nil, err
	}
	var result struct {
		Installed []skillResult `json:"installed"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, err
	}
	return result.Installed, nil
}
