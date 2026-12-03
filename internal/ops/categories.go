package ops

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// ErrCategoryNotFound means the project has no live category with that key.
var ErrCategoryNotFound = errors.New("category not found")

// CategoryExistsError means a live category with the same name already exists, so none was created.
// The server's duplicate 400 body has no existing key, so it carries the category found in the list.
type CategoryExistsError struct {
	Category api.Category
}

func (e *CategoryExistsError) Error() string {
	return fmt.Sprintf("a category with the same name already exists, so none was created: %s (key %s). Use this key instead of creating a new one", e.Category.Name, e.Category.Key)
}

// CreateCategory creates a category only if the name is not taken.
// It first looks for the same name in the list; if the POST returns 400 because it was created elsewhere meanwhile, it checks the list again.
// A 400 can have causes other than a duplicate name, so the decision is based on the rechecked list, not the server message.
func CreateCategory(ctx context.Context, client *api.Client, projectID, name, description string) (*api.Category, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("category name is empty")
	}
	if existing, err := liveCategoryNamed(ctx, client, projectID, name); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, &CategoryExistsError{Category: *existing}
	}
	created, err := client.CreateCategory(ctx, projectID, name, description)
	if err == nil {
		return created, nil
	}
	if api.IsBadRequest(err) {
		if existing, lerr := liveCategoryNamed(ctx, client, projectID, name); lerr == nil && existing != nil {
			return nil, &CategoryExistsError{Category: *existing}
		}
	}
	return nil, err
}

func liveCategoryNamed(ctx context.Context, client *api.Client, projectID, name string) (*api.Category, error) {
	cats, err := client.ListCategories(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		if cats[i].Name == name {
			return &cats[i], nil
		}
	}
	return nil, nil
}

// FindCategoryByKey finds a live category by key. The update and delete routes take a numeric id,
// but the value users know is the key. If missing, the error wraps ErrCategoryNotFound.
func FindCategoryByKey(ctx context.Context, client *api.Client, projectID, key string) (*api.Category, error) {
	cats, err := client.ListCategories(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		if cats[i].Key == key {
			return &cats[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrCategoryNotFound, key)
}
