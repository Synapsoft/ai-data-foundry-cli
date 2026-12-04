package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const extPath = "/api/v1/projects/P1/documents/11/external-ids"

func TestDocExternalIDsModes(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"PATCH " + extPath: {0, `{"id":11,"externalIds":{"법령ID":"009339","flSeq":"166005725"}}`}})
	r := runRoutes(t, f, "doc", "external-ids", "11", "--set", "법령ID=009339", "--set", "flSeq=166005725")
	if r.code != ExitOK || !strings.Contains(r.stdout, "KEY") || strings.Index(r.stdout, "flSeq") > strings.Index(r.stdout, "법령ID") {
		t.Fatalf("table in key order: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}

	file := filepath.Join(t.TempDir(), "ids.json")
	if err := os.WriteFile(file, []byte(`{"법령ID":"009339"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runRoutes(t, f, "doc", "external-ids", "11", "--from", file, "--json")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"id":11,"externalIds":{"법령ID":"009339","flSeq":"166005725"}}` {
		t.Errorf("--json should print the raw server response: %q", r.stdout)
	}
	if r := runRoutes(t, f, "doc", "external-ids", "11", "--clear"); r.code != ExitOK {
		t.Errorf("--clear: %d %q", r.code, r.stderr)
	}
	want := []string{
		`PATCH ` + extPath + ` {"externalIds":{"flSeq":"166005725","법령ID":"009339"}}`,
		`PATCH ` + extPath + ` {"externalIds":{"법령ID":"009339"}}`,
		`PATCH ` + extPath + ` {"externalIds":{}}`,
	}
	if s := f.seen(); strings.Join(s, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s", strings.Join(s, "\n"))
	}
}

func TestDocExternalIDsInputErrors(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{})
	dir := t.TempDir()
	numeric := filepath.Join(dir, "n.json")
	_ = os.WriteFile(numeric, []byte(`{"법령ID":9339}`), 0o644)
	array := filepath.Join(dir, "a.json")
	_ = os.WriteFile(array, []byte(`["a"]`), 0o644)
	for _, args := range [][]string{
		{"doc", "external-ids", "11"},
		{"doc", "external-ids", "11", "--set", "a=1", "--clear"},
		{"doc", "external-ids", "0", "--clear"},
		{"doc", "external-ids", "abc", "--clear"},
		{"doc", "external-ids", "11", "--set", "novalue"},
		{"doc", "external-ids", "11", "--set", "a=1", "--set", "a=2"},
		{"doc", "external-ids", "11", "--from", numeric},
		{"doc", "external-ids", "11", "--from", array},
		{"doc", "external-ids", "11", "--from", filepath.Join(dir, "missing.json")},
	} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestDocExternalIDsServerRejects(t *testing.T) {
	f := newRouteFake(t, map[string]stubResponse{"PATCH " + extPath: {http.StatusNotFound, `{}`}})
	r := runRoutes(t, f, "doc", "external-ids", "11", "--clear", "--json")
	if e := jsonError(t, r.stderr); r.code != ExitError || !strings.Contains(e.Message, "projectDocumentId is not the project's document id") {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
}
