package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const projectJSON = `{"publicId":"P1abcdefgh","name":"계약서","description":null,"userId":"u@x","downloadEnabled":false,"autoAssignEnabled":true,"isDefault":false,"langflowFolderId":"f","activeFlowId":null,"isOwner":true,"isAdmin":true,"createdAt":"2026-11-19T01:00:00.000Z","updatedAt":"2026-11-19T01:00:00.000Z","ownerName":"홍길동"}`

func projBoolp(v bool) *bool    { return &v }
func projStrp(v string) *string { return &v }

func TestCreateProjectSendsOnlyGivenFields(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, projectJSON)
	p, err := c.CreateProject(context.Background(), ProjectCreate{Name: "계약서", DownloadEnabled: projBoolp(false), DefaultFlow: projBoolp(true)})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPost || got.path != "/api/v1/projects" || got.body != `{"name":"계약서","downloadEnabled":false,"defaultFlow":true}` {
		t.Errorf("request: %s %s %s", got.method, got.path, got.body)
	}
	if p.PublicID != "P1abcdefgh" || p.ActiveFlowID != nil || !*p.IsAdmin || len(p.Raw) == 0 {
		t.Errorf("response: %+v", p)
	}
}

func TestUpdateProjectAndDefault(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, projectJSON)
	if _, err := c.UpdateProject(context.Background(), "P1", ProjectUpdate{Description: projStrp(""), AutoAssignEnabled: projBoolp(true)}); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1" || got.body != `{"description":"","autoAssignEnabled":true}` {
		t.Errorf("update request: %s %s %s", got.method, got.path, got.body)
	}
	if (ProjectUpdate{}).Empty() != true || (ProjectUpdate{Name: projStrp("a")}).Empty() {
		t.Error("Empty check")
	}
	if _, err := c.CreateDefaultProject(context.Background(), "내 프로젝트", nil); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v1/projects/default" || got.body != `{"name":"내 프로젝트"}` {
		t.Errorf("default project request: %s %s", got.path, got.body)
	}
	c = jsonServer(t, &got, 0, `{"exists":true}`)
	st, err := c.DefaultProjectStatus(context.Background())
	if err != nil || !st.Exists || got.path != "/api/v1/projects/default/status" {
		t.Errorf("default status: %+v %v %s", st, err, got.path)
	}
}

func TestProjectReads(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":null,"userId":"owner@x","name":"주인","profileImageUrl":null,"status":"ACTIVE","role":"BOTH","isAdmin":true,"rbacRoleKind":"OWNER","rbacRoleId":3,"rbacRoleName":"owner"}]`)
	ms, err := c.ListProjectMembers(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/members" || ms.Items[0].UserID != "owner@x" || *ms.Items[0].RbacRoleID != 3 {
		t.Errorf("members: %s %+v %v", got.path, ms, err)
	}
	c = jsonServer(t, &got, 0, `{"counts":{"a@x":2}}`)
	src, err := c.MemberIngestionSourceCounts(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/members/ingestion-sources" || src.Counts["a@x"] != 2 {
		t.Errorf("source counts: %s %+v %v", got.path, src, err)
	}
	c = jsonServer(t, &got, 0, `[{"id":1,"name":"owner","roleKind":"OWNER","permissionKeys":["flow.edit_run"],"categoryKeys":[]}]`)
	roles, err := c.ListProjectRoles(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/roles" || roles.Items[0].PermissionKeys[0] != "flow.edit_run" {
		t.Errorf("roles: %s %+v %v", got.path, roles, err)
	}
	c = jsonServer(t, &got, 0, `[{"key":"data.access.all","name":"전체","description":"d","group":"data","sortOrder":10}]`)
	cat, err := c.PermissionCatalog(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/permissions" || cat.Items[0].Group != "data" {
		t.Errorf("permissions: %s %+v %v", got.path, cat, err)
	}
	c = jsonServer(t, &got, 0, `{"projectId":7,"isOwner":false,"isAdmin":false,"roleKind":"CUSTOM","roleId":5,"roleName":"검수","permissions":["data.access.category"],"allowedCategoryKeys":["c1"]}`)
	a, err := c.ProjectAccess(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/me/access" || *a.RoleName != "검수" || a.AllowedCategoryKeys[0] != "c1" {
		t.Errorf("access: %s %+v %v", got.path, a, err)
	}
	c = jsonServer(t, &got, 0, `[{"id":9,"inviterId":"me@x","email":"b@x","status":"EXPIRED","role":null,"roleId":null,"updatedAt":"2026-11-19T01:00:00.000Z"}]`)
	inv, err := c.ListProjectInvitations(context.Background(), "P1")
	if err != nil || got.path != "/api/v1/projects/P1/invitations" || inv.Items[0].Status != "EXPIRED" || inv.Items[0].Role != nil {
		t.Errorf("invitations: %s %+v %v", got.path, inv, err)
	}
}

func TestAcceptInvitationKeepsTokenOutOfErrors(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `{"success":true,"projectPublicId":"P9"}`)
	res, err := c.AcceptInvitation(context.Background(), "secret-token")
	if err != nil || res.ProjectPublicID != "P9" || got.path != "/api/v1/projects/invitations/accept" || got.body != `{"token":"secret-token"}` {
		t.Errorf("accept: %+v %v %s %s", res, err, got.path, got.body)
	}
	for status, body := range map[int]string{
		http.StatusBadRequest: `{"errorCode":"INVITATION_EXPIRED","message":"Invitation has expired secret-token"}`,
		http.StatusNotFound:   `{"message":"Invitation not found"}`,
	} {
		_, err := jsonServer(t, &got, status, body).AcceptInvitation(context.Background(), "secret-token")
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != status || strings.Contains(ae.Message, "secret-token") {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestProjectErrorTexts(t *testing.T) {
	var got capture
	_, err := jsonServer(t, &got, http.StatusBadRequest, `{"message":"Project name must be unique","code":"PROJECT_NAME_DUPLICATE"}`).
		CreateProject(context.Background(), ProjectCreate{Name: "a"})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != CodeProjectNameDuplicate || !strings.Contains(ae.Message, "same name") {
		t.Errorf("duplicate name: %v", err)
	}
	_, err = jsonServer(t, &got, http.StatusNotFound, `{}`).GetProject(context.Background(), "P1")
	if !errors.As(err, &ae) || !strings.Contains(ae.Message, "Project not found") {
		t.Errorf("404 message: %v", err)
	}
	_, err = jsonServer(t, &got, http.StatusForbidden, `{}`).PermissionCatalog(context.Background(), "P1")
	if !errors.As(err, &ae) || !IsPermissionDenied(err) || !strings.Contains(ae.Message, "role.manage") {
		t.Errorf("403 message: %v", err)
	}
}
