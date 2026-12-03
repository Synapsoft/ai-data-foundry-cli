package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestListProjects(t *testing.T) {
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"Abc123Xyz0","name":"계약서 파싱"},{"id":"Def456","name":"리포트"}]`))
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key", 5*time.Second, false)
	projects, err := c.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects error: %v", err)
	}
	if got := len(projects); got != 2 {
		t.Fatalf("project count: want 2, got %d", got)
	}
	if projects[0].ID != "Abc123Xyz0" || projects[0].Name != "계약서 파싱" {
		t.Errorf("first project parse mismatch: %+v", projects[0])
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("Authorization header mismatch: %q", gotAuth)
	}
	if gotPath != "/api/v1/projects/summary" {
		t.Errorf("request path mismatch: %q", gotPath)
	}
}

// Current AIDF returns the publicId key (measured locally). Reading id would give an empty value and auto-select would pick "".
func TestListProjectsPublicIDShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"publicId":"XUsq8q9HhM","name":"샘플 기관"},{"publicId":"Def456","name":"리포트"}]`))
	}))
	defer srv.Close()

	projects, err := New(srv.URL, "k", 5*time.Second, false).ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects error: %v", err)
	}
	want := []Project{{ID: "XUsq8q9HhM", Name: "샘플 기관"}, {ID: "Def456", Name: "리포트"}}
	if !reflect.DeepEqual(projects, want) {
		t.Errorf("publicId must be moved to ID:\n got  %+v\n want %+v", projects, want)
	}
}

func TestListProjectsItemWithoutIDIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"name":"이름만"}]`))
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "k", 5*time.Second, false).ListProjects(context.Background()); err == nil {
		t.Fatal("an item without id must be an error")
	}
}

func TestListProjectsUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := New(srv.URL, "bad", 5*time.Second, false)
	if _, err := c.ListProjects(context.Background()); err == nil {
		t.Fatal("expected an error for a 401 response, got nil")
	}
}
