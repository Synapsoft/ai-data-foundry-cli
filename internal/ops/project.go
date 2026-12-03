package ops

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// ResolveProjectID resolves project_id:
// explicit value → AIDF_DEFAULT_PROJECT_ID → auto-select if the key's user owns exactly one project →
// error with the list if there are several. The server lists owned projects only, so a project joined as a
// member is never auto-selected.
func ResolveProjectID(ctx context.Context, client *api.Client, cfg *config.Config, explicit string) (string, error) {
	// Explicit and environment values are untrusted input, so validate them before interpolating into URLs (security).
	// Auto-selected values come from the list AIDF returned, so they are trusted.
	if explicit != "" {
		if err := ValidateID("project_id", explicit); err != nil {
			return "", err
		}
		return explicit, nil
	}
	if cfg != nil && cfg.DefaultProjectID != "" {
		if err := ValidateID("project_id", cfg.DefaultProjectID); err != nil {
			return "", err
		}
		return cfg.DefaultProjectID, nil
	}

	projects, err := client.ListProjects(ctx)
	if err != nil {
		return "", err
	}
	switch len(projects) {
	case 0:
		return "", errors.New("the API key's user owns no projects. For a project you joined as a member, pass its project_id or run `aidf config set project <id>`")
	case 1:
		return projects[0].ID, nil
	default:
		var b strings.Builder
		b.WriteString("multiple projects are available. Specify project_id:\n")
		for _, p := range projects {
			fmt.Fprintf(&b, "  - %s (%s)\n", p.ID, p.Name)
		}
		return "", errors.New(b.String())
	}
}
