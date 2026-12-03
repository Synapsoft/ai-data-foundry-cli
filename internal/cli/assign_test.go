package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const assignBase = "/api/v1/projects/P1/documents/7/assignments"

const assignRow = `{"pageId":101,"reviewerId":"u1","approverId":"u2","assignedAt":"2026-11-19T01:00:00.000Z","updatedAt":"2026-11-19T01:00:00.000Z"}`

func assignFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"GET " + assignBase:                                        {0, `[{"pageId":101,"reviewerId":"u1","approverId":null,"assignedAt":"a","updatedAt":"2026-11-19","projectDocumentId":7,"pageNum":1,"state":"IN_PROGRESS"}]`},
		"POST " + assignBase + "/pages/1":                          {http.StatusCreated, assignRow},
		"POST " + assignBase + "/bulk":                             {http.StatusCreated, `[` + assignRow + `]`},
		"PATCH " + assignBase + "/pages/1":                         {0, assignRow},
		"PATCH " + assignBase + "/bulk":                            {0, `[` + assignRow + `]`},
		"POST " + assignBase + "/bulk/replace":                     {http.StatusCreated, `[` + assignRow + `]`},
		"POST " + assignBase + "/bulk/apply":                       {http.StatusCreated, `{"success":true,"saved":2,"message":"Successfully saved 2 assignments"}`},
		"POST /api/v1/projects/P1/documents/8/assignments/pages/1": {http.StatusForbidden, `{"statusCode":403,"message":"Admin permission required for this project","error":"Forbidden"}`},
		"POST /api/v1/projects/P1/documents/9/assignments/bulk":    {http.StatusConflict, `{"statusCode":409,"message":"Pages [1] are already assigned"}`},
	})
}

func TestAssignList(t *testing.T) {
	f := assignFake(t)
	r := runRoutes(t, f, "assign", "list", "7", "--role", "approver")
	if r.code != ExitOK || !strings.Contains(r.stdout, "PAGE_NUM") || !strings.Contains(r.stdout, "1         IN_PROGRESS  u1           -") {
		t.Errorf("list: %d %q", r.code, r.stdout)
	}
	if s := f.seen(); s[0] != "GET "+assignBase+"?role=approver" {
		t.Errorf("requests: %v", s)
	}
	r = runRoutes(t, f, "assign", "list", "7", "--json")
	if !strings.HasPrefix(r.stdout, `[{"pageId":101,`) {
		t.Errorf("list --json: %q", r.stdout)
	}
}

func TestAssignWritesPickRoute(t *testing.T) {
	f := assignFake(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"assign", "set", "7", "1", "--reviewer", "u1", "--approver", "u2"}, `POST ` + assignBase + `/pages/1 {"approverId":"u2","reviewerId":"u1"}`},
		{[]string{"assign", "set", "7", "1", "2", "--reviewer", "u1", "--approver", "u2"}, `POST ` + assignBase + `/bulk {"approverId":"u2","pageNums":[1,2],"reviewerId":"u1"}`},
		{[]string{"assign", "update", "7", "1", "--reviewer", "u4", "--approver", "u3"}, `PATCH ` + assignBase + `/pages/1 {"approverId":"u3","reviewerId":"u4"}`},
		{[]string{"assign", "update", "7", "1", "2", "--reviewer", "u4", "--approver", "u3"}, `PATCH ` + assignBase + `/bulk {"approverId":"u3","pageNums":[1,2],"reviewerId":"u4"}`},
		{[]string{"assign", "replace", "7", "1", "--reviewer", "u1", "--approver", "u2", "--yes"}, `POST ` + assignBase + `/bulk/replace {"approverId":"u2","pageNums":[1],"reviewerId":"u1"}`},
	}
	for _, tc := range cases {
		n := len(f.seen())
		r := runRoutes(t, f, tc.args...)
		if r.code != ExitOK || !strings.Contains(r.stdout, "101      u1           u2") || !strings.Contains(r.stderr, "notified of the assignment") {
			t.Errorf("%v: %d %q %q", tc.args, r.code, r.stdout, r.stderr)
		}
		if s := f.seen(); len(s) != n+1 || s[n] != tc.want {
			t.Errorf("%v requests: %v", tc.args, s[n:])
		}
	}
	r := runRoutes(t, f, "assign", "set", "7", "1", "--reviewer", "u1", "--approver", "u2", "--json")
	if r.stdout != assignRow+"\n" {
		t.Errorf("set --json should print the raw server response: %q", r.stdout)
	}
}

func TestAssignReplaceNeedsYesAndInt4Args(t *testing.T) {
	f := assignFake(t)
	r := runRoutes(t, f, "assign", "replace", "7", "1", "--reviewer", "u1", "--approver", "u2")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "overwrites") || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("without --yes: %d %q", r.code, r.stderr)
	}
	for _, args := range [][]string{
		{"assign", "list", "2147483648"},
		{"assign", "set", "2147483648", "1", "--reviewer", "u1", "--approver", "u2"},
		{"assign", "set", "7", "2147483648", "--reviewer", "u1", "--approver", "u2"},
		{"assign", "update", "7", "1", "2147483648", "--reviewer", "u1", "--approver", "u2"},
		{"assign", "apply", "2147483648", "-", "--yes"},
	} {
		if r := runRoutes(t, f, args...); r.code != ExitUsage || !strings.Contains(r.stderr, "too large") {
			t.Errorf("%v: %d %q", args, r.code, r.stderr)
		}
	}
	file := filepath.Join(t.TempDir(), "big.json")
	_ = os.WriteFile(file, []byte(`[{"pageNum":2147483648,"reviewerId":"u1"}]`), 0o644)
	if r := runRoutes(t, f, "assign", "apply", "7", file, "--yes"); r.code != ExitUsage || !strings.Contains(r.stderr, "2147483647") {
		t.Errorf("apply pageNum upper bound: %d %q", r.code, r.stderr)
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestAssignApply(t *testing.T) {
	f := assignFake(t)
	file := filepath.Join(t.TempDir(), "a.json")
	_ = os.WriteFile(file, []byte(`[{"pageNum":1,"reviewerId":"u1","approverId":"u2"},{"pageNum":2,"reviewerId":"u1","approverId":null}]`), 0o644)
	r := runRoutes(t, f, "assign", "apply", "7", file)
	if r.code != ExitUsage || !strings.Contains(r.stderr, "--yes") {
		t.Errorf("without --yes: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "assign", "apply", "7", file, "--yes")
	if r.code != ExitOK || r.stdout != "2\n" || !strings.Contains(r.stderr, "pages not in the file keep their assignments") {
		t.Errorf("apply: %d %q %q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `POST `+assignBase+`/bulk/apply {"assignments":[{"pageNum":1,"reviewerId":"u1","approverId":"u2"},{"pageNum":2,"reviewerId":"u1"}]}` {
		t.Errorf("requests: %v", s)
	}
}

func TestAssignUsageErrors(t *testing.T) {
	f := assignFake(t)
	dir := t.TempDir()
	bad := map[string]string{
		"obj.json":     `{"assignments":[]}`,
		"empty.json":   `[]`,
		"extra.json":   `[{"pageNum":1,"reviewerId":"u1","foo":1}]`,
		"dup.json":     `[{"pageNum":1,"reviewerId":"u1"},{"pageNum":1,"reviewerId":"u2"}]`,
		"same.json":    `[{"pageNum":1,"reviewerId":"u1","approverId":"u1"}]`,
		"norev.json":   `[{"pageNum":1}]`,
		"zero.json":    `[{"pageNum":0,"reviewerId":"u1"}]`,
		"notjson.json": `nope`,
	}
	var cases [][]string
	for name, body := range bad {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte(body), 0o644)
		cases = append(cases, []string{"assign", "apply", "7", p, "--yes"})
	}
	cases = append(cases,
		[]string{"assign", "list", "7", "--role", "worker"},
		[]string{"assign", "set", "7"},
		[]string{"assign", "set", "7", "1", "--reviewer", "u1"},
		[]string{"assign", "set", "7", "1", "--reviewer", "u1", "--approver", "u1"},
		[]string{"assign", "set", "7", "1", "1", "--reviewer", "u1", "--approver", "u2"},
		[]string{"assign", "set", "7", "x", "--reviewer", "u1", "--approver", "u2"},
		[]string{"assign", "update", "7", "1"},
		[]string{"assign", "update", "7", "1", "--reviewer", " ", "--approver", "u3"},
		[]string{"assign", "update", "7", "1", "--reviewer", "u4"},
		[]string{"assign", "replace", "7", "1", "--approver", "u2"},
		[]string{"assign", "apply", "7"},
	)
	for _, args := range cases {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestAssignServerErrors(t *testing.T) {
	f := assignFake(t)
	r := runRoutes(t, f, "--json", "assign", "set", "8", "1", "--reviewer", "u1", "--approver", "u2")
	if r.code != ExitError || errorCode(t, r.stderr) != "permission_denied" || !strings.Contains(r.stderr, "aidf project access") {
		t.Errorf("403: %d %q", r.code, r.stderr)
	}
	r = runRoutes(t, f, "--json", "assign", "set", "9", "1", "2", "--reviewer", "u1", "--approver", "u2")
	if r.code != ExitConflict || errorCode(t, r.stderr) != "conflict" || !strings.Contains(r.stderr, "aidf assign update") {
		t.Errorf("409: %d %q", r.code, r.stderr)
	}
}
