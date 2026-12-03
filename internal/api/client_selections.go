package api

import (
	"context"
	"encoding/json"
	"net/url"
)

const (
	opCreateSelection    = "POST /projects/{id}/selections"
	opCombineSelections  = "POST /projects/{id}/selections/combine"
	opListSelections     = "GET /projects/{id}/selections"
	opSelection          = "GET /projects/{id}/selections/{selectionId}"
	opSelectionItems     = "GET /projects/{id}/selections/{selectionId}/items"
	opRecomputeSelection = "POST /projects/{id}/selections/{selectionId}/recompute"
)

// Selection status. When building finishes it becomes ready or failed.
const (
	SelectionBuilding = "building"
	SelectionReady    = "ready"
	SelectionFailed   = "failed"
)

// SelectionCriteria is the selection criteria. All are ANDed, and empty values are not sent (that criterion is not applied).
type SelectionCriteria struct {
	FolderID          *int64   `json:"folderId,omitempty"`
	IncludeSubfolders *bool    `json:"includeSubfolders,omitempty"`
	FlowStatuses      []string `json:"flowStatuses,omitempty"`
	FlowVersionID     string   `json:"flowVersionId,omitempty"`
	Since             string   `json:"since,omitempty"`
	Until             string   `json:"until,omitempty"`
	ExternalID        string   `json:"externalId,omitempty"`
	SourceSelectionID string   `json:"sourceSelectionId,omitempty"`
	SourceJobID       string   `json:"sourceJobId,omitempty"`
	Outcome           string   `json:"outcome,omitempty"`
}

// Selection is a selection handle. TotalCount and StatusCounts are nil unless ready.
type Selection struct {
	ID           string           `json:"id"`
	Status       string           `json:"status"`
	TotalCount   *int64           `json:"totalCount"`
	StatusCounts map[string]int64 `json:"statusCounts"`
	Error        *JobError        `json:"error"`
	CreatedAt    string           `json:"createdAt"`
	ReadyAt      *string          `json:"readyAt"`
	ExpiresAt    string           `json:"expiresAt"`
	Raw          json.RawMessage  `json:"-"`
}

// SelectionPage is one page of the selection list.
type SelectionPage struct {
	Items      []Selection     `json:"items"`
	NextCursor *string         `json:"nextCursor"`
	HasMore    bool            `json:"hasMore"`
	Raw        json.RawMessage `json:"-"`
}

// SelectionItem is a single document in a selection. If Present is false, the current values (name, status) are empty.
type SelectionItem struct {
	DocumentUUID       *string `json:"documentUuid"`
	Name               *string `json:"name"`
	Present            bool    `json:"present"`
	SnapshotFlowStatus *string `json:"snapshotFlowStatus"`
	FlowStatus         *string `json:"flowStatus"`
	FailureCode        *string `json:"failureCode"`
}

// SelectionItemsPage is one page of items. TotalCount is only on the first page (no cursor).
type SelectionItemsPage struct {
	Items      []SelectionItem `json:"items"`
	NextCursor *string         `json:"nextCursor"`
	HasMore    bool            `json:"hasMore"`
	TotalCount *int64          `json:"totalCount"`
	Raw        json.RawMessage `json:"-"`
}

// SelectionRecompute is the recompute result. With many items the status is running and counts appear in recompute of the single query.
type SelectionRecompute struct {
	Status       string          `json:"status"`
	ChangedCount *int64          `json:"changedCount"`
	MissingCount *int64          `json:"missingCount"`
	Raw          json.RawMessage `json:"-"`
}

func selectionPath(projectID, sid, suffix string) string {
	p := "/selections"
	if sid != "" {
		p += "/" + url.PathEscape(sid)
	}
	return projectPath(projectID, p+suffix)
}

// CreateSelection creates a selection from criteria. The response is a building handle.
func (c *Client) CreateSelection(ctx context.Context, projectID string, criteria SelectionCriteria) (*Selection, error) {
	return c.postSelection(ctx, selectionPath(projectID, "", ""), opCreateSelection, criteria)
}

// CombineSelections creates a new selection from the difference or intersection of two ready selections.
func (c *Client) CombineSelections(ctx context.Context, projectID, operation, left, right string) (*Selection, error) {
	payload := struct {
		Operation        string `json:"operation"`
		LeftSelectionID  string `json:"leftSelectionId"`
		RightSelectionID string `json:"rightSelectionId"`
	}{operation, left, right}
	return c.postSelection(ctx, selectionPath(projectID, "", "/combine"), opCombineSelections, payload)
}

func (c *Client) postSelection(ctx context.Context, path, op string, payload any) (*Selection, error) {
	body, err := c.postJSON(ctx, path, op, payload)
	if err != nil {
		return nil, err
	}
	var out Selection
	if err := parseRaw(body, &out, &out.Raw, "selection create response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSelections returns one page of the selection list (most recent first).
func (c *Client) ListSelections(ctx context.Context, projectID, cursor string, limit int) (*SelectionPage, error) {
	var out SelectionPage
	path := withQuery(selectionPath(projectID, "", ""), pageQuery(cursor, limit))
	if err := c.getRaw(ctx, path, opListSelections, &out, &out.Raw, "selection list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSelection returns a single selection. The full response (aggregates, samples, criteria, recompute) is in Raw.
func (c *Client) GetSelection(ctx context.Context, projectID, sid string) (*Selection, error) {
	var out Selection
	if err := c.getRaw(ctx, selectionPath(projectID, sid, ""), opSelection, &out, &out.Raw, "selection"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSelectionItems returns one page of a selection's documents. The server rejects with 409 unless ready.
func (c *Client) ListSelectionItems(ctx context.Context, projectID, sid, cursor string, limit int) (*SelectionItemsPage, error) {
	var out SelectionItemsPage
	path := withQuery(selectionPath(projectID, sid, "/items"), pageQuery(cursor, limit))
	if err := c.getRaw(ctx, path, opSelectionItems, &out, &out.Raw, "selection items"); err != nil {
		return nil, err
	}
	return &out, nil
}

// RecomputeSelection recounts documents whose status changed or that disappeared since the snapshot. Items are not changed.
func (c *Client) RecomputeSelection(ctx context.Context, projectID, sid string) (*SelectionRecompute, error) {
	body, err := c.postJSON(ctx, selectionPath(projectID, sid, "/recompute"), opRecomputeSelection, nil)
	if err != nil {
		return nil, err
	}
	var out SelectionRecompute
	if err := parseRaw(body, &out, &out.Raw, "recompute response"); err != nil {
		return nil, err
	}
	return &out, nil
}
