package api

import (
	"context"
	"encoding/json"
	"strconv"
)

const opDocumentExternalIDs = "PATCH /projects/{id}/documents/{projectDocumentId}/external-ids"

// DocumentExternalIDs is the external ID replace response. ID is project_documents.id and ExternalIDs are the values the server normalized and stored.
type DocumentExternalIDs struct {
	ID          int64             `json:"id"`
	ExternalIDs map[string]string `json:"externalIds"`
	Raw         json.RawMessage   `json:"-"`
}

// ReplaceDocumentExternalIDs replaces a document's external IDs entirely. Keys not in ids are deleted; an empty map deletes all.
func (c *Client) ReplaceDocumentExternalIDs(ctx context.Context, projectID string, projectDocumentID int64, ids map[string]string) (*DocumentExternalIDs, error) {
	if ids == nil {
		ids = map[string]string{}
	}
	payload := struct {
		ExternalIDs map[string]string `json:"externalIds"`
	}{ids}
	path := projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+"/external-ids")
	body, err := c.patchJSON(ctx, path, opDocumentExternalIDs, payload)
	if err != nil {
		return nil, err
	}
	var out DocumentExternalIDs
	if err := parseRaw(body, &out, &out.Raw, "external ID response"); err != nil {
		return nil, err
	}
	return &out, nil
}
