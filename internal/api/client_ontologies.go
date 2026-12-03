package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opCreateOntology     = "POST /projects/{id}/user-ontologies"
	opListOntologies     = "GET /projects/{id}/user-ontologies"
	opConfirmedOntology  = "GET /projects/{id}/user-ontologies/confirmed"
	opOntology           = "GET /projects/{id}/user-ontologies/{uuid}"
	opDecideOntologyItem = "POST /projects/{id}/user-ontologies/{uuid}/items/approve|reject"
)

// OntologySaved is the result of registering an ontology draft. Reused means a draft with the same content exists and no new one was created.
type OntologySaved struct {
	UUID            string `json:"uuid"`
	Reused          bool   `json:"reused"`
	ContentHash     string `json:"contentHash"`
	SchemaItemCount int64  `json:"schemaItemCount"`
	Alignment       struct {
		Inserted int64 `json:"inserted"`
		Revived  int64 `json:"revived"`
		Skipped  int64 `json:"skipped"`
	} `json:"alignment"`
	Raw json.RawMessage `json:"-"`
}

// OntologyDraft is an item of the draft list.
type OntologyDraft struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	ItemCount *int64 `json:"itemCount"`
	CreatedAt string `json:"createdAt"`
}

// OntologyDrafts is the draft list.
type OntologyDrafts struct {
	Items []OntologyDraft
	Raw   json.RawMessage
}

// OntologyItem is a single schema item of a draft. ID is used to approve or reject.
type OntologyItem struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	ItemKey string `json:"itemKey"`
	Status  string `json:"status"`
}

// OntologyDetail is the full draft and per-item decision status. The full overlay is in Raw.
type OntologyDetail struct {
	UUID  string          `json:"uuid"`
	Name  string          `json:"name"`
	Items []OntologyItem  `json:"items"`
	Raw   json.RawMessage `json:"-"`
}

// ConfirmedOntology is the project's confirmed version. It is a derived view assembled from confirmed items, not a stored value.
type ConfirmedOntology struct {
	Entries []struct {
		Kind    string `json:"kind"`
		ItemKey string `json:"itemKey"`
	} `json:"entries"`
	SchemaItemCount int64           `json:"schemaItemCount"`
	AlignmentCount  int64           `json:"alignmentCount"`
	Raw             json.RawMessage `json:"-"`
}

// OntologyDecision is the approve/reject result. Status is confirmed or rejected.
type OntologyDecision struct {
	ItemIDs []int64         `json:"itemIds"`
	Status  string          `json:"status"`
	Note    string          `json:"note"`
	Raw     json.RawMessage `json:"-"`
}

func ontologyPath(projectID, suffix string) string {
	return projectPath(projectID, "/user-ontologies"+suffix)
}

// CreateUserOntology registers an ontology definition JSON as a draft, sent unwrapped as is. Empty name and sourceDocumentID are not sent.
func (c *Client) CreateUserOntology(ctx context.Context, projectID string, overlay json.RawMessage, name, sourceDocumentID string) (*OntologySaved, error) {
	v := url.Values{}
	if name != "" {
		v.Set("name", name)
	}
	if sourceDocumentID != "" {
		v.Set("sourceDocumentId", sourceDocumentID)
	}
	body, err := c.postJSON(ctx, withQuery(ontologyPath(projectID, ""), v), opCreateOntology, overlay)
	if err != nil {
		return nil, err
	}
	var out OntologySaved
	if err := parseRaw(body, &out, &out.Raw, "ontology register response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListUserOntologies lists the project's ontology drafts.
func (c *Client) ListUserOntologies(ctx context.Context, projectID string) (*OntologyDrafts, error) {
	var out OntologyDrafts
	if err := c.getRaw(ctx, ontologyPath(projectID, ""), opListOntologies, &out.Items, &out.Raw, "ontology list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetConfirmedOntology returns the project's confirmed version.
func (c *Client) GetConfirmedOntology(ctx context.Context, projectID string) (*ConfirmedOntology, error) {
	var out ConfirmedOntology
	if err := c.getRaw(ctx, ontologyPath(projectID, "/confirmed"), opConfirmedOntology, &out, &out.Raw, "confirmed ontology"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetUserOntology returns a single draft in full with per-item decision status.
func (c *Client) GetUserOntology(ctx context.Context, projectID, uuid string) (*OntologyDetail, error) {
	var out OntologyDetail
	if err := c.getRaw(ctx, ontologyPath(projectID, "/"+url.PathEscape(uuid)), opOntology, &out, &out.Raw, "ontology draft"); err != nil {
		return nil, err
	}
	return &out, nil
}

// DecideOntologyItems approves or rejects items of a draft. With one id it calls the single path, with several the bulk path.
// In bulk, if any id is not an item of this draft the server applies none.
func (c *Client) DecideOntologyItems(ctx context.Context, projectID, uuid string, itemIDs []int64, approve bool) (*OntologyDecision, error) {
	action := "reject"
	if approve {
		action = "approve"
	}
	base := "/" + url.PathEscape(uuid) + "/items/"
	var payload any
	path := ontologyPath(projectID, base+action)
	if len(itemIDs) == 1 {
		path = ontologyPath(projectID, base+strconv.FormatInt(itemIDs[0], 10)+"/"+action)
	} else {
		payload = struct {
			ItemIDs []int64 `json:"itemIds"`
		}{itemIDs}
	}
	body, err := c.postJSON(ctx, path, opDecideOntologyItem, payload)
	if err != nil {
		return nil, err
	}
	var out OntologyDecision
	if err := parseRaw(body, &out, &out.Raw, "ontology decision response"); err != nil {
		return nil, err
	}
	return &out, nil
}
