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

// DownloadZipInput is the download_zip tool input.
type DownloadZipInput struct {
	ProjectID   string  `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Kind        string  `json:"kind" jsonschema:"One of originals (uploaded originals), results (completed output of the workflow's final block, only for documents whose workflow has finished; documents awaiting review are left out), analysis (the ZIP produced by the document analysis block: auto-corrections applied, review edits not applied; included even while running or awaiting review once this run's analysis has finished)"`
	DocumentIDs []int64 `json:"document_ids,omitempty" jsonschema:"document_ids to include directly (up to 50,000)"`
	FolderIDs   []int64 `json:"folder_ids,omitempty" jsonschema:"Folder ids (up to 50,000). Each folder includes its subfolders"`
	OutputDir   string  `json:"output_dir,omitempty" jsonschema:"Where to save the ZIP (default AIDF_OUTPUT_DIR). Files go in a new <uuid> subdirectory marked with a .aidf-result file; only marked subdirectories are deleted after AIDF_RESULT_TTL"`
	// Overall deadline for the ZIP transfer. If AIDF sends only the 200 headers and stalls the body, the call
	// would never end, so a limit must be set somewhere.
	TimeoutSeconds int `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to wait for the ZIP transfer (default AIDF_ZIP_TIMEOUT)"`
}

// DownloadZipOutput is the download_zip result. Content is not inlined; only the path is returned.
type DownloadZipOutput struct {
	Common
	ZipPath       string `json:"zip_path" jsonschema:"Absolute path of the saved ZIP. It is the original ZIP, not extracted"`
	Kind          string `json:"kind"`
	DocumentCount int    `json:"document_count" jsonschema:"Number of document_ids sent in the request"`
	FolderCount   int    `json:"folder_count" jsonschema:"Number of folder_ids sent in the request"`
	Message       string `json:"message"`
}

// downloadZipHandler downloads the originals, results or analysis ZIP for a set of documents/folders and returns only its path.
// Folder ZIPs can be very large, so they are not extracted. The save location is output_dir/<uuid>/, the same as
// parse_file results, so it falls under the existing TTL cleanup.
func downloadZipHandler(client *api.Client, cfg *config.Config) opsHandler[DownloadZipInput, DownloadZipOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in DownloadZipInput) (*mcp.CallToolResult, DownloadZipOutput, error) {
		kind, name, err := ops.ZipKind(in.Kind)
		if err != nil {
			return nil, DownloadZipOutput{}, err
		}
		if err := ops.RequirePositiveIDs("document_ids", in.DocumentIDs); err != nil {
			return nil, DownloadZipOutput{}, err
		}
		if err := ops.RequirePositiveIDs("folder_ids", in.FolderIDs); err != nil {
			return nil, DownloadZipOutput{}, err
		}
		// Validate the selection with the same function as the client so the two layers never disagree.
		// It is called here first to reject bad input before the AIDF round trip and before creating the result directory.
		if err := api.ValidateZipSelection(in.DocumentIDs, in.FolderIDs); err != nil {
			return nil, DownloadZipOutput{}, err
		}

		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, DownloadZipOutput{}, err
		}
		outputDir, err := ops.ResolveOutputDir(cfg, in.OutputDir)
		if err != nil {
			return nil, DownloadZipOutput{}, err
		}
		limit := ops.ZipTimeout(cfg, in.TimeoutSeconds)
		zipPath, err := ops.DownloadZip(ctx, client, cfg, ops.ZipRequest{
			ProjectID:   pc.projectID,
			Kind:        kind,
			FileName:    name,
			DocumentIDs: in.DocumentIDs,
			FolderIDs:   in.FolderIDs,
			OutputDir:   outputDir,
			Timeout:     limit,
		})
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, DownloadZipOutput{}, fmt.Errorf("the ZIP transfer did not finish within the time limit (%s). Increase timeout_seconds or narrow the selection (document_ids, folder_ids)", limit)
		}
		if err != nil {
			return nil, DownloadZipOutput{}, err
		}

		return nil, DownloadZipOutput{
			ZipPath:       zipPath,
			Kind:          string(kind),
			DocumentCount: len(in.DocumentIDs),
			FolderCount:   len(in.FolderIDs),
			Message:       "Downloaded the ZIP. It is the original archive, not extracted; the user can extract it if needed.",
		}, nil
	}
}

// registerDownloadTools registers the bulk download tool.
func registerDownloadTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "download_zip",
		Description: "Downloads the originals (kind=originals), completed workflow results (kind=results) or document analysis output (kind=analysis) of the selected documents/folders as a single ZIP and returns its local path. Folders include their subfolders. kind=analysis is the ZIP the document analysis block produced, as is (auto-corrections applied, review edits not applied, page images and .tex included); documents still running or awaiting review are included once this run's analysis has finished. kind=results includes only documents whose workflow has finished and leaves out documents awaiting review (get their pre-review output with kind=analysis). results and analysis leave out documents without that output; if every selected document is left out, it fails with an error saying there is nothing to download. If the error says the download ticket expired or was already used, call again. The ZIP is not extracted and content is not inlined. If the transfer exceeds timeout_seconds (default AIDF_ZIP_TIMEOUT), it is aborted with an error.",
	}, withUpdateNotice(downloadZipHandler(client, cfg), notice,
		func(o *DownloadZipOutput, n string) { o.UpdateNotice = n }))
}
