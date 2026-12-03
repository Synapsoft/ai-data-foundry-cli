package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// categoryFake stubs the category routes of project P1. Write requests are recorded as "METHOD path body".
type categoryFake struct {
	*httptest.Server
	mu     sync.Mutex
	list   string
	writes []string
}

func newCategoryFake(t *testing.T, list string) *categoryFake {
	t.Helper()
	f := &categoryFake{list: list}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/projects/P1/categories") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(f.list))
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.writes = append(f.writes, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(b)))
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":9,"key":"cat_new00001","name":"영수증","description":"지출 증빙","deleted":false}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *categoryFake) seenWrites() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.writes...)
}

const oneCategory = `[{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":false}]`

func runCategory(t *testing.T, f *categoryFake, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, "", append(args, "--base-url", f.URL, "--project", "P1")...)
}

func TestCategoryListTableAndJSON(t *testing.T) {
	f := newCategoryFake(t, oneCategory)
	r := runCategory(t, f, "category", "list")
	if r.code != ExitOK || !strings.Contains(r.stdout, "KEY") || !strings.Contains(r.stdout, "cat_tq9pb3i1") || !strings.Contains(r.stdout, "계약서") {
		t.Fatalf("table output: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runCategory(t, f, "category", "list", "--json")
	var got struct {
		Categories []categoryOut `json:"categories"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || len(got.Categories) != 1 {
		t.Fatalf("JSON output: %v %q", err, r.stdout)
	}
	if want := (categoryOut{3, "cat_tq9pb3i1", "계약서", "", false}); got.Categories[0] != want {
		t.Errorf("JSON item: %+v", got.Categories[0])
	}
}

func TestCategoryCreatePrintsKey(t *testing.T) {
	f := newCategoryFake(t, oneCategory)
	r := runCategory(t, f, "category", "create", "--name", "영수증", "--description", "지출 증빙")
	if r.code != ExitOK || r.stdout != "cat_new00001\n" {
		t.Fatalf("stdout should be the key on one line: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if w := f.seenWrites(); len(w) != 1 || w[0] != `POST /api/v1/projects/P1/categories {"name":"영수증","description":"지출 증빙"}` {
		t.Errorf("requests: %v", w)
	}

	r = runCategory(t, f, "category", "create", "--name", "영수증", "--json")
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got["key"] != "cat_new00001" || got["created"] != true || got["id"] != float64(9) {
		t.Errorf("JSON output: %v %q", err, r.stdout)
	}
}

func TestCategoryCreateDuplicateIsConflict(t *testing.T) {
	f := newCategoryFake(t, oneCategory)
	r := runCategory(t, f, "category", "create", "--name", "계약서", "--json")
	if r.code != ExitConflict {
		t.Fatalf("duplicate should exit 6: exit=%d stderr=%q", r.code, r.stderr)
	}
	var got struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.stderr), &got); err != nil || got.Error.Code != "category_exists" || got.Error.Details == nil || got.Error.Details.ExistingKey != "cat_tq9pb3i1" {
		t.Fatalf("JSON error should carry the existing key: %v %q", err, r.stderr)
	}
	if len(f.seenWrites()) != 0 {
		t.Errorf("duplicate should not create: %v", f.seenWrites())
	}
	if r := runCategory(t, f, "category", "create", "--name", "계약서"); !strings.Contains(r.stderr, "cat_tq9pb3i1") {
		t.Errorf("human message should also carry the existing key: %q", r.stderr)
	}
}

func TestCategoryUpdateAndDeleteByKey(t *testing.T) {
	f := newCategoryFake(t, oneCategory)
	r := runCategory(t, f, "category", "update", "cat_tq9pb3i1", "--description", "")
	if r.code != ExitOK || r.stdout != "cat_tq9pb3i1\n" {
		t.Fatalf("update: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runCategory(t, f, "category", "delete", "cat_tq9pb3i1")
	if r.code != ExitOK || r.stdout != "cat_tq9pb3i1\n" {
		t.Fatalf("delete: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	want := []string{
		`PATCH /api/v1/projects/P1/categories/3 {"description":""}`,
		`DELETE /api/v1/projects/P1/categories/3`,
	}
	if w := f.seenWrites(); strings.Join(w, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s", strings.Join(w, "\n"))
	}
}

func TestCategoryInputErrors(t *testing.T) {
	f := newCategoryFake(t, oneCategory)
	cases := []struct {
		args []string
		code string
	}{
		{[]string{"category", "delete", "cat_missing0", "--json"}, "category_not_found"},
		{[]string{"category", "update", "cat_tq9pb3i1", "--json"}, "usage"},
		{[]string{"category", "create", "--json"}, "usage"},
	}
	for _, tc := range cases {
		r := runCategory(t, f, tc.args...)
		var got struct {
			Error Error `json:"error"`
		}
		_ = json.Unmarshal([]byte(r.stderr), &got)
		if r.code != ExitUsage || got.Error.Code != tc.code {
			t.Errorf("%v: exit=%d code=%q stderr=%q", tc.args, r.code, got.Error.Code, r.stderr)
		}
	}
	if w := f.seenWrites(); len(w) != 0 {
		t.Errorf("invalid input should not write: %v", w)
	}
}
