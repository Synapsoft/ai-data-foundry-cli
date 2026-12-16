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
	"strings"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/update"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
)

const marketplaceName = "synap-aidf"
const marketplaceURL = "https://github.com/Synapsoft/ai-data-foundry-cli.git"
const marketplaceRef = "releases"

// manifestURL is the release manifest URL. Empty means the distribution mirror. Tests override it.
var manifestURL = ""

func bindUpdate(fs *flag.FlagSet) func(context.Context, *call) error {
	check := fs.Bool("check", false, "Only check for a new version")
	withPlugin := fs.Bool("with-plugin", false, "Also update the Codex plugin")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if *check && *withPlugin {
			return usageError("--check and --with-plugin cannot be used together")
		}
		if !*check {
			path, err := c.path("update.lock")
			if err != nil {
				return err
			}
			lock, err := update.Lock(path)
			if err != nil {
				return err
			}
			defer lock.Close()
		}
		current := c.app.Version
		m, err := update.New(current, manifestURL, c.userAgent()).Fetch(ctx)
		if err != nil {
			return fmt.Errorf("failed to check for a new version: %w", err)
		}
		latest := strings.TrimPrefix(m.Version, "v")
		var skills []skillResult
		var skillErr error
		available := current == "dev" || updateAvailable(latest, current)
		// Check assets only for the version to install. If the mirror has an older version than the current one, it is already up to date even without that asset.
		if available {
			if _, _, err := m.Asset(); err != nil {
				return err
			}
		}
		if c.app.ConfigDir != "" {
			cacheRelease(filepath.Join(c.app.ConfigDir, "release-check"), latest)
		}
		if !*check && available {
			// After the swap, the new binary runs to update the skill it carries, so capture the path before swapping.
			exe, err := os.Executable()
			if err == nil {
				exe, err = filepath.EvalSymlinks(exe)
			}
			if err != nil {
				return err
			}
			if err := update.Install(ctx, m, c.userAgent()); err != nil {
				return fmt.Errorf("CLI update failed: %w", err)
			}
			current = latest
			skills, skillErr = refreshSkillsWith(ctx, exe)
		} else if !*check {
			skills, skillErr = refreshSkills(current)
		}
		if skillErr != nil {
			return fmt.Errorf("CLI v%s, aidf skill update failed. Run aidf skill install --refresh: %w", strings.TrimPrefix(current, "v"), skillErr)
		}
		pluginUpdated := false
		if *withPlugin {
			switch {
			case strings.TrimPrefix(current, "v") == latest:
				if err := syncCodexPlugin(ctx, latest); err != nil {
					return fmt.Errorf("CLI v%s, but Codex plugin update failed. Retry with aidf update --with-plugin: %w", current, err)
				}
				pluginUpdated = true
			case !available:
				// If the CLI is newer than the latest release (a local build, or a release not yet published), there is nothing to download,
				// and no matching public plugin either. Leave the plugin as is and succeed like update does, but say that nothing changed.
				c.notice("CLI v%s is newer than the latest release v%s, so there is no matching published Codex plugin. The plugin was not changed", strings.TrimPrefix(current, "v"), latest)
			default:
				return fmt.Errorf("no public Codex plugin matches CLI v%s (latest release v%s)", current, latest)
			}
		}
		if c.g.json {
			return c.printJSON(map[string]any{
				"current_version": current, "latest_version": latest,
				"update_available": *check && available, "plugin_updated": pluginUpdated,
				"skills_updated": skillPaths(skills),
			})
		}
		fmt.Fprintf(c.app.Stdout, "CLI %s / latest release %s\n", current, latest)
		for _, s := range skills {
			fmt.Fprintf(c.app.Stdout, "aidf skill updated: %s\n", s.Path)
		}
		if pluginUpdated {
			fmt.Fprintln(c.app.Stdout, "Codex plugin updated. Restart Codex.")
		} else if *check && available {
			fmt.Fprintln(c.app.Stdout, "Run aidf update to update.")
		} else if !available {
			fmt.Fprintln(c.app.Stdout, "Already up to date.")
		}
		return nil
	}
}

// userAgent is the User-Agent for CLI requests to the distribution mirror, the same one AIDF requests send.
func (c *call) userAgent() string { return useragent.String(c.app.Version, useragent.CLI) }

func updateAvailable(latest, current string) bool {
	if latest == "" || current == "" || current == "dev" {
		return false
	}
	current = strings.TrimPrefix(current, "v")
	core, suffix, _ := strings.Cut(current, "-")
	return update.Newer(latest, current) || (core == latest && suffix != "")
}

func (c *call) checkUpdate(ctx context.Context) {
	if !c.app.AutoUpdateCheck || c.g.quiet || c.app.ConfigDir == "" || config.Env("UPDATE_CHECK") == "false" ||
		c.app.Version == "" || c.app.Version == "dev" {
		return
	}
	path := filepath.Join(c.app.ConfigDir, "release-check")
	info, err := os.Stat(path)
	fresh := err == nil && time.Since(info.ModTime()) < 24*time.Hour
	if fresh && info.Size() == 0 {
		fresh = time.Since(info.ModTime()) < time.Hour
	}
	var latest string
	if fresh {
		data, err := os.ReadFile(path)
		if err == nil {
			latest = strings.TrimSpace(string(data))
		}
	} else {
		m, err := update.New(c.app.Version, "", c.userAgent()).Fetch(ctx)
		if err == nil {
			if _, _, err := m.Asset(); err == nil {
				latest = strings.TrimPrefix(m.Version, "v")
			}
		}
		cacheRelease(path, latest)
	}
	if updateAvailable(latest, c.app.Version) {
		c.notice("aidf v%s is available. Update with aidf update.", latest)
	}
}

func skillPaths(skills []skillResult) []string {
	paths := []string{}
	for _, s := range skills {
		paths = append(paths, s.Path)
	}
	return paths
}

func cacheRelease(path, version string) {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".release-check-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(version)
	if tmp.Close() == nil && writeErr == nil {
		_ = os.Rename(tmp.Name(), path)
	}
}

// migratableMarketplace reports whether an existing Git registration may be re-registered:
// the same URL registered without a ref, or the legacy GitLab URL used before the move to GitHub.
func migratableMarketplace(source string) bool {
	return source == marketplaceURL || source == "https://dev.synap.co.kr/ai-data-foundry/adf-mcp.git"
}

func syncCodexPlugin(ctx context.Context, version string) error {
	codex, err := exec.LookPath("codex")
	if err != nil {
		return errors.New("codex executable not found in PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	run := func(out any, args ...string) error {
		cmd := exec.CommandContext(ctx, codex, append([]string{"plugin"}, args...)...)
		data, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && len(exit.Stderr) > 0 {
				return fmt.Errorf("codex %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)))
			}
			return err
		}
		if out != nil {
			return json.Unmarshal(data, out)
		}
		return nil
	}
	var market struct{ InstalledRoot string }
	add := func() error {
		return run(&market, "marketplace", "add", marketplaceURL, "--ref", marketplaceRef, "--json")
	}
	if addErr := add(); addErr != nil {
		if !strings.Contains(addErr.Error(), "already added from a different source") {
			return addErr
		}
		var catalog struct {
			Marketplaces []struct {
				Name              string
				MarketplaceSource struct {
					SourceType string
					Source     string
				}
			}
		}
		if err := run(&catalog, "marketplace", "list", "--json"); err != nil {
			return errors.Join(addErr, err)
		}
		migrate := false
		for _, item := range catalog.Marketplaces {
			if item.Name == marketplaceName && item.MarketplaceSource.SourceType == "git" && migratableMarketplace(item.MarketplaceSource.Source) {
				migrate = true
				break
			}
		}
		if !migrate {
			return addErr
		}
		// Before removing the existing Git registration, check that the new release branch is reachable.
		git := exec.CommandContext(ctx, "git", "ls-remote", "--exit-code", marketplaceURL, "refs/heads/"+marketplaceRef)
		if err := git.Run(); err != nil {
			return errors.Join(addErr, fmt.Errorf("cannot reach the release marketplace: %w", err))
		}
		if err := run(nil, "marketplace", "remove", marketplaceName); err != nil {
			return err
		}
		if err := add(); err != nil {
			return err
		}
	}
	var refresh struct{ Errors []json.RawMessage }
	if err := run(&refresh, "marketplace", "upgrade", marketplaceName, "--json"); err != nil {
		return err
	}
	if len(refresh.Errors) > 0 {
		return fmt.Errorf("Codex marketplace refresh failed: %s", refresh.Errors[0])
	}
	data, err := os.ReadFile(filepath.Join(market.InstalledRoot, "plugins", "aidf", ".codex-plugin", "plugin.json"))
	if err != nil {
		return err
	}
	var plugin struct{ Version string }
	if err := json.Unmarshal(data, &plugin); err != nil {
		return err
	}
	if plugin.Version != version {
		return fmt.Errorf("CLI release %s is not yet published to the Codex marketplace (plugin %s)", version, plugin.Version)
	}
	var installed struct{ Version string }
	if err := run(&installed, "add", "aidf@"+marketplaceName, "--json"); err != nil {
		return err
	}
	if installed.Version != version {
		return fmt.Errorf("installed plugin version %s differs from expected version %s", installed.Version, version)
	}
	return nil
}
