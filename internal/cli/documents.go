package cli

import (
	"context"
	"flag"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// maxDocumentsLimit is the page size cap for document lists, matching MCP list_documents.
const maxDocumentsLimit = 100

// positiveIDArg parses a positional id argument as a positive integer.
func positiveIDArg(kind, v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		n = 0
	}
	if err := ops.RequirePositiveID(kind, n); err != nil {
		return 0, usageError("%v: %q", err, v)
	}
	return n, nil
}

// int4IDArg parses an id or number the server stores as int4: a positive integer no greater than the int32 max.
func int4IDArg(kind, v string) (int64, error) {
	n, err := positiveIDArg(kind, v)
	if err != nil {
		return 0, err
	}
	if n > math.MaxInt32 {
		return 0, usageError("%s is too large (max %d): %q", kind, math.MaxInt32, v)
	}
	return n, nil
}

// folderFlag converts a --folder or --parent value, where 0 means root, into a client argument.
func folderFlag(name string, v int64) (*int64, error) {
	id, err := ops.OptionalFolderID("--"+name, v)
	if err != nil {
		return nil, usageError("%v", err)
	}
	return id, nil
}

// idList is an integer id list built from comma-separated or repeated flags (--document 1,2 --document 3).
type idList []int64

func (l *idList) String() string {
	parts := make([]string, len(*l))
	for i, id := range *l {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func (l *idList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil {
			return fmt.Errorf("must be a list of integer ids: %q", v)
		}
		*l = append(*l, n)
	}
	return nil
}

// orEmpty makes --json print empty lists as [] instead of null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

type documentOut struct {
	ProjectDocumentID int64   `json:"project_document_id"`
	DocumentID        int64   `json:"document_id"`
	DocumentUUID      string  `json:"document_uuid"`
	Name              string  `json:"name"`
	FolderID          *int64  `json:"folder_id"`
	FlowStatus        *string `json:"flow_status"`
	LastRunAt         *string `json:"last_run_at"`
	FlowErrorMessage  *string `json:"flow_error_message"`
	IsOldVersion      bool    `json:"is_old_version"`
	PageCount         int64   `json:"page_count"`
}

func bindDocuments(fs *flag.FlagSet) func(context.Context, *call) error {
	folder := fs.Int64("folder", 0, "folder id (0 for root; with --recursive, the whole project)")
	recursive := fs.Bool("recursive", false, "include documents in subfolders")
	status := fs.String("status", "", "status filter (comma-separated): "+strings.Join(ops.DocumentFlowStatuses, ","))
	search := fs.String("search", "", "document name search (also searches subfolders)")
	limit := fs.Int("limit", maxDocumentsLimit, fmt.Sprintf("page size 1-%d", maxDocumentsLimit))
	cursor := fs.String("cursor", "", "next page cursor (from the previous output)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		folderID, err := folderFlag("folder", *folder)
		if err != nil {
			return err
		}
		statuses, err := ops.ParseFlowStatuses("--status", nonEmptyFields(*status))
		if err != nil {
			return usageError("%v", err)
		}
		if *limit < 1 || *limit > maxDocumentsLimit {
			return usageError("--limit must be 1-%d: %d", maxDocumentsLimit, *limit)
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.ListDocuments(ctx, project, api.DocumentPageQuery{
			FolderID:          folderID,
			IncludeSubfolders: *recursive,
			FlowStatuses:      statuses,
			Search:            *search,
			Cursor:            *cursor,
			Limit:             *limit,
		})
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more results; next page: aidf documents --cursor %s (keep the other options)", *page.NextCursor)
		}
		if c.g.json {
			items := make([]documentOut, len(page.Items))
			for i, d := range page.Items {
				items[i] = documentOut(d)
			}
			return c.printJSON(struct {
				Items      []documentOut `json:"items"`
				NextCursor *string       `json:"next_cursor"`
				HasMore    bool          `json:"has_more"`
				TotalCount *int64        `json:"total_count,omitempty"`
			}{items, page.NextCursor, page.HasMore, page.TotalCount})
		}
		tw := c.table()
		fmt.Fprintln(tw, "PROJECT_DOCUMENT_ID\tDOCUMENT_ID\tDOCUMENT_UUID\tNAME\tFOLDER\tSTATUS")
		for _, d := range page.Items {
			fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%s\n", d.ProjectDocumentID, d.DocumentID, d.DocumentUUID, d.Name, folderCell(d.FolderID), orDash(d.FlowStatus))
		}
		return tw.Flush()
	}
}

// nonEmptyFields splits a comma-separated list and drops empty entries.
func nonEmptyFields(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// folderCell is the folder column of the table. Root (null) is "-".
func folderCell(id *int64) string {
	if id == nil {
		return "-"
	}
	return strconv.FormatInt(*id, 10)
}

// orDash shows null as "-". A null status means the document has not been run yet.
func orDash(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}

func bindDocMove(fs *flag.FlagSet) func(context.Context, *call) error {
	folder := fs.Int64("folder", 0, "destination folder id (0 or omitted for root)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		folderID, err := folderFlag("folder", *folder)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.MoveDocument(ctx, project, id, folderID)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printJSON(struct {
				ProjectDocumentID int64  `json:"project_document_id"`
				FolderID          *int64 `json:"folder_id"`
			}{res.ID, res.FolderID})
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%s\n", res.ID, rootOr(res.FolderID))
		return err
	}
}

// rootOr is the folder field of one-line output. Root (null) is "root".
func rootOr(id *int64) string {
	if id == nil {
		return "root"
	}
	return strconv.FormatInt(*id, 10)
}

func bindDocCategory(fs *flag.FlagSet) func(context.Context, *call) error {
	clearKey := fs.Bool("clear", false, "clear the category (uncategorized)")
	return func(ctx context.Context, c *call) error {
		if len(c.args) < 1 || len(c.args) > 2 {
			return usageError("wrong number of arguments (want 1-2, got %d)", len(c.args))
		}
		id, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		var key *string
		if len(c.args) == 2 {
			key = &c.args[1]
		}
		if (key != nil) == *clearKey {
			return usageError("give exactly one of <categoryKey> or --clear")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.SetDocumentCategory(ctx, project, id, key)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printJSON(struct {
				ProjectDocumentID int64   `json:"project_document_id"`
				CategoryKey       *string `json:"category_key"`
				CategoryName      *string `json:"category_name"`
			}{id, res.CategoryKey, res.CategoryName})
		}
		if *clearKey {
			c.notice("cleared the category of document %d", id)
			return nil
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%s\t%s\n", deref(res.CategoryKey), deref(res.CategoryName))
		return err
	}
}
