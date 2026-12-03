package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// Category is a project category. Key (cat_xxxxxxxx) is issued by the server and never changes.
// Use this Key for category_key in classification stage specs. A null server description becomes an empty string.
type Category struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Deleted     bool   `json:"deleted"`
}

const (
	opListCategories = "GET /projects/{id}/categories"
	opCreateCategory = "POST /projects/{id}/categories"
	opUpdateCategory = "PATCH /projects/{id}/categories/{categoryId}"
	opDeleteCategory = "DELETE /projects/{id}/categories/{categoryId}"
)

func categoryPath(projectID string, id int64) string {
	return projectPath(projectID, "/categories/"+strconv.FormatInt(id, 10))
}

// ListCategories returns project categories in id order. If includeDeleted is false, only live ones.
func (c *Client) ListCategories(ctx context.Context, projectID string, includeDeleted bool) ([]Category, error) {
	path := projectPath(projectID, "/categories")
	if includeDeleted {
		path += "?includeDeleted=true"
	}
	body, err := c.getOp(ctx, path, opListCategories)
	if err != nil {
		return nil, err
	}
	var out []Category
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse category list: %w", err)
	}
	return out, nil
}

// CreateCategory creates a category. Not retried. The server rejects with 400 if the same name already exists.
func (c *Client) CreateCategory(ctx context.Context, projectID, name, description string) (*Category, error) {
	payload := struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}{name, description}
	body, err := c.postJSON(ctx, projectPath(projectID, "/categories"), opCreateCategory, payload)
	if err != nil {
		return nil, err
	}
	var out Category
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("failed to parse category create response: %w", err)
	}
	if out.Key == "" {
		return nil, fmt.Errorf("invalid category create response (missing key)")
	}
	return &out, nil
}

// UpdateCategory changes the name or description. nil values are not sent. The key does not change.
func (c *Client) UpdateCategory(ctx context.Context, projectID string, id int64, name, description *string) error {
	payload := struct {
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty"`
	}{name, description}
	_, err := c.patchJSON(ctx, categoryPath(projectID, id), opUpdateCategory, payload)
	return err
}

// DeleteCategory deletes a category. The server rejects with 409 if documents or roles use it.
func (c *Client) DeleteCategory(ctx context.Context, projectID string, id int64) error {
	_, err := c.deleteJSON(ctx, categoryPath(projectID, id), opDeleteCategory)
	return err
}
