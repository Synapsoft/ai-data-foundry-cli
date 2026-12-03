package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// Error labels of workflow read routes. classifyHTTPError picks per-route messages by these labels.
const (
	opFlowStages    = "GET /external/flow-stages"
	opProjectFlows  = "GET /external/projects/{id}/flows"
	opActiveFlow    = "GET /external/projects/{id}/active-flow"
	opSetActiveFlow = "PATCH /projects/{id}/active-flow"
	opProjectRuns   = "GET /external/projects/{id}/runs"
	opFlowSpec      = "GET /external/flows/{id}/spec"
	opFlowTraces    = "GET /external/flows/{id}/traces"
	opFlowTrace     = "GET /external/flows/{id}/traces/{traceId}"
	opTraceNodes    = "GET /external/flows/{id}/traces/{traceId}/nodes"
)

// StageCatalog is the stage catalog. It is a spec document, so keys are snake_case. Raw is the server body as is.
type StageCatalog struct {
	SpecVersion int             `json:"spec_version"`
	Stages      []CatalogStage  `json:"stages"`
	Raw         json.RawMessage `json:"-"`
}

// CatalogStage is a single stage in the catalog. Options, variants and dynamic outputs differ per stage, so server values are kept as is.
type CatalogStage struct {
	Stage           string           `json:"stage"`
	Component       string           `json:"component"`
	ExclusiveBranch bool             `json:"exclusive_branch"`
	DefaultInput    *string          `json:"default_input"`
	DefaultOutput   *string          `json:"default_output"`
	Inputs          []StagePort      `json:"inputs,omitempty"`
	Outputs         []StagePort      `json:"outputs,omitempty"`
	Options         []map[string]any `json:"options,omitempty"`
	RuntimeInputs   []string         `json:"runtime_inputs,omitempty"`
	Variants        []map[string]any `json:"variants,omitempty"`
	DynamicOutputs  map[string]any   `json:"dynamic_outputs,omitempty"`
}

// StagePort is an input or output slot of a stage.
type StagePort struct {
	Name     string   `json:"name"`
	Types    []string `json:"types"`
	Required bool     `json:"required,omitempty"`
	List     bool     `json:"list,omitempty"`
}

// ListFlowStages returns the stage catalog usable in specs.
func (c *Client) ListFlowStages(ctx context.Context) (*StageCatalog, error) {
	var out StageCatalog
	if err := c.getRaw(ctx, "/api/v1/external/flow-stages", opFlowStages, &out, &out.Raw, "stage catalog"); err != nil {
		return nil, err
	}
	return &out, nil
}

// FlowSummary is an item in the project flow list.
type FlowSummary struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	UpdatedAt   string  `json:"updatedAt"`
	IsActive    bool    `json:"isActive"`
}

// ListFlows returns the project's flows.
func (c *Client) ListFlows(ctx context.Context, projectID string) ([]FlowSummary, error) {
	body, err := c.getOp(ctx, externalProjectPath(projectID, "/flows"), opProjectFlows)
	if err != nil {
		return nil, err
	}
	var out struct {
		Flows []FlowSummary `json:"flows"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse flow list: %w", err)
	}
	return out.Flows, nil
}

// ActiveFlow is the project's active flow. Both are nil if there is no active flow,
// and only Flow is nil if the active id is not in the flow list.
type ActiveFlow struct {
	ActiveFlowID *string      `json:"activeFlowId"`
	Flow         *FlowSummary `json:"flow"`
}

// GetActiveFlow returns the project's active flow.
func (c *Client) GetActiveFlow(ctx context.Context, projectID string) (*ActiveFlow, error) {
	body, err := c.getOp(ctx, externalProjectPath(projectID, "/active-flow"), opActiveFlow)
	if err != nil {
		return nil, err
	}
	var out ActiveFlow
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse active flow response: %w", err)
	}
	return &out, nil
}

// SetActiveFlow changes the project's active flow and returns the new active flow id.
// It applies to newly arriving documents; already processed documents are not rerun.
func (c *Client) SetActiveFlow(ctx context.Context, projectID, flowID string) (string, error) {
	body, err := c.patchJSON(ctx, projectPath(projectID, "/active-flow"), opSetActiveFlow, map[string]string{"flowId": flowID})
	if err != nil {
		return "", err
	}
	var out struct {
		ActiveFlowID *string `json:"activeFlowId"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("failed to parse active flow change response: %w", err)
	}
	if out.ActiveFlowID == nil || *out.ActiveFlowID == "" {
		return "", fmt.Errorf("invalid active flow change response (missing activeFlowId)")
	}
	return *out.ActiveFlowID, nil
}

// RunsQuery is the run status query. Zero/empty values use the server default (limit 50).
type RunsQuery struct {
	Cursor string
	Limit  int
}

// RunsPage is one page of running and queued documents. TotalCount is only on the first page.
type RunsPage struct {
	ActiveFlowID *string   `json:"activeFlowId"`
	Items        []RunItem `json:"items"`
	NextCursor   *string   `json:"nextCursor"`
	HasMore      bool      `json:"hasMore"`
	TotalCount   *int      `json:"totalCount,omitempty"`
}

// RunItem is a document that is running or accepted but not yet started (queued).
// FlowID is that run's flow only while running; it is nil while queued (it runs with the active flow at start time).
type RunItem struct {
	DocumentUUID      string  `json:"documentUuid"`
	ProjectDocumentID int64   `json:"projectDocumentId"`
	Name              string  `json:"name"`
	Status            string  `json:"status"`
	FlowID            *string `json:"flowId"`
	LastRunAt         string  `json:"lastRunAt"`
}

// ListRuns returns documents currently running or queued in the project, most recent run first.
func (c *Client) ListRuns(ctx context.Context, projectID string, q RunsQuery) (*RunsPage, error) {
	v := url.Values{}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	body, err := c.getGated(ctx, withQuery(externalProjectPath(projectID, "/runs"), v), opProjectRuns)
	if err != nil {
		return nil, err
	}
	var out RunsPage
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse run status: %w", err)
	}
	return &out, nil
}

// FlowSpec is a flow reduced to a declarative DAG spec. If Manual, the flow cannot be expressed as a spec and
// Reasons come instead of Stages. Raw is the server body as is (key order and unknown fields preserved).
type FlowSpec struct {
	SpecVersion int             `json:"spec_version"`
	Flow        SpecFlow        `json:"flow"`
	Revision    int             `json:"revision"`
	Manual      bool            `json:"manual"`
	Stages      []SpecStage     `json:"stages,omitempty"`
	Reasons     []ManualReason  `json:"reasons,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

// SpecFlow is the flow the spec refers to.
type SpecFlow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	FolderID string `json:"folder_id,omitempty"`
}

// SpecStage is a single stage of the DAG. ID is the node id, used when other stages refer to it.
// From is used when only the default input slot is connected; otherwise Inputs (slot → reference).
// Password fields in Options are {"$masked": true} when set and null when empty. The marker is kept as is.
type SpecStage struct {
	ID      string          `json:"id"`
	Stage   string          `json:"stage"`
	From    *Refs           `json:"from,omitempty"`
	Inputs  map[string]Refs `json:"inputs,omitempty"`
	Options map[string]any  `json:"options,omitempty"`
}

// ManualReason is a single reason a flow cannot be expressed as a spec. Code is a value like unsupported_block or cycle.
type ManualReason struct {
	Code   string `json:"code"`
	NodeID string `json:"node_id,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Refs are references connected to an input slot (`stageId` or `stageId.outputName`). A single slot is one string,
// a list input comes as a list. A one-element list still means a list input, so List records the distinction.
type Refs struct {
	Items []string
	List  bool
}

// UnmarshalJSON accepts both a string and a list of strings.
func (r *Refs) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*r = Refs{Items: []string{one}}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return fmt.Errorf("a reference must be a string or a list of strings: %s", b)
	}
	if many == nil {
		many = []string{}
	}
	*r = Refs{Items: many, List: true}
	return nil
}

// MarshalJSON emits the shape it received (string or list).
func (r Refs) MarshalJSON() ([]byte, error) { return json.Marshal(r.Value()) }

// Value is the value in the server's shape (string or []string).
func (r Refs) Value() any {
	if r.List || len(r.Items) != 1 {
		if r.Items == nil {
			return []string{}
		}
		return r.Items
	}
	return r.Items[0]
}

// GetFlowSpec returns the flow's spec summary.
func (c *Client) GetFlowSpec(ctx context.Context, flowID string) (*FlowSpec, error) {
	var out FlowSpec
	if err := c.getRaw(ctx, flowPath(flowID, "/spec"), opFlowSpec, &out, &out.Raw, "flow spec"); err != nil {
		return nil, err
	}
	return &out, nil
}

// TraceQuery is the run record list query. Zero/empty values are not sent (server default page 1, size 20).
// Status is ok, error or unset; times are ISO 8601.
type TraceQuery struct {
	Page      int
	Size      int
	Status    string
	StartTime string
	EndTime   string
}

// TracePage is one page of run records. Non-admins only see their own runs and CanViewFull is false.
type TracePage struct {
	Traces      []TraceSummary  `json:"traces"`
	Total       int             `json:"total"`
	Pages       int             `json:"pages"`
	CanViewFull bool            `json:"canViewFull"`
	Raw         json.RawMessage `json:"-"`
}

// TraceSummary summarizes a single run record.
type TraceSummary struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Status            string  `json:"status"`
	StartTime         string  `json:"startTime"`
	TotalLatencyMs    int64   `json:"totalLatencyMs"`
	TotalTokens       int64   `json:"totalTokens"`
	FlowID            string  `json:"flowId"`
	FlowVersionNumber *int    `json:"flowVersionNumber,omitempty"`
	FileName          *string `json:"fileName,omitempty"`
}

// ListTraces returns the flow's run records, most recent first.
func (c *Client) ListTraces(ctx context.Context, flowID string, q TraceQuery) (*TracePage, error) {
	v := url.Values{}
	if q.Page > 0 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	if q.Size > 0 {
		v.Set("size", strconv.Itoa(q.Size))
	}
	for k, s := range map[string]string{"status": q.Status, "startTime": q.StartTime, "endTime": q.EndTime} {
		if s != "" {
			v.Set(k, s)
		}
	}
	var out TracePage
	if err := c.getRaw(ctx, withQuery(flowPath(flowID, "/traces"), v), opFlowTraces, &out, &out.Raw, "run record list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// Trace is a run's details. Spans keep the Langflow shape with per-step status, latencyMs, error (admins only),
// tokenUsage and userView.
type Trace struct {
	TraceSummary
	Spans []map[string]any `json:"spans"`
	Raw   json.RawMessage  `json:"-"`
}

// GetTrace returns per-step details of a single run. 404 if the run does not belong to that flow.
func (c *Client) GetTrace(ctx context.Context, flowID, traceID string) (*Trace, error) {
	var out Trace
	path := flowPath(flowID, "/traces/"+url.PathEscape(traceID))
	if err := c.getRaw(ctx, path, opFlowTrace, &out, &out.Raw, "run details"); err != nil {
		return nil, err
	}
	return &out, nil
}

// TraceNodes is a per-step result preview of a run.
type TraceNodes struct {
	TraceID       string          `json:"traceId"`
	FlowID        string          `json:"flowId"`
	FlowVersionID string          `json:"flowVersionId"`
	Status        string          `json:"status"`
	CanViewFull   bool            `json:"canViewFull"`
	Nodes         []TraceNode     `json:"nodes"`
	Raw           json.RawMessage `json:"-"`
}

// TraceNode is a single step's result. NodeID is the spec's stage id, or nil if it cannot be matched.
// Result is a truncated preview (Truncated); for non-admins it is a summary and Error is nil.
type TraceNode struct {
	NodeID     *string `json:"nodeId"`
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	StartTime  string  `json:"startTime,omitempty"`
	EndTime    string  `json:"endTime,omitempty"`
	LatencyMs  *int64  `json:"latencyMs"`
	TokenUsage any     `json:"tokenUsage"`
	Error      *string `json:"error"`
	Result     any     `json:"result"`
	Truncated  bool    `json:"truncated"`
}

// GetTraceNodes returns a per-step result preview of a run. If nodeID is not empty, only that step.
func (c *Client) GetTraceNodes(ctx context.Context, flowID, traceID, nodeID string) (*TraceNodes, error) {
	v := url.Values{}
	if nodeID != "" {
		v.Set("nodeId", nodeID)
	}
	path := withQuery(flowPath(flowID, "/traces/"+url.PathEscape(traceID)+"/nodes"), v)
	var out TraceNodes
	if err := c.getRaw(ctx, path, opTraceNodes, &out, &out.Raw, "per-step results"); err != nil {
		return nil, err
	}
	return &out, nil
}

// getRaw decodes a GET response into out and keeps the body as is in raw.
func (c *Client) getRaw(ctx context.Context, path, op string, out any, raw *json.RawMessage, what string) error {
	body, err := c.getOp(ctx, path, op)
	if err != nil {
		return err
	}
	return parseRaw(body, out, raw, what)
}

// parseRaw decodes a response body into out and keeps the body as is in raw.
func parseRaw(body []byte, out any, raw *json.RawMessage, what string) error {
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("failed to parse %s: %w", what, err)
	}
	*raw = body
	return nil
}

func externalProjectPath(projectID, suffix string) string {
	return "/api/v1/external/projects/" + url.PathEscape(projectID) + suffix
}

func flowPath(flowID, suffix string) string {
	return "/api/v1/external/flows/" + url.PathEscape(flowID) + suffix
}

func withQuery(path string, v url.Values) string {
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}
