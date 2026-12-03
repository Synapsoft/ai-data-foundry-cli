package tools

import (
	"context"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// maxToolItems caps how many items a tool output carries inline.
// It keeps a list body from swallowing the conversation context on huge projects (millions of documents). Over the cap,
// items are cut and the total count plus truncated are reported so the user knows the list was cut.
const maxToolItems = 100

// Common holds the fields every operational tool output embeds.
// Notice injection is handled by the withUpdateNotice wrapper in Register.
type Common struct {
	UpdateNotice string `json:"update_notice,omitempty" jsonschema:"New aidf version notice (relay it to the user when present)"`
}

// opsContext is the result of the preparation every operational tool shares (project resolution).
type opsContext struct {
	projectID string
}

// prepareOps resolves project_id (explicit value → default → the only project the key's user owns).
// The resolved value is interpolated into URL paths, so ops.ResolveProjectID validates its format first.
func prepareOps(ctx context.Context, client *api.Client, cfg *config.Config, explicit string) (*opsContext, error) {
	projectID, err := ops.ResolveProjectID(ctx, client, cfg, explicit)
	if err != nil {
		return nil, err
	}
	return &opsContext{projectID: projectID}, nil
}

// capItems cuts a slice to maxToolItems and returns (cut slice, total count, whether it was cut).
func capItems[T any](items []T) ([]T, int, bool) {
	total := len(items)
	if total <= maxToolItems {
		return items, total, false
	}
	return items[:maxToolItems], total, true
}
