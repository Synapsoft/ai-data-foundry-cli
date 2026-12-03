package cli

import (
	"net/http"
	"strings"
	"testing"
)

const (
	projBase    = "/api/v1/projects/P1"
	projDetail  = `{"publicId":"P1","name":"계약서","description":"설명","userId":"owner@x","downloadEnabled":false,"autoAssignEnabled":true,"isDefault":false,"activeFlowId":null,"isOwner":true,"isAdmin":true,"createdAt":"c","updatedAt":"u","ownerName":"주인"}`
	inviteToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func projectFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + projBase:                                {0, projDetail},
		"PATCH " + projBase:                              {0, projDetail},
		"POST /api/v1/projects":                          {http.StatusCreated, `{"publicId":"NEW1234567","name":"새","activeFlowId":null}`},
		"GET /api/v1/projects/summary":                   {0, `[{"publicId":"P1","name":"계약서"}]`},
		"GET /api/v1/projects/default/status":            {0, `{"exists":false}`},
		"POST /api/v1/projects/default":                  {http.StatusCreated, `{"publicId":"DEF1234567","name":"기본"}`},
		"GET " + projBase + "/members":                   {0, `[{"id":null,"userId":"owner@x","name":"주인","status":"ACTIVE","role":"BOTH","isAdmin":true,"rbacRoleKind":"OWNER","rbacRoleId":1,"rbacRoleName":"owner"},{"id":2,"userId":"b@x","name":null,"status":"ACTIVE","role":null,"isAdmin":false,"rbacRoleKind":"DEFAULT","rbacRoleId":3,"rbacRoleName":"default"}]`},
		"GET " + projBase + "/members/ingestion-sources": {http.StatusForbidden, `{"message":"forbidden"}`},
		"GET " + projBase + "/roles":                     {0, `[{"id":1,"name":"owner","roleKind":"OWNER","permissionKeys":["data.access.all","flow.edit_run"],"categoryKeys":[]}]`},
		"GET " + projBase + "/permissions":               {0, `[{"key":"data.access.all","name":"전체 데이터 접근","description":"모두","group":"data","sortOrder":10}]`},
		"GET " + projBase + "/me/access":                 {0, `{"projectId":7,"isOwner":false,"isAdmin":false,"roleKind":"CUSTOM","roleId":5,"roleName":"검수","permissions":["data.access.category","ingestion.view"],"allowedCategoryKeys":["c1","c2"]}`},
		"GET " + projBase + "/invitations":               {0, `[{"id":9,"inviterId":"owner@x","email":"b@x","status":"EXPIRED","role":"REVIEWER","roleId":null,"updatedAt":"u"}]`},
		"POST /api/v1/projects/invitations/accept":       {http.StatusCreated, `{"success":true,"projectPublicId":"JOINED0001"}`},
	})
}

func TestProjectGetAndReads(t *testing.T) {
	f := projectFake(t)
	r := runRoutes(t, f, "project", "get")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, "KEY") || !strings.Contains(r.stdout, "autoAssignEnabled  true") || !strings.Contains(r.stdout, "owner              owner@x") {
		t.Errorf("get: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "get", "--json")
	if !strings.HasPrefix(r.stdout, `{"publicId":"P1"`) || strings.Count(r.stdout, "\n") != 1 {
		t.Errorf("get --json: %q", r.stdout)
	}
	r = runRoutes(t, f, "project", "members")
	if r.code != ExitOK || !strings.Contains(r.stdout, "USER_ID") || !strings.Contains(r.stdout, "b@x") || !strings.Contains(r.stdout, "owner@x") {
		t.Errorf("members: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "roles")
	if r.code != ExitOK || !strings.Contains(r.stdout, "data.access.all,flow.edit_run") {
		t.Errorf("roles: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "permissions")
	if r.code != ExitOK || !strings.Contains(r.stdout, "GROUP") || !strings.Contains(r.stdout, "전체 데이터 접근") {
		t.Errorf("permissions: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "access")
	if r.code != ExitOK || !strings.Contains(r.stdout, "roleName") || !strings.Contains(r.stdout, "c1,c2") || !strings.Contains(r.stdout, "\nPERMISSION\ndata.access.category\ningestion.view\n") {
		t.Errorf("access: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "invitations")
	if r.code != ExitOK || !strings.Contains(r.stdout, "EXPIRED") || !strings.Contains(r.stdout, "REVIEWER") {
		t.Errorf("invitations: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "project", "default-status")
	if r.code != ExitOK || r.stdout != "false\n" {
		t.Errorf("default-status: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "--json", "project", "member-sources")
	if e := jsonError(t, r.stderr); r.code != ExitError || e.Code != "permission_denied" || !strings.Contains(e.Message, "member.manage") {
		t.Errorf("member-sources 403: %d %q", r.code, r.stderr)
	}
}

func TestProjectCreateUpdate(t *testing.T) {
	f := projectFake(t)
	r := runRoutes(t, f, "project", "create", "--name", " 새 ", "--download", "false", "--default-flow")
	if r.code != ExitOK || r.stdout != "NEW1234567\n" || !strings.Contains(r.stderr, "flow use parse") {
		t.Errorf("create: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seenMethod("POST"); len(s) != 1 || s[0] != `POST /api/v1/projects {"name":"새","downloadEnabled":false,"defaultFlow":true}` {
		t.Errorf("create request: %v", s)
	}
	r = runRoutes(t, f, "project", "update", "--description", "", "--auto-assign", "true")
	if r.code != ExitOK || r.stdout != "P1\n" {
		t.Errorf("update: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seenMethod("PATCH"); len(s) != 1 || s[0] != `PATCH `+projBase+` {"description":"","autoAssignEnabled":true}` {
		t.Errorf("update request: %v", s)
	}
	r = runRoutes(t, f, "project", "create-default", "--name", "기본")
	if r.code != ExitOK || r.stdout != "DEF1234567\n" {
		t.Errorf("create-default: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seenMethod("POST"); len(s) != 2 || s[1] != `POST /api/v1/projects/default {"name":"기본"}` {
		t.Errorf("create-default request: %v", s)
	}
}

// If a default project exists, the server overwrites its name and description. So when one exists, the CLI must send nothing and stop with a conflict (6).
func TestProjectCreateDefaultRefusesExisting(t *testing.T) {
	f := projectFake(t)
	f.routes["GET /api/v1/projects/summary"] = stubResponse{0, `[{"publicId":"P1","name":"계약서"},{"publicId":"DEF1234567","name":"123"}]`}
	f.routes["GET /api/v1/projects/DEF1234567"] = stubResponse{0, `{"publicId":"DEF1234567","name":"123","description":"d","isDefault":true,"isOwner":true}`}
	r := runRoutes(t, f, "--json", "project", "create-default", "--name", "새 이름")
	e := jsonError(t, r.stderr)
	if r.code != ExitConflict || e.Code != "default_project_exists" || e.Details == nil || e.Details.ProjectID != "DEF1234567" ||
		!strings.Contains(e.Message, "project update --name") {
		t.Errorf("when a default project exists: %d %q", r.code, r.stderr)
	}
	if s := f.seenMethod("POST"); len(s) != 0 {
		t.Errorf("must not send an overwriting request: %v", s)
	}
}

// Projects it cannot read and default projects owned by someone else are skipped, and it creates one.
func TestProjectCreateDefaultSkipsUnreadableAndNotOwned(t *testing.T) {
	f := projectFake(t)
	f.routes["GET /api/v1/projects/summary"] = stubResponse{0, `[{"publicId":"NOPE","name":"a"},{"publicId":"OTHER","name":"b"}]`}
	f.routes["GET /api/v1/projects/NOPE"] = stubResponse{http.StatusForbidden, `{"message":"forbidden"}`}
	f.routes["GET /api/v1/projects/OTHER"] = stubResponse{0, `{"publicId":"OTHER","name":"b","isDefault":true,"isOwner":false}`}
	if r := runRoutes(t, f, "project", "create-default", "--name", "새 이름"); r.code != ExitOK {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if s := f.seenMethod("POST"); len(s) != 1 {
		t.Errorf("should create the default project: %v", s)
	}
}

func TestProjectUsageErrorsSendNothing(t *testing.T) {
	f := projectFake(t)
	for _, args := range [][]string{
		{"project", "create"},
		{"project", "create", "--name", "  "},
		{"project", "create", "--name", "a", "--download", "maybe"},
		{"project", "update"},
		{"project", "update", "--name", ""},
		{"project", "create-default"},
		{"project", "get", "extra"},
		{"project", "accept-invite"},
		{"project", "accept-invite", "has space"},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestProjectAcceptInvite(t *testing.T) {
	f := projectFake(t)
	r := runRoutes(t, f, "project", "accept-invite", "https://aidf.example/invitations/accept?token="+inviteToken)
	if r.code != ExitOK || r.stdout != "JOINED0001\n" || strings.Contains(r.stderr, inviteToken) {
		t.Errorf("link: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `POST /api/v1/projects/invitations/accept {"token":"`+inviteToken+`"}` {
		t.Errorf("requests: %v", s)
	}

	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	r = run(t, dir, inviteToken+"\n", "project", "accept-invite", "-", "--base-url", f.URL)
	if r.code != ExitOK || r.stdout != "JOINED0001\n" {
		t.Errorf("stdin: %d %q %q", r.code, r.stdout, r.stderr)
	}

	bad := newRouteFake(t, map[string]stubResponse{
		"POST /api/v1/projects/invitations/accept": {http.StatusBadRequest, `{"errorCode":"INVITATION_EXPIRED","message":"Invitation has expired"}`},
	})
	r = runRoutes(t, bad, "--json", "project", "accept-invite", inviteToken)
	if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "invalid_input" || !strings.Contains(e.Message, "expired") || strings.Contains(r.stderr, inviteToken) {
		t.Errorf("expired: %d %q", r.code, r.stderr)
	}
}
