package api

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

const (
	opFolderTree          = "GET /projects/{id}/folders/tree"
	opRenameFolder        = "PATCH /projects/{id}/folders/{folderId}"
	opFolderAccess        = "GET /projects/{id}/folders/access-overview"
	opInheritedVisibility = "GET /projects/{id}/folders/{folderId}/inherited-visibility"
	opFolderVisibility    = "PATCH /projects/{id}/folders/{folderId}/visibility"
)

const folderNotInProject = "The folder is not in the project or the API key user is not a member of the project (404): check the folderId with aidf folder tree"

// A 404 on folder routes means the folder or project was not found, not a document.
func init() {
	routeTexts[opRenameFolder] = routeText{notFound: folderNotInProject}
	routeTexts[opInheritedVisibility] = routeText{notFound: folderNotInProject}
	routeTexts[opFolderAccess] = routeText{notFound: projectNotFoundText}
	routeTexts[opFolderVisibility] = routeText{
		notFound: "The folder is not in the project, some --grant users are not project members, or the API key user is not a member of the project (404): check with aidf folder tree and aidf project members",
	}
}

// FolderTreeNode is a node of the folder tree. DocumentCount includes subfolders.
type FolderTreeNode struct {
	ID                  int64            `json:"id"`
	Name                string           `json:"name"`
	ParentFolderID      *int64           `json:"parentFolderId"`
	Depth               int              `json:"depth"`
	DocumentCount       int64            `json:"documentCount"`
	DirectDocumentCount int64            `json:"directDocumentCount"`
	StatusCounts        map[string]int64 `json:"statusCounts"`
	Children            []FolderTreeNode `json:"children"`
}

// FolderTree is the folder tree. Root holds the project-wide count and DirectDocumentCount the documents directly at the root.
type FolderTree struct {
	Root struct {
		DocumentCount       int64            `json:"documentCount"`
		DirectDocumentCount int64            `json:"directDocumentCount"`
		StatusCounts        map[string]int64 `json:"statusCounts"`
	} `json:"root"`
	Folders []FolderTreeNode `json:"folders"`
	Raw     json.RawMessage  `json:"-"`
}

// FolderRenamed is the result of a folder rename.
type FolderRenamed struct {
	Folder
	Raw json.RawMessage `json:"-"`
}

// FolderAccess is one row of the folder visibility overview. A nil ConfiguredScope means this folder has no setting.
type FolderAccess struct {
	FolderID        int64    `json:"folderId"`
	ParentFolderID  *int64   `json:"parentFolderId"`
	Name            string   `json:"name"`
	ConfiguredScope *string  `json:"configuredScope"`
	EffectiveScope  string   `json:"effectiveScope"`
	Inherited       bool     `json:"inherited"`
	GrantCount      int64    `json:"grantCount"`
	GrantedUserIDs  []string `json:"grantedUserIds"`
}

// FolderAccessOverview is the full folder visibility overview.
type FolderAccessOverview struct {
	Items []FolderAccess
	Raw   json.RawMessage
}

// InheritedVisibility is the parent setting a folder follows once its setting is removed. A nil SourceFolderID means no parent setting (all).
type InheritedVisibility struct {
	Scope            string          `json:"scope"`
	SourceFolderID   *int64          `json:"sourceFolderId"`
	SourceFolderName *string         `json:"sourceFolderName"`
	GrantedUserIDs   []string        `json:"grantedUserIds"`
	Raw              json.RawMessage `json:"-"`
}

// FolderVisibility is the result of a visibility change. A nil ConfiguredScope means the setting was removed (all).
type FolderVisibility struct {
	FolderID          int64           `json:"folderId"`
	ConfiguredScope   *string         `json:"configuredScope"`
	PrunedFolderCount int64           `json:"prunedFolderCount"`
	Raw               json.RawMessage `json:"-"`
}

func folderPath(projectID string, folderID int64, suffix string) string {
	return projectPath(projectID, "/folders/"+strconv.FormatInt(folderID, 10)+suffix)
}

// GetFolderTree returns the folder tree with counts. depth 0 means the server default (3). depth only cuts nodes; counts cover all descendants.
func (c *Client) GetFolderTree(ctx context.Context, projectID string, depth int) (*FolderTree, error) {
	v := url.Values{}
	if depth > 0 {
		v.Set("depth", strconv.Itoa(depth))
	}
	var out FolderTree
	if err := c.getRaw(ctx, withQuery(projectPath(projectID, "/folders/tree"), v), opFolderTree, &out, &out.Raw, "folder tree"); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenameFolder renames a folder. The server trims leading and trailing whitespace.
func (c *Client) RenameFolder(ctx context.Context, projectID string, folderID int64, name string) (*FolderRenamed, error) {
	body, err := c.patchJSON(ctx, folderPath(projectID, folderID, ""), opRenameFolder, map[string]string{"name": name})
	if err != nil {
		return nil, err
	}
	var out FolderRenamed
	if err := parseRaw(body, &out, &out.Raw, "folder rename response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetFolderAccessOverview returns the visibility overview of all folders in the project (member.manage).
func (c *Client) GetFolderAccessOverview(ctx context.Context, projectID string) (*FolderAccessOverview, error) {
	var out FolderAccessOverview
	if err := c.getRaw(ctx, projectPath(projectID, "/folders/access-overview"), opFolderAccess, &out.Items, &out.Raw, "folder visibility overview"); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetInheritedVisibility returns the parent setting that applies once the folder setting is removed (member.manage).
func (c *Client) GetInheritedVisibility(ctx context.Context, projectID string, folderID int64) (*InheritedVisibility, error) {
	var out InheritedVisibility
	if err := c.getRaw(ctx, folderPath(projectID, folderID, "/inherited-visibility"), opInheritedVisibility, &out, &out.Raw, "inherited visibility"); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetFolderVisibility changes a folder's visibility (member.manage). grants are sent only when scope=member.
// all removes the setting row and designated members so the parent setting applies.
func (c *Client) SetFolderVisibility(ctx context.Context, projectID string, folderID int64, scope string, grants []string) (*FolderVisibility, error) {
	payload := map[string]any{"scope": scope}
	if grants != nil {
		payload["grantedUserIds"] = grants
	}
	body, err := c.patchJSON(ctx, folderPath(projectID, folderID, "/visibility"), opFolderVisibility, payload)
	if err != nil {
		return nil, err
	}
	var out FolderVisibility
	if err := parseRaw(body, &out, &out.Raw, "folder visibility change response"); err != nil {
		return nil, err
	}
	return &out, nil
}
