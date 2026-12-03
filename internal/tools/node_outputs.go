package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ListNodeOutputsInput is the list_node_outputs input.
type ListNodeOutputsInput struct {
	FlowID string `json:"flow_id" jsonschema:"Flow id"`
	RunID  string `json:"run_id" jsonschema:"Run id: the run_id returned by test_run or a trace id from list_traces"`
}

// NodeOutputItem is one output. Only items whose status is stored can be downloaded.
type NodeOutputItem struct {
	NodeID      string `json:"node_id" jsonschema:"Stage id in the spec (stages[].id)"`
	OutputName  string `json:"output_name" jsonschema:"Stage output name (an outputs name from list_stages)"`
	Kind        string `json:"kind" jsonschema:"file (original file) or value (untruncated value as JSON)"`
	Status      string `json:"status" jsonschema:"pending (uploading), stored (downloadable), too_large (not stored, over the size cap), expired (past retention)"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
	FileName    string `json:"file_name,omitempty"`
	StoredAt    string `json:"stored_at,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
}

// ListNodeOutputsOutput is the list_node_outputs result.
type ListNodeOutputsOutput struct {
	Common
	FlowID      string           `json:"flow_id"`
	RunID       string           `json:"run_id"`
	CanDownload bool             `json:"can_download" jsonschema:"Whether originals can be downloaded (true only for project admins)"`
	Outputs     []NodeOutputItem `json:"outputs"`
	Count       int              `json:"count" jsonschema:"Total number of outputs"`
	Truncated   bool             `json:"truncated,omitempty" jsonschema:"true if outputs was cut to 100"`
	Message     string           `json:"message"`
}

// DownloadNodeOutputInput is the download_node_output input.
type DownloadNodeOutputInput struct {
	FlowID         string `json:"flow_id" jsonschema:"Flow id"`
	RunID          string `json:"run_id" jsonschema:"Run id: the run_id returned by test_run or a trace id from list_traces"`
	NodeID         string `json:"node_id" jsonschema:"Stage id (stages[].id from describe_flow)"`
	OutputName     string `json:"output_name" jsonschema:"Output name (an outputs name from list_stages, or output_name from list_node_outputs)"`
	OutputDir      string `json:"output_dir,omitempty" jsonschema:"Where to save (default AIDF_OUTPUT_DIR). Files go in a new <uuid> subdirectory marked with a .aidf-result file; only marked subdirectories are deleted after AIDF_RESULT_TTL"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to wait for the transfer (default AIDF_ZIP_TIMEOUT)"`
}

// DownloadNodeOutputOutput is the download_node_output result. Content is not inlined; only the path is returned.
type DownloadNodeOutputOutput struct {
	Common
	Path        string `json:"path" jsonschema:"Absolute path of the saved file, under output_dir/<uuid>/<node_id>/<output_name>/"`
	NodeID      string `json:"node_id"`
	OutputName  string `json:"output_name"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Message     string `json:"message"`
}

func listNodeOutputsHandler(client *api.Client) opsHandler[ListNodeOutputsInput, ListNodeOutputsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListNodeOutputsInput) (*mcp.CallToolResult, ListNodeOutputsOutput, error) {
		if err := errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateID("run_id", in.RunID)); err != nil {
			return nil, ListNodeOutputsOutput{}, err
		}
		list, err := client.ListNodeOutputs(ctx, in.FlowID, in.RunID)
		if err != nil {
			return nil, ListNodeOutputsOutput{}, err
		}
		items := make([]NodeOutputItem, len(list.Outputs))
		for i, o := range list.Outputs {
			items[i] = NodeOutputItem(o)
		}
		capped, total, truncated := capItems(items)
		return nil, ListNodeOutputsOutput{
			FlowID: in.FlowID, RunID: in.RunID, CanDownload: list.CanDownload,
			Outputs: capped, Count: total, Truncated: truncated,
			Message: nodeOutputsMessage(list),
		}, nil
	}
}

// nodeOutputsMessage looks at the list and says what to do next.
func nodeOutputsMessage(list *api.NodeOutputs) string {
	if len(list.Outputs) == 0 {
		return "No outputs are stored. If the run just finished, check again shortly. Outputs are kept only for runs by the AIDF bridge user."
	}
	count := map[string]int{}
	for _, o := range list.Outputs {
		count[o.Status]++
	}
	var notes []string
	if !list.CanDownload {
		notes = append(notes, "You are not a project admin, so originals cannot be downloaded (only the list is visible).")
	} else if count[api.NodeOutputStored] > 0 {
		notes = append(notes, "Download items whose status is stored with download_node_output using their node_id and output_name.")
	}
	if count[api.NodeOutputPending] > 0 {
		notes = append(notes, fmt.Sprintf("%d pending item(s) are still uploading; check again shortly.", count[api.NodeOutputPending]))
	}
	if count[api.NodeOutputExpired] > 0 {
		notes = append(notes, fmt.Sprintf("%d expired item(s) were deleted after the retention period. Run test_run again if you need them.", count[api.NodeOutputExpired]))
	}
	if count[api.NodeOutputTooLarge] > 0 {
		notes = append(notes, fmt.Sprintf("%d too_large item(s) exceeded the storage cap and were not kept.", count[api.NodeOutputTooLarge]))
	}
	return strings.Join(notes, " ")
}

func downloadNodeOutputHandler(client *api.Client, cfg *config.Config) opsHandler[DownloadNodeOutputInput, DownloadNodeOutputOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in DownloadNodeOutputInput) (*mcp.CallToolResult, DownloadNodeOutputOutput, error) {
		ref := ops.NodeOutputRef{FlowID: in.FlowID, RunID: in.RunID, NodeID: in.NodeID, OutputName: in.OutputName}
		_, terr := timeoutArg(in.TimeoutSeconds)
		if err := errors.Join(ref.Validate(), terr); err != nil {
			return nil, DownloadNodeOutputOutput{}, err
		}
		outputDir, err := ops.ResolveOutputDir(cfg, in.OutputDir)
		if err != nil {
			return nil, DownloadNodeOutputOutput{}, err
		}
		limit := ops.ZipTimeout(cfg, in.TimeoutSeconds)
		saved, err := ops.DownloadNodeOutput(ctx, client, cfg, ref, outputDir, limit)
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, DownloadNodeOutputOutput{}, fmt.Errorf("the output transfer did not finish within the time limit (%s). Increase timeout_seconds", limit)
		}
		if err != nil {
			return nil, DownloadNodeOutputOutput{}, err
		}
		return nil, DownloadNodeOutputOutput{
			Path: saved.Path, NodeID: ref.NodeID, OutputName: ref.OutputName,
			ContentType: saved.ContentType, SizeBytes: saved.SizeBytes,
			Message: "Downloaded the original output. Read the file at path for its content. It is deleted automatically after AIDF_RESULT_TTL.",
		}, nil
	}
}

// registerNodeOutputTools registers the run output tools (original per-stage outputs).
func registerNodeOutputTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "list_node_outputs",
		Description: "Lists the original per-stage outputs (untruncated) left by one run. run_id is the run_id returned by test_run or a trace id from list_traces. " +
			"node_id is stages[].id from describe_flow and output_name is an output name from list_stages. " +
			"status is one of pending (uploading), stored (downloadable), too_large (not stored, over the size cap), expired (deleted after retention); items disappear after expires_at. " +
			"get_trace_nodes returns truncated previews, so when you need the original, check this list and download it with download_node_output. Only project admins (can_download) can download originals.",
	}, withUpdateNotice(listNodeOutputsHandler(client), notice,
		func(o *ListNodeOutputsOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name: "download_node_output",
		Description: "Downloads the original of one run output to output_dir/<uuid>/<node_id>/<output_name>/ and returns the local path (path). Content is not inlined, so read path. " +
			"run_id is the run_id returned by test_run or a trace id from list_traces, node_id is stages[].id from describe_flow, and output_name is an output name from list_stages. " +
			"If it is still uploading (NODE_OUTPUT_PENDING), call again shortly; if retention has passed (NODE_OUTPUT_EXPIRED), run test_run again. " +
			"Over-cap outputs (NODE_OUTPUT_TOO_LARGE) cannot be downloaded, and non-admins get NODE_OUTPUT_FULL_VIEW_REQUIRED. Downloaded files are deleted automatically after AIDF_RESULT_TTL.",
	}, withUpdateNotice(downloadNodeOutputHandler(client, cfg), notice,
		func(o *DownloadNodeOutputOutput, n string) { o.UpdateNotice = n }))
}
