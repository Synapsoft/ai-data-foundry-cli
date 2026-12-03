package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// opsHandler is the common signature of operational tool handlers (SDK ToolHandlerFor).
type opsHandler[In, Out any] func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)

// ── list_folders ──────────────────────────────────────────────────────────────

// ListFoldersInput is the list_folders tool input.
type ListFoldersInput struct {
	ProjectID      string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	ParentFolderID int64  `json:"parent_folder_id,omitempty" jsonschema:"Parent folder id. Omitted or 0 means the root level"`
	All            bool   `json:"all,omitempty" jsonschema:"When true, lists every folder in the project at once (parent_folder_id is ignored)"`
}

// ListFoldersOutput is the list_folders result. folders is capped at 100.
type ListFoldersOutput struct {
	Common
	Folders   []api.Folder `json:"folders"`
	Count     int          `json:"count" jsonschema:"Total number of matching folders (the full count even when folders is cut)"`
	Truncated bool         `json:"truncated,omitempty" jsonschema:"true if folders was cut to 100. Names missing from the list may still exist, so do not conclude a folder does not exist"`
	Message   string       `json:"message,omitempty" jsonschema:"How to keep browsing a cut list (only when truncated)"`
}

// truncatedFoldersHint is the hint given to the caller when the list is cut.
// ⚠️ AIDF folder routes have no offset, cursor or name filter (GET /folders takes only parentFolderId,
// GET /folders/all takes nothing). So the tool surface has no way to fetch "after the first 100", and
// mistaking a cut list for the whole list, combined with create_folder/create_folder_path never reusing a folder
// with the same name, quickly creates duplicate folder trees. It points to the only narrowing option, parent_folder_id.
const truncatedFoldersHint = "The list was cut at 100. Do not conclude a folder does not exist; narrow with parent_folder_id and list again."

func listFoldersHandler(client *api.Client, cfg *config.Config) opsHandler[ListFoldersInput, ListFoldersOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListFoldersInput) (*mcp.CallToolResult, ListFoldersOutput, error) {
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ListFoldersOutput{}, err
		}
		var folders []api.Folder
		if in.All {
			folders, err = client.ListAllFolders(ctx, pc.projectID)
		} else {
			var parent *int64
			if parent, err = ops.OptionalFolderID("parent_folder_id", in.ParentFolderID); err == nil {
				folders, err = client.ListFolders(ctx, pc.projectID, parent)
			}
		}
		if err != nil {
			return nil, ListFoldersOutput{}, err
		}
		items, total, truncated := capItems(folders)
		out := ListFoldersOutput{Folders: items, Count: total, Truncated: truncated}
		if truncated {
			out.Message = truncatedFoldersHint
		}
		return nil, out, nil
	}
}

// ── create_folder ─────────────────────────────────────────────────────────────

// CreateFolderInput is the create_folder tool input.
type CreateFolderInput struct {
	ProjectID      string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Name           string `json:"name" jsonschema:"Name of the folder to create"`
	ParentFolderID int64  `json:"parent_folder_id,omitempty" jsonschema:"Parent folder id. Omitted or 0 creates it at the root"`
}

// CreateFolderOutput is the create_folder result.
type CreateFolderOutput struct {
	Common
	Folder api.Folder `json:"folder"`
}

func createFolderHandler(client *api.Client, cfg *config.Config) opsHandler[CreateFolderInput, CreateFolderOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CreateFolderInput) (*mcp.CallToolResult, CreateFolderOutput, error) {
		if in.Name == "" {
			return nil, CreateFolderOutput{}, fmt.Errorf("name is required")
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, CreateFolderOutput{}, err
		}
		parent, err := ops.OptionalFolderID("parent_folder_id", in.ParentFolderID)
		if err != nil {
			return nil, CreateFolderOutput{}, err
		}
		folder, err := client.CreateFolder(ctx, pc.projectID, in.Name, parent)
		if err != nil {
			return nil, CreateFolderOutput{}, err
		}
		return nil, CreateFolderOutput{Folder: *folder}, nil
	}
}

// ── create_folder_path ────────────────────────────────────────────────────────

// CreateFolderPathInput is the create_folder_path tool input.
type CreateFolderPathInput struct {
	ProjectID      string   `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Paths          []string `json:"paths" jsonschema:"Folder paths to create, e.g. [\"/Ordinances/History/Annexes\"]. Up to 100 per call, up to 20 levels deep"`
	ParentFolderID int64    `json:"parent_folder_id,omitempty" jsonschema:"Base parent folder id. Omitted or 0 means relative to the root"`
}

// CreateFolderPathOutput is the create_folder_path result.
type CreateFolderPathOutput struct {
	Common
	FolderIDsByPath map[string]int64 `json:"folder_ids_by_path" jsonschema:"Path string → created folder_id"`
	Count           int              `json:"count"`
}

func createFolderPathHandler(client *api.Client, cfg *config.Config) opsHandler[CreateFolderPathInput, CreateFolderPathOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CreateFolderPathInput) (*mcp.CallToolResult, CreateFolderPathOutput, error) {
		if len(in.Paths) == 0 {
			return nil, CreateFolderPathOutput{}, fmt.Errorf("paths is required")
		}
		if len(in.Paths) > ops.MaxFolderPaths {
			return nil, CreateFolderPathOutput{}, fmt.Errorf("at most %d paths can be created per call: got %d", ops.MaxFolderPaths, len(in.Paths))
		}
		segments := make([][]string, 0, len(in.Paths))
		for _, p := range in.Paths {
			seg, err := ops.SplitFolderPath(p)
			if err != nil {
				return nil, CreateFolderPathOutput{}, err
			}
			segments = append(segments, seg)
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, CreateFolderPathOutput{}, err
		}
		parent, err := ops.OptionalFolderID("parent_folder_id", in.ParentFolderID)
		if err != nil {
			return nil, CreateFolderPathOutput{}, err
		}
		ids, err := client.CreateFolderPaths(ctx, pc.projectID, segments, parent)
		if err != nil {
			return nil, CreateFolderPathOutput{}, err
		}
		return nil, CreateFolderPathOutput{FolderIDsByPath: ids, Count: len(ids)}, nil
	}
}

// ── move_folder ───────────────────────────────────────────────────────────────

// MoveFolderInput is the move_folder tool input.
type MoveFolderInput struct {
	ProjectID      string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	FolderID       int64  `json:"folder_id" jsonschema:"Id of the folder to move"`
	ParentFolderID int64  `json:"parent_folder_id,omitempty" jsonschema:"New parent folder id. Omitted or 0 moves it to the root"`
}

// MoveFolderOutput is the move_folder result.
type MoveFolderOutput struct {
	Common
	Folder api.Folder `json:"folder"`
}

func moveFolderHandler(client *api.Client, cfg *config.Config) opsHandler[MoveFolderInput, MoveFolderOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in MoveFolderInput) (*mcp.CallToolResult, MoveFolderOutput, error) {
		if err := ops.RequirePositiveID("folder_id", in.FolderID); err != nil {
			return nil, MoveFolderOutput{}, err
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, MoveFolderOutput{}, err
		}
		parent, err := ops.OptionalFolderID("parent_folder_id", in.ParentFolderID)
		if err != nil {
			return nil, MoveFolderOutput{}, err
		}
		folder, err := client.MoveFolder(ctx, pc.projectID, in.FolderID, parent)
		if err != nil {
			return nil, MoveFolderOutput{}, err
		}
		return nil, MoveFolderOutput{Folder: *folder}, nil
	}
}

// ── delete_folder ─────────────────────────────────────────────────────────────

// DeleteFolderInput is the delete_folder tool input.
type DeleteFolderInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	FolderID  int64  `json:"folder_id" jsonschema:"ID of the folder to delete. Without recursive, only an empty folder is deleted"`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"true also deletes every subfolder and every document in them, like the web file screen. Without confirm_subfolders and confirm_documents it only reports the counts"`
	// Pointers tell an omitted count from a confirmed 0.
	ConfirmSubfolders *int   `json:"confirm_subfolders,omitempty" jsonschema:"with recursive: the subfolder count the user confirmed, copied from the report. Nothing is deleted if it changed"`
	ConfirmDocuments  *int64 `json:"confirm_documents,omitempty" jsonschema:"with recursive: the document count the user confirmed, copied from the report. Nothing is deleted if it changed"`
}

// DeleteFolderOutput is the delete_folder result.
type DeleteFolderOutput struct {
	Common
	FolderID         int64  `json:"folder_id"`
	Deleted          bool   `json:"deleted"`
	DeletedFolders   int    `json:"deleted_folders" jsonschema:"the folder plus its subfolders, counted just before deleting"`
	DeletedDocuments int64  `json:"deleted_documents" jsonschema:"documents removed from the project with the folders, counted just before deleting"`
	Message          string `json:"message"`
}

// deleteToolNote says what deleting documents through a folder means for the caller.
const deleteToolNote = "The documents leave the project's lists, runs, review and downloads; the original files stay on the server but cannot be restored through aidf. " +
	"Workflow runs already in progress are not stopped (stop them first with stop_all or the aidf jobs pause CLI command if needed)."

// confirmArgs is the delete_folder input that confirms deleting exactly these contents.
func confirmArgs(fc ops.FolderContents) string {
	return fmt.Sprintf("recursive=true, confirm_subfolders=%d, confirm_documents=%d", fc.Subfolders, fc.Documents)
}

// deleteFolderHandler deletes only an empty folder, and with recursive plus confirmed counts it also deletes the subfolders
// and documents (see ops). With recursive alone it counts them, returns the counts as an error and deletes nothing, like the
// CLI's --recursive without --confirm-*.
func deleteFolderHandler(client *api.Client, cfg *config.Config) opsHandler[DeleteFolderInput, DeleteFolderOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in DeleteFolderInput) (*mcp.CallToolResult, DeleteFolderOutput, error) {
		if err := ops.RequirePositiveID("folder_id", in.FolderID); err != nil {
			return nil, DeleteFolderOutput{}, err
		}
		confirming := in.ConfirmSubfolders != nil || in.ConfirmDocuments != nil
		switch {
		case confirming && !in.Recursive:
			return nil, DeleteFolderOutput{}, fmt.Errorf("confirm_subfolders and confirm_documents go only with recursive=true")
		case confirming && (in.ConfirmSubfolders == nil || in.ConfirmDocuments == nil):
			return nil, DeleteFolderOutput{}, fmt.Errorf("give both confirm_subfolders and confirm_documents, copied from the counts a recursive call reported")
		case confirming && (*in.ConfirmSubfolders < 0 || *in.ConfirmDocuments < 0):
			return nil, DeleteFolderOutput{}, fmt.Errorf("confirm_subfolders and confirm_documents must be 0 or more")
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, DeleteFolderOutput{}, err
		}
		if !in.Recursive {
			if err := ops.DeleteEmptyFolder(ctx, client, pc.projectID, in.FolderID); err != nil {
				if errors.Is(err, ops.ErrFolderNotEmpty) {
					return nil, DeleteFolderOutput{}, fmt.Errorf("%w. Move its documents with move_document, "+
						"or call again with recursive=true to get the counts to confirm with the user", err)
				}
				return nil, DeleteFolderOutput{}, err
			}
			return nil, DeleteFolderOutput{
				FolderID:       in.FolderID,
				Deleted:        true,
				DeletedFolders: ops.FolderContents{}.Folders(),
				Message:        fmt.Sprintf("Deleted empty folder %d.", in.FolderID),
			}, nil
		}
		if !confirming {
			contents, err := ops.InspectFolder(ctx, client, pc.projectID, in.FolderID)
			if err != nil {
				return nil, DeleteFolderOutput{}, err
			}
			return nil, DeleteFolderOutput{}, fmt.Errorf("nothing was deleted: recursive delete of folder %d would delete %s. %s "+
				"Show these counts to the user and, only after they agree, call again with %s",
				in.FolderID, contents, deleteToolNote, confirmArgs(contents))
		}
		confirmed := ops.FolderContents{Subfolders: *in.ConfirmSubfolders, Documents: *in.ConfirmDocuments}
		contents, err := ops.DeleteFolderTree(ctx, client, pc.projectID, in.FolderID, confirmed)
		if err != nil {
			if fc, ok := ops.RefusedContents(err); ok && errors.Is(err, ops.ErrFolderCountMismatch) {
				return nil, DeleteFolderOutput{}, fmt.Errorf("%w. Show the new counts to the user and, only after they agree, call again with %s",
					err, confirmArgs(fc))
			}
			return nil, DeleteFolderOutput{}, err
		}
		return nil, DeleteFolderOutput{
			FolderID:         in.FolderID,
			Deleted:          true,
			DeletedFolders:   contents.Folders(),
			DeletedDocuments: contents.Documents,
			Message:          fmt.Sprintf("Deleted folder %d with %s. %s", in.FolderID, contents, deleteToolNote),
		}, nil
	}
}

// ── move_document ─────────────────────────────────────────────────────────────

// MoveDocumentInput is the move_document tool input.
type MoveDocumentInput struct {
	ProjectID         string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	ProjectDocumentID int64  `json:"project_document_id" jsonschema:"project_documents.id of the document to move (the id in the document list). Not the documentId from the upload response"`
	FolderID          int64  `json:"folder_id,omitempty" jsonschema:"Target folder id. Omitted or 0 moves it to the root"`
}

// MoveDocumentOutput is the move_document result.
type MoveDocumentOutput struct {
	Common
	ProjectDocumentID int64  `json:"project_document_id"`
	FolderID          *int64 `json:"folder_id" jsonschema:"Folder id after the move (null means root)"`
}

func moveDocumentHandler(client *api.Client, cfg *config.Config) opsHandler[MoveDocumentInput, MoveDocumentOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in MoveDocumentInput) (*mcp.CallToolResult, MoveDocumentOutput, error) {
		if err := ops.RequirePositiveID("project_document_id", in.ProjectDocumentID); err != nil {
			return nil, MoveDocumentOutput{}, err
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, MoveDocumentOutput{}, err
		}
		folder, err := ops.OptionalFolderID("folder_id", in.FolderID)
		if err != nil {
			return nil, MoveDocumentOutput{}, err
		}
		res, err := client.MoveDocument(ctx, pc.projectID, in.ProjectDocumentID, folder)
		if err != nil {
			return nil, MoveDocumentOutput{}, err
		}
		return nil, MoveDocumentOutput{ProjectDocumentID: res.ID, FolderID: res.FolderID}, nil
	}
}

// ── set_document_category ─────────────────────────────────────────────────────

// SetDocumentCategoryInput is the set_document_category tool input.
type SetDocumentCategoryInput struct {
	ProjectID         string `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	ProjectDocumentID int64  `json:"project_document_id" jsonschema:"project_documents.id of the target document (the id in the document list)"`
	CategoryKey       string `json:"category_key,omitempty" jsonschema:"Category key to assign. Omitted or empty removes the category (uncategorized)"`
}

// SetDocumentCategoryOutput is the set_document_category result.
type SetDocumentCategoryOutput struct {
	Common
	ProjectDocumentID int64   `json:"project_document_id"`
	CategoryKey       *string `json:"category_key" jsonschema:"Category key after the change (null means uncategorized)"`
	CategoryName      *string `json:"category_name"`
}

func setDocumentCategoryHandler(client *api.Client, cfg *config.Config) opsHandler[SetDocumentCategoryInput, SetDocumentCategoryOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in SetDocumentCategoryInput) (*mcp.CallToolResult, SetDocumentCategoryOutput, error) {
		if err := ops.RequirePositiveID("project_document_id", in.ProjectDocumentID); err != nil {
			return nil, SetDocumentCategoryOutput{}, err
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, SetDocumentCategoryOutput{}, err
		}
		// An empty string means "remove the category"; send it as null per the AIDF contract.
		var key *string
		if in.CategoryKey != "" {
			key = &in.CategoryKey
		}
		res, err := client.SetDocumentCategory(ctx, pc.projectID, in.ProjectDocumentID, key)
		if err != nil {
			return nil, SetDocumentCategoryOutput{}, err
		}
		return nil, SetDocumentCategoryOutput{
			ProjectDocumentID: in.ProjectDocumentID,
			CategoryKey:       res.CategoryKey,
			CategoryName:      res.CategoryName,
		}, nil
	}
}

// registerFolderTools registers the folder and single-document change tools.
func registerFolderTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_folders",
		Description: "Lists the project's folders. By default the root level; use parent_folder_id for a sub-level or all=true for every folder. Up to 100 are returned; if cut, truncated=true and message say so. Do not conclude a folder does not exist from a cut result — narrow with parent_folder_id and list again (a wrong 'does not exist' makes create_folder/create_folder_path create a duplicate folder with the same name).",
	}, withUpdateNotice(listFoldersHandler(client, cfg), notice,
		func(o *ListFoldersOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_folder",
		Description: "Creates one folder. When parent_folder_id is omitted it is created at the root. A folder with the same name is not reused; a new one is always created.",
	}, withUpdateNotice(createFolderHandler(client, cfg), notice,
		func(o *CreateFolderOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_folder_path",
		Description: "Creates folder paths such as \"/Ordinances/History/Annexes\" in one call and returns the folder_id for each path. Use it to set up a folder structure in advance. A folder with the same name is not reused; a new one is always created.",
	}, withUpdateNotice(createFolderPathHandler(client, cfg), notice,
		func(o *CreateFolderPathOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "move_folder",
		Description: "Moves a folder under another parent folder. When parent_folder_id is omitted it is moved to the root.",
	}, withUpdateNotice(moveFolderHandler(client, cfg), notice,
		func(o *MoveFolderOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name: "delete_folder",
		Description: "Deletes a folder. By default only an empty folder: if it holds subfolders or documents, nothing is deleted and the counts are reported. " +
			"recursive=true deletes the folder with every subfolder and document in it, like the web file screen. A recursive call without confirm_subfolders and confirm_documents only reports the counts. " +
			"Show those counts to the user, and only after they agree call again with the same counts; if the folder changed in between, nothing is deleted and the new counts are reported.",
	}, withUpdateNotice(deleteFolderHandler(client, cfg), notice,
		func(o *DeleteFolderOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "move_document",
		Description: "Moves one document to another folder. project_document_id is the id in the document list (project_documents.id), not the documentId from the parse_file upload response.",
	}, withUpdateNotice(moveDocumentHandler(client, cfg), notice,
		func(o *MoveDocumentOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "set_document_category",
		Description: "Changes one document's category (category_key) or removes its category (omitted). project_document_id is the id in the document list (project_documents.id).",
	}, withUpdateNotice(setDocumentCategoryHandler(client, cfg), notice,
		func(o *SetDocumentCategoryOutput, n string) { o.UpdateNotice = n }))
}
