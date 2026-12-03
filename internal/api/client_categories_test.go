package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestListCategories(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":false},{"id":4,"key":"cat_ab12cd34","name":"영수증","description":"지출","deleted":true}]`)

	cats, err := c.ListCategories(context.Background(), "P1", true)
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	if got.method != http.MethodGet || got.path != "/api/v1/projects/P1/categories" || got.query != "includeDeleted=true" {
		t.Errorf("request mismatch: %s %s?%s", got.method, got.path, got.query)
	}
	want := []Category{{3, "cat_tq9pb3i1", "계약서", "", false}, {4, "cat_ab12cd34", "영수증", "지출", true}}
	if len(cats) != len(want) || cats[0] != want[0] || cats[1] != want[1] {
		t.Errorf("response parse mismatch: %+v", cats)
	}

	if _, err := c.ListCategories(context.Background(), "P1", false); err != nil || got.query != "" {
		t.Errorf("listing only live ones must send no query: %q %v", got.query, err)
	}
}

func TestCreateCategory(t *testing.T) {
	for _, tc := range []struct {
		description string
		want        map[string]any
	}{
		{"", map[string]any{"name": "계약서"}},
		{"계약 문서", map[string]any{"name": "계약서", "description": "계약 문서"}},
	} {
		var got capture
		c := jsonServer(t, &got, http.StatusCreated, `{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":false}`)
		cat, err := c.CreateCategory(context.Background(), "P1", "계약서", tc.description)
		if err != nil {
			t.Fatalf("CreateCategory: %v", err)
		}
		if got.method != http.MethodPost || got.path != "/api/v1/projects/P1/categories" {
			t.Errorf("request mismatch: %s %s", got.method, got.path)
		}
		var sent map[string]any
		_ = json.Unmarshal([]byte(got.body), &sent)
		if len(sent) != len(tc.want) || sent["name"] != tc.want["name"] || sent["description"] != tc.want["description"] {
			t.Errorf("body mismatch: %s", got.body)
		}
		if cat.ID != 3 || cat.Key != "cat_tq9pb3i1" {
			t.Errorf("response parse mismatch: %+v", cat)
		}
	}
}

func TestUpdateAndDeleteCategory(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusNoContent, ``)
	desc := ""
	if err := c.UpdateCategory(context.Background(), "P1", 3, nil, &desc); err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}
	if got.method != http.MethodPatch || got.path != "/api/v1/projects/P1/categories/3" || got.body != `{"description":""}` {
		t.Errorf("request mismatch: %s %s %s", got.method, got.path, got.body)
	}
	if err := c.DeleteCategory(context.Background(), "P1", 3); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	if got.method != http.MethodDelete || got.path != "/api/v1/projects/P1/categories/3" {
		t.Errorf("request mismatch: %s %s", got.method, got.path)
	}
}

func TestDeleteCategoryInUseExplains(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusConflict, `{"statusCode":409,"message":"in use"}`)
	err := c.DeleteCategory(context.Background(), "P1", 3)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusConflict || !strings.Contains(ae.Message, "used by documents") {
		t.Errorf("an in-use 409 must explain why: %v", err)
	}
}
