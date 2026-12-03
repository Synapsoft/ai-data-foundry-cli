package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

type categoryOut struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Deleted     bool   `json:"deleted"`
}

func bindCategoryList(fs *flag.FlagSet) func(context.Context, *call) error {
	includeDeleted := fs.Bool("include-deleted", false, "include deleted categories")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		cats, err := cl.ListCategories(ctx, project, *includeDeleted)
		if err != nil {
			return err
		}
		if c.g.json {
			out := make([]categoryOut, len(cats))
			for i, cat := range cats {
				out[i] = categoryOut(cat)
			}
			return c.printJSON(struct {
				Categories []categoryOut `json:"categories"`
			}{out})
		}
		tw := tabwriter.NewWriter(c.app.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "KEY\tNAME\tDESCRIPTION\tDELETED")
		for _, cat := range cats {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%t\n", cat.Key, cat.Name, oneLine(cat.Description), cat.Deleted)
		}
		return tw.Flush()
	}
}

// bindCategoryCreate creates a category. If the name already exists, nothing is created and the existing key is reported with exit code 6.
func bindCategoryCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "category name (required)")
	description := fs.String("description", "", "category description")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" {
			return usageError("--name is required")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		cat, err := ops.CreateCategory(ctx, cl, project, *name, strings.TrimSpace(*description))
		if err != nil {
			return err
		}
		c.notice("created category %s (%s); use this key as category_key in the classification stage", cat.Key, cat.Name)
		if c.g.json {
			return c.printJSON(struct {
				categoryOut
				Created bool `json:"created"`
			}{categoryOut(*cat), true})
		}
		_, err = fmt.Fprintln(c.app.Stdout, cat.Key)
		return err
	}
}

// bindCategoryUpdate changes the name or description. Only given flags are sent, so --description "" clears the description.
func bindCategoryUpdate(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "new name")
	description := fs.String("description", "", "new description (empty clears it)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		var newName, newDesc *string
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "name":
				v := strings.TrimSpace(*name)
				newName = &v
			case "description":
				v := strings.TrimSpace(*description)
				newDesc = &v
			}
		})
		if newName == nil && newDesc == nil {
			return usageError("give at least one of --name or --description")
		}
		if newName != nil && *newName == "" {
			return usageError("--name is empty")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		cat, err := ops.FindCategoryByKey(ctx, cl, project, c.args[0])
		if err != nil {
			return err
		}
		if err := cl.UpdateCategory(ctx, project, cat.ID, newName, newDesc); err != nil {
			return err
		}
		if newName != nil {
			cat.Name = *newName
		}
		if newDesc != nil {
			cat.Description = *newDesc
		}
		c.notice("updated category %s", cat.Key)
		return c.printCategoryKey(*cat)
	}
}

func runCategoryDelete(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	cat, err := ops.FindCategoryByKey(ctx, cl, project, c.args[0])
	if err != nil {
		return err
	}
	if err := cl.DeleteCategory(ctx, project, cat.ID); err != nil {
		return err
	}
	cat.Deleted = true
	c.notice("deleted category %s (%s)", cat.Key, cat.Name)
	return c.printCategoryKey(*cat)
}

// printCategoryKey prints an update/delete result: the key on one line, or the resulting category with --json.
func (c *call) printCategoryKey(cat api.Category) error {
	if c.g.json {
		return c.printJSON(categoryOut(cat))
	}
	_, err := fmt.Fprintln(c.app.Stdout, cat.Key)
	return err
}
