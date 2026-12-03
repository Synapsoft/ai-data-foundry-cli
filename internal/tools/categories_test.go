package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

const categoriesPath = "/api/v1/projects/Abc123/categories"

func TestListCategoriesTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", categoriesPath): {body: `[{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":true}]`},
	})
	_, out, err := listCategoriesHandler(client, cfg)(context.Background(), nil, ListCategoriesInput{IncludeDeleted: true})
	if err != nil {
		t.Fatalf("list_categories: %v", err)
	}
	if len(out.Categories) != 1 || out.Categories[0] != (api.Category{ID: 3, Key: "cat_tq9pb3i1", Name: "계약서", Deleted: true}) {
		t.Fatalf("list mismatch: %+v", out.Categories)
	}
	if c := f.seen(route("GET", categoriesPath)); c == nil || c.query != "includeDeleted=true" {
		t.Errorf("include_deleted must be sent as a query: %+v", c)
	}
}

func TestCreateCategoryTool(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", categoriesPath):  {body: `[]`},
		route("POST", categoriesPath): {status: 201, body: `{"id":9,"key":"cat_new00001","name":"영수증","description":"지출","deleted":false}`},
	})
	_, out, err := createCategoryHandler(client, cfg)(context.Background(), nil, CreateCategoryInput{Name: "영수증", Description: "지출"})
	if err != nil {
		t.Fatalf("create_category: %v", err)
	}
	if out.Key != "cat_new00001" || out.ID != 9 || !out.Created {
		t.Fatalf("result mismatch: %+v", out)
	}
	if c := f.seen(route("POST", categoriesPath)); c == nil || c.body != `{"name":"영수증","description":"지출"}` {
		t.Errorf("request body: %+v", c)
	}
}

func TestCreateCategoryToolDuplicateNamesExistingKey(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("GET", categoriesPath):  {body: `[{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":false}]`},
		route("POST", categoriesPath): {status: 201, body: `{}`},
	})
	_, _, err := createCategoryHandler(client, cfg)(context.Background(), nil, CreateCategoryInput{Name: "계약서"})
	if err == nil || !strings.Contains(err.Error(), "cat_tq9pb3i1") {
		t.Fatalf("must report the existing key: %v", err)
	}
	if f.seen(route("POST", categoriesPath)) != nil {
		t.Errorf("must not create on duplicate")
	}
}
