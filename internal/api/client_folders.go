package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// Folder is the common response item of project folder routes.
// A nil ParentFolderID means a root folder.
type Folder struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	ParentFolderID *int64 `json:"parentFolderId"`
	CreatedAt      string `json:"createdAt,omitempty"`
}

// MoveDocumentResult is the response of PATCH documents/{projectDocumentId}/folder.
type MoveDocumentResult struct {
	ID       int64  `json:"id"`
	FolderID *int64 `json:"folderId"`
}

// DocumentCategoryResult is the response of PATCH documents/{projectDocumentId}/category.
// Both fields nil means the category was removed (uncategorized).
type DocumentCategoryResult struct {
	CategoryKey  *string `json:"categoryKey"`
	CategoryName *string `json:"categoryName"`
}

// projectPath builds the path of a project-scoped route. publicId is validated before the call,
// but it is escaped once more to prevent path tampering.
func projectPath(projectID, suffix string) string {
	return "/api/v1/projects/" + url.PathEscape(projectID) + suffix
}

// ListFolders lists one level of folders via GET /projects/{id}/folders.
// A nil parentFolderID means the root level (no query is added).
func (c *Client) ListFolders(ctx context.Context, projectID string, parentFolderID *int64) ([]Folder, error) {
	path := projectPath(projectID, "/folders")
	if parentFolderID != nil {
		path += "?parentFolderId=" + strconv.FormatInt(*parentFolderID, 10)
	}
	return c.decodeFolders(ctx, path, "GET /projects/{id}/folders")
}

// ListAllFolders lists all folders of the project flat via GET /projects/{id}/folders/all.
func (c *Client) ListAllFolders(ctx context.Context, projectID string) ([]Folder, error) {
	return c.decodeFolders(ctx, projectPath(projectID, "/folders/all"), "GET /projects/{id}/folders/all")
}

// getGated GETs a soft-gate route. These routes return 200 {dataAccessDenied:true} instead of 403
// when access is denied, so it is turned into an explicit permission error here to avoid mistaking it
// for an empty result (R21, KTD4). Callers decode the returned body into their own types.
func (c *Client) getGated(ctx context.Context, path, op string) ([]byte, error) {
	body, err := c.getOp(ctx, path, op)
	if err != nil {
		return nil, err
	}
	if derr := dataAccessDeniedError(op, body); derr != nil {
		return nil, derr
	}
	return body, nil
}

// decodeFolders decodes a folder list route response into a folder slice.
func (c *Client) decodeFolders(ctx context.Context, path, op string) ([]Folder, error) {
	body, err := c.getGated(ctx, path, op)
	if err != nil {
		return nil, err
	}
	var folders []Folder
	if err := json.Unmarshal(body, &folders); err != nil {
		return nil, fmt.Errorf("failed to parse folder list: %w", err)
	}
	return folders, nil
}

// CreateFolder creates a single folder via POST /projects/{id}/folders.
// A nil parentFolderID creates it at the root (the AIDF DTO field is optional, so the key is not sent).
func (c *Client) CreateFolder(ctx context.Context, projectID, name string, parentFolderID *int64) (*Folder, error) {
	payload := map[string]any{"name": name}
	if parentFolderID != nil {
		payload["parentFolderId"] = *parentFolderID
	}
	body, err := c.postJSON(ctx, projectPath(projectID, "/folders"), "POST /projects/{id}/folders", payload)
	if err != nil {
		return nil, err
	}
	var out Folder
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse folder create response: %w", err)
	}
	return &out, nil
}

// CreateFolderPaths creates path trees in bulk via POST /projects/{id}/folders/create-paths and returns
// a "path string → folderId" map. Each path is an array of folder names from parent to child.
// ⚠️ AIDF does not reuse existing folders with the same name; it creates new ones (same policy as manual creation).
func (c *Client) CreateFolderPaths(ctx context.Context, projectID string, paths [][]string, parentFolderID *int64) (map[string]int64, error) {
	payload := map[string]any{"paths": paths}
	if parentFolderID != nil {
		payload["parentFolderId"] = *parentFolderID
	}
	body, err := c.postJSON(ctx, projectPath(projectID, "/folders/create-paths"), "POST /projects/{id}/folders/create-paths", payload)
	if err != nil {
		return nil, err
	}
	var out struct {
		FolderIDsByPath map[string]int64 `json:"folderIdsByPath"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse folder path create response: %w", err)
	}
	return out.FolderIDsByPath, nil
}

// MoveFolder changes a folder's parent via PATCH /projects/{id}/folders/{folderId}/move.
// A nil parentFolderID moves it to the root — omitting the key would be indistinguishable from "no change",
// so null is sent explicitly (the nullable contract of AIDF MoveFolderDto).
func (c *Client) MoveFolder(ctx context.Context, projectID string, folderID int64, parentFolderID *int64) (*Folder, error) {
	path := projectPath(projectID, "/folders/"+strconv.FormatInt(folderID, 10)+"/move")
	body, err := c.patchJSON(ctx, path, "PATCH /projects/{id}/folders/{folderId}/move", map[string]any{
		"parentFolderId": parentFolderID,
	})
	if err != nil {
		return nil, err
	}
	var out Folder
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse folder move response: %w", err)
	}
	return &out, nil
}

// DeleteFolder calls DELETE /projects/{id}/folders/{folderId}.
// ⚠️ AIDF soft-deletes subfolders and the documents in them too (no empty-folder check).
// Callers check first through ops.DeleteEmptyFolder or ops.DeleteFolderTree, which count what goes with it.
func (c *Client) DeleteFolder(ctx context.Context, projectID string, folderID int64) error {
	path := projectPath(projectID, "/folders/"+strconv.FormatInt(folderID, 10))
	_, err := c.deleteJSON(ctx, path, "DELETE /projects/{id}/folders/{folderId}")
	return err
}

// CountFolderDocuments counts documents directly in a folder (subfolders not included).
// AIDF returns a page object with totalCount instead of the full array only when the limit key is present, so it calls with limit=1.
// Assuming 0 (empty folder) for a response without totalCount would defeat the pre-delete check, so it is rejected with an error.
func (c *Client) CountFolderDocuments(ctx context.Context, projectID string, folderID int64) (int64, error) {
	const op = "GET /projects/{id}/documents"
	path := projectPath(projectID, "/documents?folderId="+strconv.FormatInt(folderID, 10)+"&limit=1")
	body, err := c.getGated(ctx, path, op)
	if err != nil {
		return 0, err
	}
	var page struct {
		TotalCount *int64 `json:"totalCount"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return 0, fmt.Errorf("failed to parse document count response: %w", err)
	}
	if page.TotalCount == nil {
		return 0, fmt.Errorf("cannot determine the document count (no totalCount in response)")
	}
	return *page.TotalCount, nil
}

// MoveDocument moves a document to another folder via PATCH /projects/{id}/documents/{projectDocumentId}/folder.
// ⚠️ The path parameter is project_documents.id, not documents.id.
// A nil folderID moves it to the root.
func (c *Client) MoveDocument(ctx context.Context, projectID string, projectDocumentID int64, folderID *int64) (*MoveDocumentResult, error) {
	path := projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+"/folder")
	body, err := c.patchJSON(ctx, path, "PATCH /projects/{id}/documents/{projectDocumentId}/folder", map[string]any{
		"folderId": folderID,
	})
	if err != nil {
		return nil, err
	}
	var out MoveDocumentResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse document move response: %w", err)
	}
	return &out, nil
}

// SetDocumentCategory changes a document's category via
// PATCH /projects/{id}/documents/{projectDocumentId}/category. A nil categoryKey removes the category (uncategorized).
// ⚠️ The path parameter is project_documents.id.
func (c *Client) SetDocumentCategory(ctx context.Context, projectID string, projectDocumentID int64, categoryKey *string) (*DocumentCategoryResult, error) {
	path := projectPath(projectID, "/documents/"+strconv.FormatInt(projectDocumentID, 10)+"/category")
	body, err := c.patchJSON(ctx, path, "PATCH /projects/{id}/documents/{projectDocumentId}/category", map[string]any{
		"categoryKey": categoryKey,
	})
	if err != nil {
		return nil, err
	}
	var out DocumentCategoryResult
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse category change response: %w", err)
	}
	return &out, nil
}
