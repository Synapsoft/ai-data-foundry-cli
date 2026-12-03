package tools

import (
	"context"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ListCategoriesInput is the list_categories tool input.
type ListCategoriesInput struct {
	ProjectID      string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"When true, deleted categories are included too"`
}

// ListCategoriesOutput is the list_categories result.
type ListCategoriesOutput struct {
	Common
	Categories []api.Category `json:"categories" jsonschema:"Ordered by id. Use key as category_key in a classify stage"`
}

func listCategoriesHandler(client *api.Client, cfg *config.Config) opsHandler[ListCategoriesInput, ListCategoriesOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListCategoriesInput) (*mcp.CallToolResult, ListCategoriesOutput, error) {
		oc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ListCategoriesOutput{}, err
		}
		cats, err := client.ListCategories(ctx, oc.projectID, in.IncludeDeleted)
		if err != nil {
			return nil, ListCategoriesOutput{}, err
		}
		if cats == nil {
			cats = []api.Category{}
		}
		return nil, ListCategoriesOutput{Categories: cats}, nil
	}
}

// CreateCategoryInput is the create_category tool input.
type CreateCategoryInput struct {
	ProjectID   string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Name        string `json:"name" jsonschema:"Category name. Must be unique within the project"`
	Description string `json:"description,omitempty" jsonschema:"Category description. The classification model uses it as a hint"`
}

// CreateCategoryOutput is the create_category result. created is always true on success.
type CreateCategoryOutput struct {
	Common
	api.Category
	Created bool `json:"created"`
}

func createCategoryHandler(client *api.Client, cfg *config.Config) opsHandler[CreateCategoryInput, CreateCategoryOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CreateCategoryInput) (*mcp.CallToolResult, CreateCategoryOutput, error) {
		oc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, CreateCategoryOutput{}, err
		}
		cat, err := ops.CreateCategory(ctx, client, oc.projectID, in.Name, in.Description)
		if err != nil {
			return nil, CreateCategoryOutput{}, err
		}
		return nil, CreateCategoryOutput{Category: *cat, Created: true}, nil
	}
}

func registerCategoryTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_categories",
		Description: "Returns the project categories (id, key, name, description, deleted). A classify stage's category_key accepts only a server-issued key (cat_xxxxxxxx), and later stages take the category_{key}_result output. Check keys with this list before writing a classify spec, and create missing categories with create_category first. Categories that exist only in the spec are removed when the workflow engine re-aligns nodes to the project categories.",
	}, withUpdateNotice(listCategoriesHandler(client, cfg), notice,
		func(o *ListCategoriesOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_category",
		Description: "Creates a project category and returns the server-issued key. Create the categories a classify stage needs with this before writing the spec, then use the returned key as category_key and in later stages' category_{key}_result. If the same name already exists, nothing is created and an error carrying the existing key is returned; use that key. The API key user needs the flow.edit_run permission.",
	}, withUpdateNotice(createCategoryHandler(client, cfg), notice,
		func(o *CreateCategoryOutput, n string) { o.UpdateNotice = n }))
}
