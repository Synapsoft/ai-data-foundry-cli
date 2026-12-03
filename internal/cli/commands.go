package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/credentials"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

func runVersion(_ context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	if c.g.json {
		return c.printJSON(struct {
			Version       string `json:"version"`
			SchemaVersion int    `json:"schema_version"`
		}{c.app.Version, SchemaVersion})
	}
	_, err := fmt.Fprintf(c.app.Stdout, "aidf %s\n", c.app.Version)
	return err
}

func runProjects(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	projects, err := cl.ListProjects(ctx)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printJSON(struct {
			Projects []api.Project `json:"projects"`
		}{projects})
	}
	tw := tabwriter.NewWriter(c.app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME")
	for _, p := range projects {
		fmt.Fprintf(tw, "%s\t%s\n", p.ID, p.Name)
	}
	return tw.Flush()
}

// maxKeyBytes caps a key read from stdin, protecting memory if a large file is piped by mistake.
const maxKeyBytes = 64 << 10

func runLogin(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	key, err := c.readKey()
	if err != nil {
		return err
	}
	cfg, err := c.config()
	if err != nil {
		return err
	}
	if _, err := c.newClient(cfg, key).ListProjects(ctx); err != nil {
		var ae *api.APIError
		if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
			return authError(fmt.Sprintf("AIDF at %s rejected the API key (401). Not saved", cfg.BaseURL))
		}
		return fmt.Errorf("could not verify the API key, not saved: %w", err)
	}
	store, err := c.credentials()
	if err != nil {
		return err
	}
	src, err := store.Save(key)
	if err != nil {
		return fmt.Errorf("failed to save the API key: %w", err)
	}
	c.notice("saved the API key to %s", describeStore(src, store))
	c.warnEnvOverride()
	if c.g.json {
		return c.printJSON(struct {
			Store credentials.Source `json:"store"`
		}{src})
	}
	return nil
}

func (c *call) readKey() (string, error) {
	var raw string
	if c.app.StdinIsTerminal {
		if c.app.ReadSecret == nil {
			return "", usageError("cannot read a key interactively. Pass it on stdin")
		}
		fmt.Fprint(c.app.Stderr, "API key: ")
		s, err := c.app.ReadSecret()
		fmt.Fprintln(c.app.Stderr)
		if err != nil {
			return "", fmt.Errorf("failed to read the key: %w", err)
		}
		raw = s
	} else {
		b, err := io.ReadAll(io.LimitReader(c.app.Stdin, maxKeyBytes))
		if err != nil {
			return "", fmt.Errorf("failed to read stdin: %w", err)
		}
		raw = string(b)
	}
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", usageError("API key is empty")
	}
	return key, nil
}

func runLogout(_ context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	store, err := c.credentials()
	if err != nil {
		return err
	}
	removed, err := store.Delete()
	if err != nil {
		return fmt.Errorf("failed to delete the API key: %w", err)
	}
	if removed {
		c.notice("removed the saved API key")
	} else {
		c.notice("No saved API key to remove")
	}
	c.warnEnvOverride()
	return nil
}

func (c *call) warnEnvOverride() {
	if config.Env("API_KEY") != "" {
		c.notice("note: AIDF_API_KEY is set in the environment and takes precedence")
	}
}

func describeStore(src credentials.Source, s credentials.Store) string {
	if src == credentials.SourceFile {
		return "file " + s.FilePath + " (OS keyring unavailable)"
	}
	return "OS keyring"
}

// settingKey is one key handled by the config commands. Add new keys only to this table.
type settingKey struct {
	name     string
	field    func(*config.Settings) *string
	validate func(string) error
}

var settingKeys = []settingKey{
	{"base_url", func(s *config.Settings) *string { return &s.BaseURL }, validateBaseURL},
	{"project", func(s *config.Settings) *string { return &s.Project }, func(v string) error { return ops.ValidateID("project", v) }},
}

func findSettingKey(name string) (settingKey, error) {
	names := make([]string, 0, len(settingKeys))
	for _, k := range settingKeys {
		if k.name == name {
			return k, nil
		}
		names = append(names, k.name)
	}
	return settingKey{}, usageError("unknown config key: %s (valid: %s)", name, strings.Join(names, ", "))
}

func validateBaseURL(v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("base_url must be of the form http(s)://host: %q", v)
	}
	return nil
}

func (c *call) loadSettings() (string, config.Settings, error) {
	p, err := c.settingsPath()
	if err != nil {
		return "", config.Settings{}, err
	}
	s, err := config.LoadSettings(p)
	return p, s, err
}

func runConfigList(_ context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	_, s, err := c.loadSettings()
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printJSON(s)
	}
	for _, k := range settingKeys {
		fmt.Fprintf(c.app.Stdout, "%s=%s\n", k.name, *k.field(&s))
	}
	return nil
}

func runConfigGet(_ context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	k, err := findSettingKey(c.args[0])
	if err != nil {
		return err
	}
	_, s, err := c.loadSettings()
	if err != nil {
		return err
	}
	v := *k.field(&s)
	if c.g.json {
		return c.printJSON(map[string]string{k.name: v})
	}
	_, err = fmt.Fprintln(c.app.Stdout, v)
	return err
}

func runConfigSet(_ context.Context, c *call) error {
	if err := c.wantArgs(2); err != nil {
		return err
	}
	k, err := findSettingKey(c.args[0])
	if err != nil {
		return err
	}
	v := strings.TrimSpace(c.args[1])
	if v != "" {
		if err := k.validate(v); err != nil {
			return usageError("%v", err)
		}
	}
	p, s, err := c.loadSettings()
	if err != nil {
		return err
	}
	*k.field(&s) = v
	if err := config.SaveSettings(p, s); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	c.notice("saved %s (%s)", k.name, p)
	return nil
}
