package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

const (
	opGetProject           = "GET /projects/{id}"
	opCreateProject        = "POST /projects"
	opUpdateProject        = "PATCH /projects/{id}"
	opDefaultProjectStatus = "GET /projects/default/status"
	opCreateDefaultProject = "POST /projects/default"
	opProjectMembers       = "GET /projects/{id}/members"
	opMemberSources        = "GET /projects/{id}/members/ingestion-sources"
	opProjectRoles         = "GET /projects/{id}/roles"
	opProjectPermissions   = "GET /projects/{id}/permissions"
	opProjectAccess        = "GET /projects/{id}/me/access"
	opProjectInvitations   = "GET /projects/{id}/invitations"
	opAcceptInvitation     = "POST /projects/invitations/accept"
)

// errorCode/code body values of project routes.
const (
	CodeProjectNameDuplicate = "PROJECT_NAME_DUPLICATE"
	CodeInvitationExpired    = "INVITATION_EXPIRED"
)

// ProjectDetail is a single project. The server omits the internal integer id and returns only publicId.
type ProjectDetail struct {
	PublicID          string          `json:"publicId"`
	Name              string          `json:"name"`
	Description       *string         `json:"description"`
	UserID            string          `json:"userId"`
	OwnerName         *string         `json:"ownerName"`
	DownloadEnabled   bool            `json:"downloadEnabled"`
	AutoAssignEnabled bool            `json:"autoAssignEnabled"`
	IsDefault         bool            `json:"isDefault"`
	IsOwner           *bool           `json:"isOwner"`
	IsAdmin           *bool           `json:"isAdmin"`
	LangflowFolderID  *string         `json:"langflowFolderId"`
	ActiveFlowID      *string         `json:"activeFlowId"`
	CreatedAt         string          `json:"createdAt"`
	UpdatedAt         string          `json:"updatedAt"`
	Raw               json.RawMessage `json:"-"`
}

// ProjectCreate is the POST /projects body. nil fields are not sent (the server DTO rejects unknown keys with 400).
type ProjectCreate struct {
	Name              string  `json:"name"`
	Description       *string `json:"description,omitempty"`
	DownloadEnabled   *bool   `json:"downloadEnabled,omitempty"`
	AutoAssignEnabled *bool   `json:"autoAssignEnabled,omitempty"`
	DefaultFlow       *bool   `json:"defaultFlow,omitempty"`
}

// ProjectUpdate is the PATCH /projects/{id} body. Only the given fields change.
type ProjectUpdate struct {
	Name              *string `json:"name,omitempty"`
	Description       *string `json:"description,omitempty"`
	DownloadEnabled   *bool   `json:"downloadEnabled,omitempty"`
	AutoAssignEnabled *bool   `json:"autoAssignEnabled,omitempty"`
}

// Empty reports whether there is no field to change.
func (u ProjectUpdate) Empty() bool {
	return u.Name == nil && u.Description == nil && u.DownloadEnabled == nil && u.AutoAssignEnabled == nil
}

// DefaultProjectStatus reports whether a default project exists. The server returns true even if there are only received invitations.
type DefaultProjectStatus struct {
	Exists bool            `json:"exists"`
	Raw    json.RawMessage `json:"-"`
}

// ProjectMember is a single member. UserID is the user id used for review assignment.
type ProjectMember struct {
	UserID       string  `json:"userId"`
	Name         *string `json:"name"`
	Status       string  `json:"status"`
	Role         *string `json:"role"` // review role REVIEWER, APPROVER or BOTH. null means not a reviewer
	IsAdmin      bool    `json:"isAdmin"`
	RbacRoleKind string  `json:"rbacRoleKind"`
	RbacRoleID   *int64  `json:"rbacRoleId"`
	RbacRoleName string  `json:"rbacRoleName"`
}

// ProjectMembers is the member list.
type ProjectMembers struct {
	Items []ProjectMember
	Raw   json.RawMessage
}

// MemberSourceCounts is the number of ingestion sources registered per member (user id). Members with none are omitted.
type MemberSourceCounts struct {
	Counts map[string]int64 `json:"counts"`
	Raw    json.RawMessage  `json:"-"`
}

// ProjectRole is a single project role.
type ProjectRole struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	RoleKind       string   `json:"roleKind"`
	PermissionKeys []string `json:"permissionKeys"`
	CategoryKeys   []string `json:"categoryKeys"`
}

// ProjectRoles is the role list.
type ProjectRoles struct {
	Items []ProjectRole
	Raw   json.RawMessage
}

// PermissionEntry is a single permission that can be granted to a custom role.
type PermissionEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Group       string `json:"group"`
}

// PermissionCatalog is the permission catalog.
type PermissionCatalog struct {
	Items []PermissionEntry
	Raw   json.RawMessage
}

// ProjectAccess summarizes the API key user's permissions on this project. The projectId in the response is an internal integer and is ignored.
type ProjectAccess struct {
	IsOwner             bool            `json:"isOwner"`
	IsAdmin             bool            `json:"isAdmin"`
	RoleKind            *string         `json:"roleKind"`
	RoleID              *int64          `json:"roleId"`
	RoleName            *string         `json:"roleName"`
	Permissions         []string        `json:"permissions"`
	AllowedCategoryKeys []string        `json:"allowedCategoryKeys"`
	Raw                 json.RawMessage `json:"-"`
}

// ProjectInvitation is a single invitation I sent.
type ProjectInvitation struct {
	ID        int64   `json:"id"`
	Email     string  `json:"email"`
	Status    string  `json:"status"`
	Role      *string `json:"role"`
	RoleID    *int64  `json:"roleId"`
	UpdatedAt string  `json:"updatedAt"`
}

// ProjectInvitations is the invitation list.
type ProjectInvitations struct {
	Items []ProjectInvitation
	Raw   json.RawMessage
}

// AcceptedInvitation is the result of accepting an invitation.
type AcceptedInvitation struct {
	ProjectPublicID string          `json:"projectPublicId"`
	Raw             json.RawMessage `json:"-"`
}

// projectText holds status messages for project and account routes. Only filled where the default ("Document not found") does not fit.
type projectText struct{ badRequest, forbidden, notFound string }

const (
	projectNotFoundText = "Project not found (404): the project does not exist or the API key user is not a member"
	projectMemberText   = "No access to the project (403): check that the API key user is a member of the project"
)

var projectTexts = map[string]projectText{
	opGetProject:           {forbidden: projectMemberText, notFound: projectNotFoundText},
	opCreateProject:        {badRequest: "Cannot create the project (400): check the name (required) and description length"},
	opUpdateProject:        {badRequest: "Cannot change the project (400): check the name and description length", forbidden: "No permission to change the project (403): check that the API key user is an admin of the project", notFound: projectNotFoundText},
	opCreateDefaultProject: {badRequest: "Cannot create the default project (400): check the name and description length"},
	opProjectMembers:       {forbidden: projectMemberText, notFound: projectNotFoundText},
	opMemberSources:        {forbidden: "No permission to view ingestion source counts per member (403): the API key user needs member.manage on the project", notFound: projectNotFoundText},
	opProjectRoles:         {forbidden: projectMemberText, notFound: projectNotFoundText},
	opProjectPermissions:   {forbidden: "No permission to view the permission list (403): the API key user needs role.manage on the project", notFound: projectNotFoundText},
	opProjectAccess:        {forbidden: projectMemberText, notFound: projectNotFoundText},
	opProjectInvitations:   {forbidden: projectMemberText, notFound: projectNotFoundText},
	opAcceptInvitation:     {badRequest: "Cannot accept the invitation (400): it was already accepted or canceled, or it was not sent to the API key user", notFound: "Invitation not found (404): check the token"},
}

// projectError replaces the error message with the route message. Known body codes take precedence.
func projectError(err error) error {
	var ae *APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Code {
	case CodeProjectNameDuplicate:
		ae.Message = "A project with the same name already exists (400 PROJECT_NAME_DUPLICATE). Use a different name"
		return err
	case CodeInvitationExpired:
		ae.Message = "The invitation has expired (400 INVITATION_EXPIRED). Ask the inviter to send it again"
		return err
	}
	t, ok := projectTexts[ae.Op]
	if !ok {
		t, ok = accountTexts[ae.Op]
	}
	if !ok {
		return err
	}
	msg := map[int]string{
		http.StatusBadRequest: t.badRequest,
		http.StatusForbidden:  t.forbidden,
		http.StatusNotFound:   t.notFound,
	}[ae.Status]
	if msg != "" {
		ae.Message = msg
	}
	return err
}

// getProjectRaw applies route messages to getRaw.
func (c *Client) getProjectRaw(ctx context.Context, path, op string, out any, raw *json.RawMessage, what string) error {
	return projectError(c.getRaw(ctx, path, op, out, raw, what))
}

// sendProjectRaw sends a JSON request and decodes the response into out.
func (c *Client) sendProjectRaw(ctx context.Context, method, path, op string, payload, out any, raw *json.RawMessage, what string) error {
	body, err := c.sendJSON(ctx, method, path, op, payload)
	if err != nil {
		return projectError(err)
	}
	return parseRaw(body, out, raw, what)
}

// GetProject returns a single project. Visible to members.
func (c *Client) GetProject(ctx context.Context, projectID string) (*ProjectDetail, error) {
	var out ProjectDetail
	if err := c.getProjectRaw(ctx, projectPath(projectID, ""), opGetProject, &out, &out.Raw, "project"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateProject creates a project. With DefaultFlow it also creates a "parse only" default flow and makes it active;
// if that step fails the project is still created and ActiveFlowID comes back nil.
func (c *Client) CreateProject(ctx context.Context, req ProjectCreate) (*ProjectDetail, error) {
	var out ProjectDetail
	if err := c.sendProjectRaw(ctx, http.MethodPost, "/api/v1/projects", opCreateProject, req, &out, &out.Raw, "project create response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateProject changes the project name, description and options. Admins only.
func (c *Client) UpdateProject(ctx context.Context, projectID string, req ProjectUpdate) (*ProjectDetail, error) {
	var out ProjectDetail
	if err := c.sendProjectRaw(ctx, http.MethodPatch, projectPath(projectID, ""), opUpdateProject, req, &out, &out.Raw, "project update response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// DefaultProjectStatus reports whether the API key user has a default project.
func (c *Client) DefaultProjectStatus(ctx context.Context) (*DefaultProjectStatus, error) {
	var out DefaultProjectStatus
	if err := c.getProjectRaw(ctx, "/api/v1/projects/default/status", opDefaultProjectStatus, &out, &out.Raw, "default project status"); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateDefaultProject creates the default project. If one exists, it changes that project's name and description instead and returns it.
func (c *Client) CreateDefaultProject(ctx context.Context, name string, description *string) (*ProjectDetail, error) {
	payload := struct {
		Name        string  `json:"name"`
		Description *string `json:"description,omitempty"`
	}{name, description}
	var out ProjectDetail
	if err := c.sendProjectRaw(ctx, http.MethodPost, "/api/v1/projects/default", opCreateDefaultProject, payload, &out, &out.Raw, "default project create response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListProjectMembers lists project members. The owner comes first even without a member row.
func (c *Client) ListProjectMembers(ctx context.Context, projectID string) (*ProjectMembers, error) {
	var out ProjectMembers
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/members"), opProjectMembers, &out.Items, &out.Raw, "member list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// MemberIngestionSourceCounts returns the number of ingestion sources registered per member. Requires member.manage.
func (c *Client) MemberIngestionSourceCounts(ctx context.Context, projectID string) (*MemberSourceCounts, error) {
	var out MemberSourceCounts
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/members/ingestion-sources"), opMemberSources, &out, &out.Raw, "ingestion source counts per member"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListProjectRoles lists project roles. Visible to members.
func (c *Client) ListProjectRoles(ctx context.Context, projectID string) (*ProjectRoles, error) {
	var out ProjectRoles
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/roles"), opProjectRoles, &out.Items, &out.Raw, "role list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// PermissionCatalog lists permissions that can be granted to custom roles. Requires role.manage.
func (c *Client) PermissionCatalog(ctx context.Context, projectID string) (*PermissionCatalog, error) {
	var out PermissionCatalog
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/permissions"), opProjectPermissions, &out.Items, &out.Raw, "permission list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ProjectAccess summarizes the API key user's permissions on this project.
func (c *Client) ProjectAccess(ctx context.Context, projectID string) (*ProjectAccess, error) {
	var out ProjectAccess
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/me/access"), opProjectAccess, &out, &out.Raw, "project permissions"); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListProjectInvitations lists invitations the API key user sent for this project.
// While listing, the server marks pending invitations past their deadline as EXPIRED and saves them.
func (c *Client) ListProjectInvitations(ctx context.Context, projectID string) (*ProjectInvitations, error) {
	var out ProjectInvitations
	if err := c.getProjectRaw(ctx, projectPath(projectID, "/invitations"), opProjectInvitations, &out.Items, &out.Raw, "invitation list"); err != nil {
		return nil, err
	}
	return &out, nil
}

// AcceptInvitation joins the API key user to the project with an invitation token. The token is never put in errors.
func (c *Client) AcceptInvitation(ctx context.Context, token string) (*AcceptedInvitation, error) {
	payload := struct {
		Token string `json:"token"`
	}{token}
	var out AcceptedInvitation
	if err := c.sendProjectRaw(ctx, http.MethodPost, "/api/v1/projects/invitations/accept", opAcceptInvitation, payload, &out, &out.Raw, "invitation accept response"); err != nil {
		return nil, err
	}
	return &out, nil
}

// projectRequireObject returns an error saying what is missing when the body is empty or null. Nest sends null as an empty body.
func projectRequireObject(raw json.RawMessage, what string) error {
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return fmt.Errorf("the %s response is empty", what)
	}
	return nil
}
