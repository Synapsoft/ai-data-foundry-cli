package tools

import (
	"context"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// StopAllInput is the stop_all tool input.
type StopAllInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
}

// StopAllOutput is the stop_all result.
type StopAllOutput struct {
	Common
	StoppedCount int    `json:"stopped_count" jsonschema:"Number of documents stopped"`
	Message      string `json:"message"`
}

// stopAllHandler turns off the project's auto-run and stops every queued or in-progress document.
func stopAllHandler(client *api.Client, cfg *config.Config) opsHandler[StopAllInput, StopAllOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in StopAllInput) (*mcp.CallToolResult, StopAllOutput, error) {
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, StopAllOutput{}, err
		}
		res, err := client.StopAll(ctx, pc.projectID)
		if err != nil {
			return nil, StopAllOutput{}, err
		}
		return nil, StopAllOutput{
			StoppedCount: res.StoppedCount,
			Message:      ops.StopAllMessage(res.StoppedCount, "resume_all"),
		}, nil
	}
}

// ResumeAllInput is the resume_all tool input.
type ResumeAllInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
}

// ResumeAllOutput is the resume_all result. Dispatched document ids are capped at 100.
type ResumeAllOutput struct {
	Common
	SentCount             int     `json:"sent_count" jsonschema:"Number of documents sent to the workflow"`
	DispatchedDocumentIDs []int64 `json:"dispatched_document_ids,omitempty" jsonschema:"document_ids that were sent (up to 100)"`
	Truncated             bool    `json:"truncated,omitempty" jsonschema:"true if dispatched_document_ids was cut to 100"`
	Message               string  `json:"message"`
}

// resumeAllHandler turns on the project's auto-run and sends unprocessed documents to the workflow.
// Why sentCount==0 is not an error is explained in ops.ResumeAllMessage.
func resumeAllHandler(client *api.Client, cfg *config.Config) opsHandler[ResumeAllInput, ResumeAllOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ResumeAllInput) (*mcp.CallToolResult, ResumeAllOutput, error) {
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ResumeAllOutput{}, err
		}
		res, err := client.ResumeAll(ctx, pc.projectID)
		if err != nil {
			return nil, ResumeAllOutput{}, err
		}
		ids, _, truncated := capItems(res.DispatchedDocumentIDs)
		return nil, ResumeAllOutput{
			SentCount:             res.SentCount,
			DispatchedDocumentIDs: ids,
			Truncated:             truncated,
			Message:               ops.ResumeAllMessage(res.SentCount),
		}, nil
	}
}

// registerWorkflowControlTools registers the stop-all and resume-all tools.
func registerWorkflowControlTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "stop_all",
		Description: "Turns off the project's auto-run and stops all queued and in-progress documents. It affects the whole project, so call it only after the user confirms.",
	}, withUpdateNotice(stopAllHandler(client, cfg), notice,
		func(o *StopAllOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "resume_all",
		Description: "Sends all unprocessed documents in the project to the workflow. Side effect: it turns on the project's auto-run mode, so documents uploaded afterwards also run automatically. It affects the whole project, so call it only after the user confirms.",
	}, withUpdateNotice(resumeAllHandler(client, cfg), notice,
		func(o *ResumeAllOutput, n string) { o.UpdateNotice = n }))
}
