package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// Error labels of spec apply routes. classifyHTTPError picks per-route messages by these labels.
const (
	opApplySpec    = "POST /external/flows/{id}:apply-spec"
	opFlowFromSpec = "POST /external/projects/{id}/flows:from-spec"
)

// ApplySpecRequest is the apply-spec request body. Revision is the value received when reading the spec.
// If the flow was saved elsewhere since, the server rejects with 409 REVISION_CONFLICT.
// Stages is the whole flow. Missing stages are deleted, and the masked marker ({"$masked": true}) means "unchanged".
type ApplySpecRequest struct {
	Revision int         `json:"revision"`
	Stages   []SpecStage `json:"stages"`
}

// CreateFlowFromSpecRequest is the flows:from-spec request body. All stage ids are new stages.
type CreateFlowFromSpecRequest struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Stages      []SpecStage `json:"stages"`
}

// SpecApplyResult is the apply-spec/from-spec response. It is a spec document, so keys are snake_case.
// With DryRun it is an unsaved validation result; if there are errors Valid is false and they are in Errors.
// A real apply with Applied false means nothing changed and nothing was saved (Revision unchanged).
// Stages is the spec re-read after applying (if saved, new stages have real node ids and IDMap maps spec id → node id).
// With DryRun no node ids are assigned, so new stages keep their spec ids and IDMap is empty.
type SpecApplyResult struct {
	SpecVersion int               `json:"spec_version"`
	Valid       bool              `json:"valid"`
	Errors      []SpecError       `json:"errors"`
	Revision    int               `json:"revision"`
	Changes     SpecChanges       `json:"changes"`
	IDMap       map[string]string `json:"id_map"`
	Stages      []SpecStage       `json:"stages"`
	Flow        SpecFlow          `json:"flow"`
	Applied     bool              `json:"applied"`
	DryRun      bool              `json:"dry_run"`
	FlowVersion *FlowVersionRef   `json:"flow_version"`
	Raw         json.RawMessage   `json:"-"`
}

// SpecChanges lists node ids changed by the apply.
type SpecChanges struct {
	Added    []string `json:"added"`
	Removed  []string `json:"removed"`
	Modified []string `json:"modified"`
}

// FlowVersionRef is the flow version of the applied content. Runs with this content are recorded with the same version.
type FlowVersionRef struct {
	ID            string `json:"id"`
	VersionNumber int    `json:"version_number"`
}

// SpecError is a single spec validation error. Stage is the spec's stage id (nil for whole-spec errors),
// Key is the position within the stage (id, stage, from, inputs.<slot>, options.<option>; name for a new flow's name).
type SpecError struct {
	Code   string  `json:"code"`
	Stage  *string `json:"stage"`
	Key    string  `json:"key"`
	Detail string  `json:"detail,omitempty"`
}

// ApplySpec replaces the flow with the whole spec. With dryRun it saves nothing and returns the same validation result.
// Rejections are told apart by *APIError Code: REVISION_CONFLICT (CurrentRevision), FLOW_MANUAL (ManualReasons),
// SPEC_INVALID (SpecErrors), REVISION_REQUIRED. Not retried.
func (c *Client) ApplySpec(ctx context.Context, flowID string, req ApplySpecRequest, dryRun bool) (*SpecApplyResult, error) {
	return c.postSpec(ctx, withQuery(flowPath(flowID, ":apply-spec"), dryRunQuery(dryRun)), opApplySpec, req)
}

// CreateFlowFromSpec creates a new flow in the project from a spec. The active flow is not changed.
// Sending the same request again would create another flow, so it is not retried.
func (c *Client) CreateFlowFromSpec(ctx context.Context, projectID string, req CreateFlowFromSpecRequest, dryRun bool) (*SpecApplyResult, error) {
	return c.postSpec(ctx, withQuery(externalProjectPath(projectID, "/flows:from-spec"), dryRunQuery(dryRun)), opFlowFromSpec, req)
}

func (c *Client) postSpec(ctx context.Context, path, op string, payload any) (*SpecApplyResult, error) {
	body, err := c.postJSON(ctx, path, op, payload)
	if err != nil {
		return nil, err
	}
	var out SpecApplyResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse spec apply response: %w", err)
	}
	out.Raw = body
	return &out, nil
}

func dryRunQuery(dryRun bool) url.Values {
	if !dryRun {
		return nil
	}
	return url.Values{"dryRun": {"true"}}
}
