package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

type folderOut struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	ParentFolderID *int64 `json:"parent_folder_id"`
	CreatedAt      string `json:"created_at"`
}

func bindFolderList(fs *flag.FlagSet) func(context.Context, *call) error {
	parent := fs.Int64("parent", 0, "parent folder id (0 or omitted for the root level)")
	all := fs.Bool("all", false, "all folders in the project")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		parentSet := false
		fs.Visit(func(f *flag.Flag) { parentSet = parentSet || f.Name == "parent" })
		if *all && parentSet {
			return usageError("--all and --parent cannot be combined")
		}
		parentID, err := folderFlag("parent", *parent)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		var folders []api.Folder
		if *all {
			folders, err = cl.ListAllFolders(ctx, project)
		} else {
			folders, err = cl.ListFolders(ctx, project, parentID)
		}
		if err != nil {
			return err
		}
		if c.g.json {
			out := make([]folderOut, len(folders))
			for i, f := range folders {
				out[i] = folderOut(f)
			}
			return c.printJSON(struct {
				Folders []folderOut `json:"folders"`
			}{out})
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tNAME\tPARENT")
		for _, f := range folders {
			fmt.Fprintf(tw, "%d\t%s\t%s\n", f.ID, f.Name, folderCell(f.ParentFolderID))
		}
		return tw.Flush()
	}
}

// printFolder prints one folder: line for humans, the full folder with --json.
func (c *call) printFolder(f api.Folder, line string) error {
	if c.g.json {
		return c.printJSON(folderOut(f))
	}
	_, err := fmt.Fprintln(c.app.Stdout, line)
	return err
}

func bindFolderCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	parent := fs.Int64("parent", 0, "parent folder id (0 or omitted for root)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		name := strings.TrimSpace(c.args[0])
		if name == "" {
			return usageError("folder name is empty")
		}
		parentID, err := folderFlag("parent", *parent)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		f, err := cl.CreateFolder(ctx, project, name, parentID)
		if err != nil {
			return err
		}
		return c.printFolder(*f, fmt.Sprint(f.ID))
	}
}

func bindFolderCreatePath(fs *flag.FlagSet) func(context.Context, *call) error {
	parent := fs.Int64("parent", 0, "base parent folder id (0 or omitted for root)")
	return func(ctx context.Context, c *call) error {
		if len(c.args) == 0 || len(c.args) > ops.MaxFolderPaths {
			return usageError("give 1-%d folder paths (got %d)", ops.MaxFolderPaths, len(c.args))
		}
		segments := make([][]string, len(c.args))
		for i, p := range c.args {
			seg, err := ops.SplitFolderPath(p)
			if err != nil {
				return usageError("%v", err)
			}
			segments[i] = seg
		}
		parentID, err := folderFlag("parent", *parent)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		ids, err := cl.CreateFolderPaths(ctx, project, segments, parentID)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printJSON(struct {
				FolderIDsByPath map[string]int64 `json:"folder_ids_by_path"`
			}{ids})
		}
		return c.printFolderPaths(c.args, segments, ids)
	}
}

// printFolderPaths prints "<input path>\t<id>" in input order. The server decides the response map's key shape, so the
// normalized path is looked up without a leading `/`, with one, then as the raw input; if any is missing, the whole map is printed in key order.
func (c *call) printFolderPaths(inputs []string, segments [][]string, ids map[string]int64) error {
	lines := make([]string, 0, len(inputs))
	for i, in := range inputs {
		joined := strings.Join(segments[i], "/")
		id, ok := lookupPath(ids, joined, "/"+joined, in)
		if !ok {
			return c.printPathMap(ids)
		}
		lines = append(lines, fmt.Sprintf("%s\t%d", in, id))
	}
	_, err := fmt.Fprintln(c.app.Stdout, strings.Join(lines, "\n"))
	return err
}

func lookupPath(ids map[string]int64, keys ...string) (int64, bool) {
	for _, k := range keys {
		if id, ok := ids[k]; ok {
			return id, true
		}
	}
	return 0, false
}

func (c *call) printPathMap(ids map[string]int64) error {
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, err := fmt.Fprintf(c.app.Stdout, "%s\t%d\n", k, ids[k]); err != nil {
			return err
		}
	}
	return nil
}

func bindFolderMove(fs *flag.FlagSet) func(context.Context, *call) error {
	parent := fs.Int64("parent", 0, "new parent folder id (0 or omitted for root)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("folderId", c.args[0])
		if err != nil {
			return err
		}
		parentID, err := folderFlag("parent", *parent)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		f, err := cl.MoveFolder(ctx, project, id, parentID)
		if err != nil {
			return err
		}
		return c.printFolder(*f, fmt.Sprintf("%d\t%s", f.ID, rootOr(f.ParentFolderID)))
	}
}

func bindFolderDelete(fs *flag.FlagSet) func(context.Context, *call) error {
	recursive := fs.Bool("recursive", false, "also delete every subfolder and every document in them, like the web file screen")
	confirmSubfolders := fs.Int("confirm-subfolders", 0, "with --recursive: the subfolder count you confirmed. Nothing is deleted if it changed")
	confirmDocuments := fs.Int64("confirm-documents", 0, "with --recursive: the document count you confirmed. Nothing is deleted if it changed")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("folderId", c.args[0])
		if err != nil {
			return err
		}
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		confirming := set["confirm-subfolders"] || set["confirm-documents"]
		switch {
		case confirming && !*recursive:
			return usageError("--confirm-subfolders and --confirm-documents go only with --recursive")
		case confirming && !(set["confirm-subfolders"] && set["confirm-documents"]):
			return usageError("give both --confirm-subfolders and --confirm-documents, from the counts folder delete --recursive reported")
		case *confirmSubfolders < 0 || *confirmDocuments < 0:
			return usageError("--confirm-subfolders and --confirm-documents must be 0 or more")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		if !*recursive {
			if err := ops.DeleteEmptyFolder(ctx, cl, project, id); err != nil {
				return err
			}
			c.notice("deleted empty folder %d", id)
			return c.printFolderDeleted(id, ops.FolderContents{})
		}
		if !confirming {
			// Counting first is the point: the refusal tells the user what would be deleted,
			// and the confirm flags must repeat those counts.
			contents, err := ops.InspectFolder(ctx, cl, project, id)
			if err != nil {
				return err
			}
			return &Error{Code: "usage", Exit: ExitUsage, Details: contentsDetails(contents),
				Message: fmt.Sprintf("folder delete --recursive deletes folder %d with %s. %s. Once the user confirms, run again with %s",
					id, contents, removedDocumentsNote, recursiveConfirmFlags(contents))}
		}
		confirmed := ops.FolderContents{Subfolders: *confirmSubfolders, Documents: *confirmDocuments}
		contents, err := ops.DeleteFolderTree(ctx, cl, project, id, confirmed)
		if err != nil {
			return err
		}
		c.notice("Deleted folder %d with %s. %s", id, contents, removedDocumentsNote)
		return c.printFolderDeleted(id, contents)
	}
}

// recursiveConfirmFlags is the flag set that confirms deleting exactly these contents.
func recursiveConfirmFlags(fc ops.FolderContents) string {
	return fmt.Sprintf("--recursive --confirm-subfolders %d --confirm-documents %d", fc.Subfolders, fc.Documents)
}

// removedDocumentsNote says what deleting documents through a folder means. It matches doc delete.
const removedDocumentsNote = "Its documents leave the project's lists, runs, review and downloads; the original files stay on the server but the CLI cannot restore them. " +
	"Workflow runs already in progress are not stopped, so pause them first with aidf jobs pause if needed"

func (c *call) printFolderDeleted(id int64, contents ops.FolderContents) error {
	if c.g.json {
		return c.printJSON(struct {
			FolderID         int64 `json:"folder_id"`
			Deleted          bool  `json:"deleted"`
			DeletedFolders   int   `json:"deleted_folders"`
			DeletedDocuments int64 `json:"deleted_documents"`
		}{id, true, contents.Folders(), contents.Documents})
	}
	_, err := fmt.Fprintln(c.app.Stdout, id)
	return err
}

func contentsDetails(fc ops.FolderContents) *ErrorDetails {
	return &ErrorDetails{Subfolders: &fc.Subfolders, Documents: &fc.Documents}
}

// folderRefusalError turns a folder-delete precheck refusal into an error with a defined exit code.
func folderRefusalError(err error) *Error {
	switch {
	case errors.Is(err, ops.ErrFolderNotFound):
		return &Error{Code: "folder_not_found", Message: err.Error() + ". Check the id with aidf folder list --all", Exit: ExitUsage}
	case errors.Is(err, ops.ErrFolderNotEmpty):
		e := &Error{Code: "folder_not_empty", Exit: ExitConflict, Message: err.Error() +
			". Move its documents with aidf doc move, delete them with aidf doc delete --yes, " +
			"or delete the folder with everything in it with folder delete --recursive, which reports the counts to confirm first"}
		if fc, ok := ops.RefusedContents(err); ok {
			e.Details = contentsDetails(fc)
		}
		return e
	case errors.Is(err, ops.ErrFolderCountMismatch):
		e := &Error{Code: "confirm_count_mismatch", Exit: ExitUsage, Message: err.Error()}
		if fc, ok := ops.RefusedContents(err); ok {
			e.Details = contentsDetails(fc)
			e.Message += fmt.Sprintf(". Confirm the new counts with the user, then run again with %s", recursiveConfirmFlags(fc))
		}
		return e
	}
	return nil
}
