package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ontoBase = "/api/v1/projects/P1/user-ontologies"
	ontoID   = "8d2e0c1e-1111-4222-8333-944455556666"
)

func ontologyFake(t *testing.T) *routeFake {
	return newRouteFake(t, map[string]stubResponse{
		"POST " + ontoBase:                                      {http.StatusCreated, `{"uuid":"` + ontoID + `","reused":true,"contentHash":"h","schemaItemCount":4,"alignment":{"inserted":1,"revived":0,"skipped":0}}`},
		"GET " + ontoBase:                                       {0, `[{"uuid":"` + ontoID + `","name":"공고","contentHash":"h","sourceDocumentId":null,"createdBy":"u","createdAt":"2026-11-19T01:00:00.000Z","itemCount":4}]`},
		"GET " + ontoBase + "/confirmed":                        {0, `{"entries":[{"kind":"node","itemKey":"Notice","payload":null}],"overlay":{},"contentHash":"h","schemaItemCount":1,"alignmentCount":3}`},
		"GET " + ontoBase + "/" + ontoID:                        {0, `{"uuid":"` + ontoID + `","name":"공고","overlay":{"name":"공고"},"items":[{"id":11,"kind":"node","itemKey":"Notice","payload":null,"status":"pending","decidedBy":null,"decidedAt":null}]}`},
		"POST " + ontoBase + "/" + ontoID + "/items/11/approve": {0, `{"itemIds":[11],"status":"confirmed","note":"n"}`},
		"POST " + ontoBase + "/" + ontoID + "/items/reject":     {0, `{"itemIds":[11,12],"status":"rejected","note":"n"}`},
	})
}

func TestOntologyCreate(t *testing.T) {
	f := ontologyFake(t)
	file := filepath.Join(t.TempDir(), "o.json")
	if err := os.WriteFile(file, []byte(`{"name":"공고","nodes":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runRoutes(t, f, "ontology", "create", file, "--name", "초안")
	if r.code != ExitOK || r.stdout != ontoID+"\n" || !strings.Contains(r.stderr, "nothing new created") || !strings.Contains(r.stderr, "must be promoted") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if s := f.seen(); len(s) != 1 || s[0] != `POST `+ontoBase+`?name=%EC%B4%88%EC%95%88 {"name":"공고","nodes":[]}` {
		t.Errorf("requests: %v", s)
	}
}

func TestOntologyCreateRejectsNonObject(t *testing.T) {
	f := ontologyFake(t)
	dir := t.TempDir()
	for _, body := range []string{`[1]`, `not json`, ``, `{"a":`} {
		file := filepath.Join(dir, "o.json")
		_ = os.WriteFile(file, []byte(body), 0o644)
		r := runRoutes(t, f, "--json", "ontology", "create", file)
		if e := jsonError(t, r.stderr); r.code != ExitUsage || e.Code != "usage" {
			t.Errorf("%q: exit=%d stderr=%q", body, r.code, r.stderr)
		}
	}
	for _, args := range [][]string{
		{"ontology", "get", "O1"},
		{"ontology", "approve", ontoID},
		{"ontology", "approve", ontoID, "x"},
		{"ontology", "create", filepath.Join(dir, "missing.json")},
	} {
		if r := runRoutes(t, f, append([]string{"--json"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if s := f.seen(); len(s) != 0 {
		t.Errorf("invalid input should not send a request: %v", s)
	}
}

func TestOntologyReadsAndDecisions(t *testing.T) {
	f := ontologyFake(t)
	r := runRoutes(t, f, "ontology", "list")
	if r.code != ExitOK || !strings.Contains(r.stdout, "ITEMS") || !strings.Contains(r.stdout, "공고") {
		t.Errorf("list: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "ontology", "get", ontoID)
	if r.code != ExitOK || !strings.Contains(r.stdout, "ITEM_KEY") || !strings.Contains(r.stdout, "11       node") {
		t.Errorf("get: %d %q", r.code, r.stdout)
	}
	r = runRoutes(t, f, "ontology", "get", ontoID, "--json")
	if !strings.Contains(r.stdout, `"overlay":{"name":"공고"}`) {
		t.Errorf("get --json should include the full definition: %q", r.stdout)
	}
	r = runRoutes(t, f, "ontology", "confirmed")
	if r.code != ExitOK || !strings.Contains(r.stdout, "Notice") || !strings.Contains(r.stderr, "3 confirmed alignment rules") {
		t.Errorf("confirmed: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ontology", "approve", ontoID, "11")
	if r.code != ExitOK || r.stdout != "11\tconfirmed\n" || !strings.Contains(r.stderr, "rerun to update") {
		t.Errorf("approve: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "ontology", "reject", ontoID, "11", "12")
	if r.code != ExitOK || r.stdout != "11\trejected\n12\trejected\n" {
		t.Errorf("reject: %d %q", r.code, r.stdout)
	}
	if s := f.seen(); s[len(s)-1] != `POST `+ontoBase+`/`+ontoID+`/items/reject {"itemIds":[11,12]}` {
		t.Errorf("several items should use the bulk path: %v", s[len(s)-1])
	}
}
