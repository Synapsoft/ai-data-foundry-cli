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

// ── list_stages ───────────────────────────────────────────────────────────────

// ListStagesInput takes no input.
type ListStagesInput struct{}

// ListStagesOutput is the stage catalog.
type ListStagesOutput struct {
	Common
	SpecVersion int                `json:"spec_version"`
	Stages      []api.CatalogStage `json:"stages"`
	Count       int                `json:"count"`
	Truncated   bool               `json:"truncated,omitempty"`
}

func listStagesHandler(client *api.Client) opsHandler[ListStagesInput, ListStagesOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ ListStagesInput) (*mcp.CallToolResult, ListStagesOutput, error) {
		cat, err := client.ListFlowStages(ctx)
		if err != nil {
			return nil, ListStagesOutput{}, err
		}
		stages, total, truncated := capItems(cat.Stages)
		return nil, ListStagesOutput{SpecVersion: cat.SpecVersion, Stages: stages, Count: total, Truncated: truncated}, nil
	}
}

// ── list_flows ────────────────────────────────────────────────────────────────

// ProjectInput is a tool input that takes only a project.
type ProjectInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
}

// ListFlowsOutput is the project's flow list.
type ListFlowsOutput struct {
	Common
	ProjectID string            `json:"project_id"`
	Flows     []api.FlowSummary `json:"flows"`
	Count     int               `json:"count"`
	Truncated bool              `json:"truncated,omitempty"`
}

func listFlowsHandler(client *api.Client, cfg *config.Config) opsHandler[ProjectInput, ListFlowsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectInput) (*mcp.CallToolResult, ListFlowsOutput, error) {
		p, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ListFlowsOutput{}, err
		}
		flows, err := client.ListFlows(ctx, p.projectID)
		if err != nil {
			return nil, ListFlowsOutput{}, err
		}
		items, total, truncated := capItems(flows)
		return nil, ListFlowsOutput{ProjectID: p.projectID, Flows: items, Count: total, Truncated: truncated}, nil
	}
}

// ── get_active_flow / set_active_flow ─────────────────────────────────────────

// GetActiveFlowOutput is the project's active flow. active_flow_id is null when there is none.
type GetActiveFlowOutput struct {
	Common
	ProjectID    string           `json:"project_id"`
	ActiveFlowID *string          `json:"active_flow_id"`
	Flow         *api.FlowSummary `json:"flow"`
	Message      string           `json:"message,omitempty"`
}

func getActiveFlowHandler(client *api.Client, cfg *config.Config) opsHandler[ProjectInput, GetActiveFlowOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectInput) (*mcp.CallToolResult, GetActiveFlowOutput, error) {
		p, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, GetActiveFlowOutput{}, err
		}
		a, err := client.GetActiveFlow(ctx, p.projectID)
		if err != nil {
			return nil, GetActiveFlowOutput{}, err
		}
		out := GetActiveFlowOutput{ProjectID: p.projectID, ActiveFlowID: a.ActiveFlowID, Flow: a.Flow}
		switch {
		case a.ActiveFlowID == nil:
			out.Message = "There is no active flow. Documents will not run in this state. Set one with set_active_flow."
		case a.Flow == nil:
			out.Message = "The active flow id is not in the flow list. Check with list_flows and set it again with set_active_flow."
		}
		return nil, out, nil
	}
}

// SetActiveFlowInput is the set_active_flow input.
type SetActiveFlowInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	FlowID    string `json:"flow_id" jsonschema:"Id of the flow to make active (an id from list_flows)"`
}

// SetActiveFlowOutput is the changed active flow.
type SetActiveFlowOutput struct {
	Common
	ProjectID    string `json:"project_id"`
	ActiveFlowID string `json:"active_flow_id"`
	Message      string `json:"message"`
}

func setActiveFlowHandler(client *api.Client, cfg *config.Config) opsHandler[SetActiveFlowInput, SetActiveFlowOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in SetActiveFlowInput) (*mcp.CallToolResult, SetActiveFlowOutput, error) {
		if err := ops.ValidateID("flow_id", in.FlowID); err != nil {
			return nil, SetActiveFlowOutput{}, err
		}
		p, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, SetActiveFlowOutput{}, err
		}
		id, err := client.SetActiveFlow(ctx, p.projectID, in.FlowID)
		if err != nil {
			return nil, SetActiveFlowOutput{}, err
		}
		return nil, SetActiveFlowOutput{
			ProjectID:    p.projectID,
			ActiveFlowID: id,
			Message:      fmt.Sprintf("Changed the active flow to %s. New incoming documents run with this flow; documents already processed do not run again.", id),
		}, nil
	}
}

// ── list_runs ─────────────────────────────────────────────────────────────────

// ListRunsInput is the list_runs input.
type ListRunsInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous response, to see the next page"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Items per page, 1-100 (default 50)"`
}

// ListRunsOutput is one page of running and queued documents.
type ListRunsOutput struct {
	Common
	ProjectID    string        `json:"project_id"`
	ActiveFlowID *string       `json:"active_flow_id"`
	Items        []api.RunItem `json:"items"`
	TotalCount   *int          `json:"total_count,omitempty" jsonschema:"Total count. Present only on the first page"`
	NextCursor   *string       `json:"next_cursor"`
	HasMore      bool          `json:"has_more"`
	Truncated    bool          `json:"truncated,omitempty" jsonschema:"true if items was cut to 100"`
}

func listRunsHandler(client *api.Client, cfg *config.Config) opsHandler[ListRunsInput, ListRunsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListRunsInput) (*mcp.CallToolResult, ListRunsOutput, error) {
		if in.Limit < 0 || in.Limit > maxToolItems {
			return nil, ListRunsOutput{}, fmt.Errorf("limit must be between 1 and %d: %d", maxToolItems, in.Limit)
		}
		p, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ListRunsOutput{}, err
		}
		page, err := client.ListRuns(ctx, p.projectID, api.RunsQuery{Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, ListRunsOutput{}, err
		}
		items, _, truncated := capItems(page.Items)
		return nil, ListRunsOutput{
			ProjectID:    p.projectID,
			ActiveFlowID: page.ActiveFlowID,
			Items:        items,
			TotalCount:   page.TotalCount,
			NextCursor:   page.NextCursor,
			HasMore:      page.HasMore,
			Truncated:    truncated,
		}, nil
	}
}

// ── describe_flow ─────────────────────────────────────────────────────────────

// DescribeFlowInput is the describe_flow input.
type DescribeFlowInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Project publicId used to find the active flow when flow_id is omitted"`
	FlowID    string `json:"flow_id,omitempty" jsonschema:"Flow id. When omitted, the project's active flow"`
}

// SpecStageOut is a spec stage. from and inputs values are a string or a list of strings, as the server shapes them.
type SpecStageOut struct {
	ID      string         `json:"id"`
	Stage   string         `json:"stage"`
	From    any            `json:"from,omitempty" jsonschema:"Reference connected to the default input (stageId or stageId.outputName). A list of references for list inputs"`
	Inputs  map[string]any `json:"inputs,omitempty" jsonschema:"Slot name → reference or list of references"`
	Options map[string]any `json:"options,omitempty" jsonschema:"Stage options. {\"$masked\": true} is a masked secret"`
}

// DescribeFlowOutput is a flow spec summary. For a manual flow, reasons comes instead of stages.
type DescribeFlowOutput struct {
	Common
	SpecVersion int                `json:"spec_version"`
	Flow        api.SpecFlow       `json:"flow"`
	Revision    int                `json:"revision"`
	Manual      bool               `json:"manual"`
	Reasons     []api.ManualReason `json:"reasons,omitempty"`
	Stages      []SpecStageOut     `json:"stages,omitempty"`
	StageCount  int                `json:"stage_count"`
	Message     string             `json:"message,omitempty"`
}

const manualFlowMessage = "This flow cannot be expressed as a spec (manual). reasons explains why, instead of stages. It cannot be changed with a spec; edit it in the AIDF console editor."

func describeFlowHandler(client *api.Client, cfg *config.Config) opsHandler[DescribeFlowInput, DescribeFlowOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in DescribeFlowInput) (*mcp.CallToolResult, DescribeFlowOutput, error) {
		flowID := in.FlowID
		if flowID == "" {
			p, err := prepareOps(ctx, client, cfg, in.ProjectID)
			if err != nil {
				return nil, DescribeFlowOutput{}, err
			}
			if flowID, err = ops.ActiveFlowID(ctx, client, p.projectID); err != nil {
				if errors.Is(err, ops.ErrNoActiveFlowSet) {
					err = errors.New("the project has no active flow. Pass flow_id or set one first with set_active_flow")
				}
				return nil, DescribeFlowOutput{}, err
			}
		} else if err := ops.ValidateID("flow_id", flowID); err != nil {
			return nil, DescribeFlowOutput{}, err
		}
		spec, err := client.GetFlowSpec(ctx, flowID)
		if err != nil {
			return nil, DescribeFlowOutput{}, err
		}
		// Spec stages are not cut with capItems. This output is the whole flow that is sent back to
		// apply_flow_spec as is, and applying a spec replaces everything, so applying cut stages would delete the missing ones.
		stages := spec.Stages
		out := DescribeFlowOutput{
			SpecVersion: spec.SpecVersion,
			Flow:        spec.Flow,
			Revision:    spec.Revision,
			Manual:      spec.Manual,
			Reasons:     spec.Reasons,
			Stages:      make([]SpecStageOut, len(stages)),
			StageCount:  len(stages),
		}
		for i, s := range stages {
			out.Stages[i] = stageOut(s)
		}
		if spec.Manual {
			out.Message = manualFlowMessage
		}
		return nil, out, nil
	}
}

func stageOut(s api.SpecStage) SpecStageOut {
	o := SpecStageOut{ID: s.ID, Stage: s.Stage, Options: s.Options}
	if s.From != nil {
		o.From = s.From.Value()
	}
	if len(s.Inputs) > 0 {
		o.Inputs = make(map[string]any, len(s.Inputs))
		for k, r := range s.Inputs {
			o.Inputs[k] = r.Value()
		}
	}
	return o
}

// ── list_traces / get_trace / get_trace_nodes ─────────────────────────────────

// ListTracesInput is the list_traces input.
type ListTracesInput struct {
	FlowID    string `json:"flow_id" jsonschema:"Flow id"`
	Page      int    `json:"page,omitempty" jsonschema:"Page (from 1, default 1)"`
	Size      int    `json:"size,omitempty" jsonschema:"Page size 1-100 (default 20)"`
	Status    string `json:"status,omitempty" jsonschema:"Filter by one of ok, error, unset"`
	StartTime string `json:"start_time,omitempty" jsonschema:"At or after this time (ISO 8601)"`
	EndTime   string `json:"end_time,omitempty" jsonschema:"At or before this time (ISO 8601)"`
}

// ListTracesOutput is one page of run records.
type ListTracesOutput struct {
	Common
	Traces      []api.TraceSummary `json:"traces"`
	Total       int                `json:"total"`
	Pages       int                `json:"pages"`
	CanViewFull bool               `json:"can_view_full" jsonschema:"false means you are not an admin: only your own runs are shown, as summaries without raw errors"`
}

func listTracesHandler(client *api.Client) opsHandler[ListTracesInput, ListTracesOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListTracesInput) (*mcp.CallToolResult, ListTracesOutput, error) {
		q := api.TraceQuery{Page: in.Page, Size: in.Size, Status: in.Status, StartTime: in.StartTime, EndTime: in.EndTime}
		if err := errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateTraceQuery(q)); err != nil {
			return nil, ListTracesOutput{}, err
		}
		page, err := client.ListTraces(ctx, in.FlowID, q)
		if err != nil {
			return nil, ListTracesOutput{}, err
		}
		traces, _, _ := capItems(page.Traces)
		return nil, ListTracesOutput{Traces: traces, Total: page.Total, Pages: page.Pages, CanViewFull: page.CanViewFull}, nil
	}
}

// TraceInput identifies one run.
type TraceInput struct {
	FlowID  string `json:"flow_id" jsonschema:"Flow id"`
	TraceID string `json:"trace_id" jsonschema:"Run id (an id from list_traces)"`
}

// GetTraceOutput is the run detail. spans are the per-stage Langflow records as they are.
type GetTraceOutput struct {
	Common
	Trace     api.TraceSummary `json:"trace"`
	Spans     []map[string]any `json:"spans"`
	SpanCount int              `json:"span_count"`
	Truncated bool             `json:"truncated,omitempty"`
}

func getTraceHandler(client *api.Client) opsHandler[TraceInput, GetTraceOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in TraceInput) (*mcp.CallToolResult, GetTraceOutput, error) {
		if err := errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateID("trace_id", in.TraceID)); err != nil {
			return nil, GetTraceOutput{}, err
		}
		tr, err := client.GetTrace(ctx, in.FlowID, in.TraceID)
		if err != nil {
			return nil, GetTraceOutput{}, err
		}
		spans, total, truncated := capItems(tr.Spans)
		return nil, GetTraceOutput{Trace: tr.TraceSummary, Spans: spans, SpanCount: total, Truncated: truncated}, nil
	}
}

// GetTraceNodesInput is the get_trace_nodes input.
type GetTraceNodesInput struct {
	FlowID  string `json:"flow_id" jsonschema:"Flow id"`
	TraceID string `json:"trace_id" jsonschema:"Run id"`
	NodeID  string `json:"node_id,omitempty" jsonschema:"Show only this stage id (stages[].id in the spec)"`
}

// GetTraceNodesOutput is a per-stage result preview.
type GetTraceNodesOutput struct {
	Common
	TraceID       string          `json:"trace_id"`
	FlowID        string          `json:"flow_id"`
	FlowVersionID string          `json:"flow_version_id"`
	Status        string          `json:"status"`
	CanViewFull   bool            `json:"can_view_full"`
	Nodes         []api.TraceNode `json:"nodes"`
	Count         int             `json:"count"`
	Truncated     bool            `json:"truncated,omitempty"`
}

func getTraceNodesHandler(client *api.Client) opsHandler[GetTraceNodesInput, GetTraceNodesOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in GetTraceNodesInput) (*mcp.CallToolResult, GetTraceNodesOutput, error) {
		err := errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateID("trace_id", in.TraceID))
		if in.NodeID != "" {
			err = errors.Join(err, ops.ValidateID("node_id", in.NodeID))
		}
		if err != nil {
			return nil, GetTraceNodesOutput{}, err
		}
		res, err := client.GetTraceNodes(ctx, in.FlowID, in.TraceID, in.NodeID)
		if err != nil {
			return nil, GetTraceNodesOutput{}, err
		}
		nodes, total, truncated := capItems(res.Nodes)
		return nil, GetTraceNodesOutput{
			TraceID: res.TraceID, FlowID: res.FlowID, FlowVersionID: res.FlowVersionID, Status: res.Status,
			CanViewFull: res.CanViewFull, Nodes: nodes, Count: total, Truncated: truncated,
		}, nil
	}
}

// ── Registration ─────────────────────────────────────────────────────────────

const specModel = "Flows are handled only as declarative DAG specs. stages[].id is the node id; from is the reference connected to the default input (stageId or stageId.outputName, a list for list inputs); other slots go in inputs: {slot: reference}. {\"$masked\": true} in options is a masked secret. manual=true means the flow cannot be expressed as a spec: reasons comes instead of stages, and it cannot be changed with a spec."

// registerWorkflowReadTools registers the workflow read tools and the active flow change tool.
func registerWorkflowReadTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_stages",
		Description: "Catalog of stages usable in a spec (only blocks the key owner can use; existing flows may contain stages not listed here, and those can be left as they are). For each stage it gives input/output slots and types, the default input/output, and options. For exclusive_branch stages (such as classify), references always name the output.",
	}, withUpdateNotice(listStagesHandler(client), notice, func(o *ListStagesOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_flows",
		Description: "The project's flows (id, name, whether active).",
	}, withUpdateNotice(listFlowsHandler(client, cfg), notice, func(o *ListFlowsOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_active_flow",
		Description: "The project's active flow, which runs uploaded documents. active_flow_id is null when there is none.",
	}, withUpdateNotice(getActiveFlowHandler(client, cfg), notice, func(o *GetActiveFlowOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_active_flow",
		Description: "Changes the project's active flow. It applies to new incoming documents; documents already processed do not run again. The API key user needs the flow.edit_run permission. It affects the whole project, so call it only after the user confirms.",
	}, withUpdateNotice(setActiveFlowHandler(client, cfg), notice, func(o *SetActiveFlowOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_runs",
		Description: "Documents in the project that are currently running or queued. Ordered by most recent run; page with next_cursor. queued documents have a null flow_id (they run with whichever flow is active when they start).",
	}, withUpdateNotice(listRunsHandler(client, cfg), notice, func(o *ListRunsOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "describe_flow",
		Description: "Spec summary of a flow. When flow_id is omitted, the project's active flow. revision goes up every time the flow changes. " + specModel,
	}, withUpdateNotice(describeFlowHandler(client, cfg), notice, func(o *DescribeFlowOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_traces",
		Description: "The flow's run records (most recent first). Can be filtered by status and time. Non-admins see only their own runs.",
	}, withUpdateNotice(listTracesHandler(client), notice, func(o *ListTracesOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_trace",
		Description: "Per-stage detail of one run (spans: status, duration, error, tokens, summary). Use it to see which stage failed.",
	}, withUpdateNotice(getTraceHandler(client), notice, func(o *GetTraceOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_trace_nodes",
		Description: "Per-stage result preview of a run. node_id is stages[].id in the spec. result is a truncated preview; non-admins get only a summary and error is null.",
	}, withUpdateNotice(getTraceNodesHandler(client), notice, func(o *GetTraceNodesOutput, n string) { o.UpdateNotice = n }))
}
