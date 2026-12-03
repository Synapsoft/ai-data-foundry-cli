package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

// opCreateFlowFromPreset is the op label of the route that creates a flow from a preset. workflowRoutes in errors.go looks up messages by this label.
const opCreateFlowFromPreset = "POST /external/projects/{id}/flows:from-preset"

// FlowPreset is an item of GET /external/flow-presets. Name is the preset value of flows:from-preset.
type FlowPreset struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	NeedsCategories bool   `json:"needsCategories"`
}

// ListFlowPresets returns the presets flows can be created from.
func (c *Client) ListFlowPresets(ctx context.Context) ([]FlowPreset, error) {
	body, err := c.get(ctx, "/api/v1/external/flow-presets")
	if err != nil {
		return nil, err
	}
	var out struct {
		Presets []FlowPreset `json:"presets"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse preset list: %w", err)
	}
	return out.Presets, nil
}

// CreateFlowRequest is the flows:from-preset request body. The server rejects fields other than these four with 400.
// If Activate is false, the new flow becomes active only when there is no active flow; if true, it replaces the active flow.
type CreateFlowRequest struct {
	Preset      string `json:"preset"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Activate    bool   `json:"activate"`
}

// CreatedFlow is the 201 response of flows:from-preset. On 201 ActiveFlowID is always set.
// Active false means another active flow (ActiveFlowID) already existed, so the new flow was not made active.
type CreatedFlow struct {
	FlowID       string `json:"flowId"`
	Name         string `json:"name"`
	Preset       string `json:"preset"`
	Active       bool   `json:"active"`
	ActiveFlowID string `json:"activeFlowId"`
}

// CreateFlowFromPreset creates a flow in the project from a preset. Not retried.
// Among failure responses, ACTIVE_FLOW_NOT_SET comes after the flow was created, so resending would create another flow.
func (c *Client) CreateFlowFromPreset(ctx context.Context, projectID string, req CreateFlowRequest) (*CreatedFlow, error) {
	path := "/api/v1/external/projects/" + url.PathEscape(projectID) + "/flows:from-preset"
	body, err := c.postJSON(ctx, path, opCreateFlowFromPreset, req)
	if err != nil {
		return nil, err
	}
	var out CreatedFlow
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse flow create response: %w", err)
	}
	if out.FlowID == "" {
		return nil, fmt.Errorf("invalid flow create response (missing flowId)")
	}
	return &out, nil
}
