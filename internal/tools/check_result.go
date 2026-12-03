package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CheckResultInput is the check_result tool input.
type CheckResultInput struct {
	DocumentUUID string `json:"document_uuid" jsonschema:"document_uuid of an earlier parse_file job"`
	OutputDir    string `json:"output_dir,omitempty" jsonschema:"Where to save the result ZIP and extracted files (default AIDF_OUTPUT_DIR). Files go in a new <uuid> subdirectory marked with a .aidf-result file; only marked subdirectories are deleted after AIDF_RESULT_TTL"`
}

// checkResultHandler checks the status of a started job once (no polling).
// When finished it exports and extracts, returning the same shape as a completed parse_file (shared helper);
// otherwise it returns a handle with the current status.
func checkResultHandler(client *api.Client, cfg *config.Config) func(context.Context, *mcp.CallToolRequest, CheckResultInput) (*mcp.CallToolResult, ParseFileOutput, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CheckResultInput) (*mcp.CallToolResult, ParseFileOutput, error) {
		if err := ops.ValidateDocumentUUID(in.DocumentUUID); err != nil {
			return nil, ParseFileOutput{}, err
		}
		outputDir, err := ops.ResolveOutputDir(cfg, in.OutputDir)
		if err != nil {
			return nil, ParseFileOutput{}, err
		}
		// Clean up expired result directories (best effort).
		ops.CleanupExpired(outputDir, cfg.ResultTTL)

		r, err := ops.Check(ctx, client, cfg, in.DocumentUUID, outputDir)
		if errors.Is(err, ops.ErrRetrieveTimeout) {
			return nil, ParseFileOutput{}, fmt.Errorf("collecting the result did not finish within the time limit (%s). Try check_result again shortly", cfg.PollTimeout)
		}
		if err != nil {
			return nil, ParseFileOutput{}, err
		}
		return nil, parseOutputFrom(r, cfg), nil
	}
}
