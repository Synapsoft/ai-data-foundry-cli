package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ParseFileInput is the parse_file tool input.
type ParseFileInput struct {
	Path           string `json:"path" jsonschema:"Absolute path of the file to upload. Must be a path on the machine running the MCP server (the user's local computer); sandbox paths of files attached in chat (such as /mnt/user-data) are not accessible"`
	ProjectID      string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to poll synchronously (default AIDF_POLL_TIMEOUT)"`
	OutputDir      string `json:"output_dir,omitempty" jsonschema:"Where to save the result ZIP and extracted files (default AIDF_OUTPUT_DIR). Files go in a new <uuid> subdirectory marked with a .aidf-result file; only marked subdirectories are deleted after AIDF_RESULT_TTL"`
}

// parseFileHandler chains upload → run → poll → export → extract and returns the result file paths.
// Domain errors are returned as Go errors so the SDK wraps them as IsError tool results;
// timeouts and review waits are not errors but status handles (normal output).
func parseFileHandler(client *api.Client, cfg *config.Config) func(context.Context, *mcp.CallToolRequest, ParseFileInput) (*mcp.CallToolResult, ParseFileOutput, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ParseFileInput) (*mcp.CallToolResult, ParseFileOutput, error) {
		// 1. Validate input
		if err := validateUploadPath(in.Path); err != nil {
			return nil, ParseFileOutput{}, err
		}

		// 2. Resolve project_id and normalize output_dir
		projectID, err := ops.ResolveProjectID(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ParseFileOutput{}, err
		}
		outputDir, err := ops.ResolveOutputDir(cfg, in.OutputDir)
		if err != nil {
			return nil, ParseFileOutput{}, err
		}
		// Clean up expired result directories (best effort), well before writing our own.
		ops.CleanupExpired(outputDir, cfg.ResultTTL)

		// 3-4. Upload → trigger the run (run-selected) and check sentCount==0
		uuid, err := ops.Submit(ctx, client, projectID, in.Path)
		if err != nil {
			return nil, ParseFileOutput{}, err
		}

		// 5-7. Poll → export → extract
		var timeout time.Duration
		if in.TimeoutSeconds > 0 {
			timeout = time.Duration(in.TimeoutSeconds) * time.Second
		}
		r, err := ops.PollAndRetrieve(ctx, client, cfg, uuid, outputDir, timeout)
		if err != nil {
			return nil, ParseFileOutput{}, err
		}
		return nil, parseOutputFrom(r, cfg), nil
	}
}

// validateUploadPath adds MCP-specific access hints to ops.ValidateUploadPath.
// The MCP server runs on the user's machine while chat attachments live in a cloud sandbox, so it explains the difference.
func validateUploadPath(path string) error {
	err := ops.ValidateUploadPath(path)
	var ae *ops.AccessError
	if !errors.As(err, &ae) {
		return err
	}
	if isSandboxPath(path) {
		return fmt.Errorf("cannot access the file: %v — this is a Claude sandbox path (a file attached in chat). The aidf MCP server can only read local files on the computer it runs on, so give a file path on the local disk (for example C:\\Users\\me\\Documents\\file.xlsx) instead of attaching the file in chat", ae.Err)
	}
	return fmt.Errorf("cannot access the file: %v — check that the path exists on the computer running the MCP server (files attached in chat are not accessible)", ae.Err)
}

// isSandboxPath reports whether a path looks like a file path in the Claude (claude.ai/Desktop) cloud sandbox.
// Files attached in chat exist only in the sandbox and cannot be read on the local machine running the MCP server.
func isSandboxPath(path string) bool {
	for _, prefix := range []string{"/mnt/user-data/", "/home/claude/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}
