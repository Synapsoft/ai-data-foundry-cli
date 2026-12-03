package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Document is an item of the GET /projects/{id}/documents page response.
// ProjectDocumentID (project_documents.id) is used in document move and category change paths, DocumentID (documents.id)
// in run-selected documentIds, and DocumentUUID in external status/export and run-selected
// documentUuids. A nil FlowStatus means the document has never run.
type Document struct {
	ProjectDocumentID int64   `json:"id"`
	DocumentID        int64   `json:"documentId"`
	DocumentUUID      string  `json:"documentUuid"`
	Name              string  `json:"documentName"`
	FolderID          *int64  `json:"folderId"`
	FlowStatus        *string `json:"flowStatus"`
	LastRunAt         *string `json:"lastRunAt"`
	FlowErrorMessage  *string `json:"flowErrorMessage"`
	IsOldVersion      bool    `json:"isOldVersion"`
	PageCount         int64   `json:"pageCount"`
}

// DocumentPageQuery is the document list page query.
// A nil FolderID means the root; with IncludeSubfolders it means the whole project.
type DocumentPageQuery struct {
	FolderID          *int64
	IncludeSubfolders bool
	FlowStatuses      []string
	Search            string
	Cursor            string
	Limit             int
}

// DocumentPage is the document list page response. TotalCount comes only on the first page (no cursor).
type DocumentPage struct {
	Items      []Document `json:"items"`
	NextCursor *string    `json:"nextCursor"`
	HasMore    bool       `json:"hasMore"`
	TotalCount *int64     `json:"totalCount"`
}

// ListDocuments fetches one page of the document list via GET /projects/{id}/documents.
// AIDF returns a page object instead of the full array only when the limit key is present, so it is always sent.
// Other keys are sent only when set — AIDF rejects an empty cursor or flowStatus with 400.
func (c *Client) ListDocuments(ctx context.Context, projectID string, q DocumentPageQuery) (*DocumentPage, error) {
	v := url.Values{}
	v.Set("limit", strconv.Itoa(q.Limit))
	if q.FolderID != nil {
		v.Set("folderId", strconv.FormatInt(*q.FolderID, 10))
	}
	if q.IncludeSubfolders {
		v.Set("includeSubfolders", "true")
	}
	if len(q.FlowStatuses) > 0 {
		v.Set("flowStatus", strings.Join(q.FlowStatuses, ","))
	}
	if q.Search != "" {
		v.Set("q", q.Search)
	}
	if q.Cursor != "" {
		v.Set("cursor", q.Cursor)
	}

	body, err := c.getGated(ctx, projectPath(projectID, "/documents?"+v.Encode()), "GET /projects/{id}/documents")
	if err != nil {
		return nil, err
	}
	// An array response means it fell to the full-list path, not the page path. Treating it as an empty page
	// would be misread as "no documents", so it stops with an error.
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 && trimmed[0] == '[' {
		return nil, fmt.Errorf("the document list response is not in page format. Check the AIDF server version")
	}
	var page DocumentPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("failed to parse document list: %w", err)
	}
	return &page, nil
}

// RunTarget is the target of run-selected. AIDF accepts exactly one of documentIds, documentUuids and folderId,
// so it can only be built through constructors to prevent mixing more than one.
type RunTarget struct {
	kind              runTargetKind
	documentIDs       []int64
	documentUUIDs     []string
	folderID          int64
	includeSubfolders bool
	includeFailed     bool
	limit             int
	cursor            string
}

type runTargetKind int

const (
	runByIDs runTargetKind = iota
	runByUUIDs
	runByFolder
)

// ByDocumentIDs is a target chosen by documents.id (documentId of the upload response). No count limit.
func ByDocumentIDs(ids []int64) RunTarget {
	return RunTarget{kind: runByIDs, documentIDs: ids}
}

// ByUUIDs is a target chosen by documents.uuid. If limit>0 it is the maximum count dispatched in this call.
func ByUUIDs(uuids []string, limit int) RunTarget {
	return RunTarget{kind: runByUUIDs, documentUUIDs: uuids, limit: limit}
}

// ByFolder is a target where AIDF picks the documents needing a run within a folder scope.
// folderID 0 is the root (documents not in any folder); with includeSubfolders it is the whole project.
// 0 is also a scope, so it is not dropped from the body and is sent as folderId: 0.
// AIDF requires limit in folder mode. If includeFailed is false, AIDF does not dispatch documents that previously
// failed or stopped (FAILED, STOPPED, CREDIT_EXHAUSTED) and counts them as PREVIOUSLY_FAILED.
func ByFolder(folderID int64, includeSubfolders, includeFailed bool, limit int) RunTarget {
	return RunTarget{kind: runByFolder, folderID: folderID, includeSubfolders: includeSubfolders, includeFailed: includeFailed, limit: limit}
}

// After attaches the previous response's nextCursor to a folder-mode target. AIDF picks from after that position (documents
// uploaded earlier), so repeating on limitReached does not pick documents that just failed again. Empty means from the start.
func (t RunTarget) After(cursor string) RunTarget {
	t.cursor = cursor
	return t
}

// payload builds the run-selected request body. Exactly one selection key is included.
func (t RunTarget) payload(projectID string) map[string]any {
	p := map[string]any{"projectId": projectID}
	switch t.kind {
	case runByUUIDs:
		p["documentUuids"] = t.documentUUIDs
	case runByFolder:
		p["folderId"] = t.folderID
		p["includeSubfolders"] = t.includeSubfolders
		p["includeFailed"] = t.includeFailed
		if t.cursor != "" {
			p["cursor"] = t.cursor
		}
	default:
		ids := t.documentIDs
		if ids == nil {
			ids = []int64{}
		}
		p["documentIds"] = ids
	}
	if t.limit > 0 {
		p["limit"] = t.limit
	}
	return p
}
