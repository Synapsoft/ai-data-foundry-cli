// Package tools defines the MCP tools and registers them on the server.
// The directory/package is named tools so it does not clash with the official SDK package (mcp).
package tools

import (
	"context"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ListProjectsInput takes no input (empty struct).
type ListProjectsInput struct{}

// ListProjectsOutput is the list_projects result.
type ListProjectsOutput struct {
	Projects     []api.Project `json:"projects"`
	UpdateNotice string        `json:"update_notice,omitempty" jsonschema:"New aidf version notice (relay it to the user when present)"`
}

// Register registers every MCP tool on the server (list_projects, parse_file, check_result, ...).
// notice provides the new-version notice (update.Checker.Notice); when nil no notice is attached.
// The notice is wrapped in here rather than in the handlers: a stdio server's stderr is not
// visible to the user, so the tool response the agent always reads is the only channel that is actually seen.
func Register(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_projects",
		Description: "Returns the AIDF projects (publicId, name) the API key's user owns. Projects joined as a member are not listed; pass their project_id explicitly.",
	}, withUpdateNotice(listProjectsHandler(client), notice,
		func(o *ListProjectsOutput, n string) { o.UpdateNotice = n }))

	setParse := func(o *ParseFileOutput, n string) { o.UpdateNotice = n }

	mcp.AddTool(server, &mcp.Tool{
		Name:        "parse_file",
		Description: "Uploads a local file to AIDF, runs the parse/convert workflow, and when it finishes returns the paths of the result files (result_files). Content is not returned inline, so read result_files with Read. path must be a file path on the machine running this MCP server (the user's local computer). Files attached in chat (sandbox paths such as /mnt/user-data) are not accessible, so ask the user for a local disk path.",
	}, withUpdateNotice(parseFileHandler(client, cfg), notice, setParse))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "check_result",
		Description: "Checks the status of an earlier parse_file job (document_uuid) and, if it has finished, retrieves the result and returns result_files. Use it to collect long-running jobs or jobs waiting for human review (HITL).",
	}, withUpdateNotice(checkResultHandler(client, cfg), notice, setParse))

	// Operational tools that wrap existing AIDF APIs as they are (folders, single-document changes, ZIP, stop/resume).
	registerFolderTools(server, client, cfg, notice)
	registerDownloadTools(server, client, cfg, notice)
	registerWorkflowControlTools(server, client, cfg, notice)
	registerDocumentTools(server, client, cfg, notice)
	registerWorkflowReadTools(server, client, cfg, notice)
	registerWorkflowSpecTools(server, client, cfg, notice)
	registerTestRunTools(server, client, cfg, notice)
	registerNodeOutputTools(server, client, cfg, notice)
	registerCategoryTools(server, client, cfg, notice)
}

// withUpdateNotice wraps a handler and injects the new-version notice once into a successful result.
// It is not attached to failures, so it does not blur the error context. notice returns a non-empty
// value only the first time per process, so the notice is not repeated.
func withUpdateNotice[In, Out any](
	h func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error),
	notice func() string,
	set func(*Out, string),
) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error) {
	if notice == nil {
		return h
	}
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		res, out, err := h(ctx, req, in)
		if err == nil {
			if n := notice(); n != "" {
				set(&out, n)
			}
		}
		return res, out, err
	}
}

// listProjectsHandler returns structured output. When CallToolResult is nil the SDK
// fills StructuredContent and the text Content from the Out value.
func listProjectsHandler(client *api.Client) func(context.Context, *mcp.CallToolRequest, ListProjectsInput) (*mcp.CallToolResult, ListProjectsOutput, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ ListProjectsInput) (*mcp.CallToolResult, ListProjectsOutput, error) {
		projects, err := client.ListProjects(ctx)
		if err != nil {
			return nil, ListProjectsOutput{}, err
		}
		return nil, ListProjectsOutput{Projects: projects}, nil
	}
}
