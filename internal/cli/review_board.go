package cli

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// Server values are camelCase; the CLI accepts kebab-case and converts them.
var (
	boardTabs     = map[string]string{"all": "all", "mine": "mine", "my-approvals": "myApprovals"}
	boardOrderBys = map[string]string{
		"document-name": "documentName", "category-name": "categoryName", "total-pages": "totalPages",
		"progress": "progressPercent", "my-assigned-pages": "myAssignedPages", "updated-at": "updatedAt",
		"ai-confidence": "aiConfidence",
	}
)

const (
	boardFilesMaxLimit = 200
	boardSearchMaxLen  = 200
)

// boardChoice converts a kebab-case value to the server value. Empty values are not sent.
func boardChoice(flagName, v string, m map[string]string) (string, error) {
	if v == "" {
		return "", nil
	}
	if s, ok := m[v]; ok {
		return s, nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return "", usageError("--%s must be one of %s: %q", flagName, strings.Join(keys, ", "), v)
}

// boardFolderFlag is a --folder value where 0 means "unset" (root or whole project).
func boardFolderFlag(v int64) (*int64, error) {
	if v < 0 {
		return nil, usageError("--folder must be 0 (root) or greater: %d", v)
	}
	if v == 0 {
		return nil, nil
	}
	return &v, nil
}

func boardPercent(p *float64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatFloat(*p, 'f', 1, 64)
}

func bindReviewSummary(fs *flag.FlagSet) func(context.Context, *call) error {
	folder := fs.Int64("folder", 0, "count documents in this folder and its subfolders (0 for the whole project)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		folderID, err := boardFolderFlag(*folder)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		s, err := cl.GetReviewSummary(ctx, project, folderID)
		if err != nil {
			return err
		}
		c.notice("counts are for the API key user; project-wide metrics (total, pending, unassigned) are filled only for admins and are 0 for members")
		if c.g.json {
			return c.printRaw(s.Raw)
		}
		total := s.TotalCompletionRatePercent
		tw := c.table()
		fmt.Fprintln(tw, "METRIC\tMINE\tPROJECT")
		fmt.Fprintf(tw, "files\t%d\t%d\n", s.MyTotalFiles, s.TotalFiles)
		fmt.Fprintf(tw, "pending_files\t%d\t%d\n", s.MyPendingFiles, s.PendingFiles)
		fmt.Fprintf(tw, "reviewer_pages\t%d\t%d\n", s.ReviewerAssignedPages, s.ReviewerAssignedTotal)
		fmt.Fprintf(tw, "approver_pages\t%d\t%d\n", s.ApproverAssignedPages, s.ApproverAssignedTotal)
		fmt.Fprintf(tw, "reviewer_unassigned_pages\t-\t%d\n", s.ReviewerUnassignedPages)
		fmt.Fprintf(tw, "approver_unassigned_pages\t-\t%d\n", s.ApproverUnassignedPages)
		fmt.Fprintf(tw, "rejected_pages\t%d\t%d\n", s.RejectedPages, s.TotalRejectedPages)
		fmt.Fprintf(tw, "completion_percent\t%s\t%s\n", boardPercent(s.CompletionRatePercent), boardPercent(&total))
		return tw.Flush()
	}
}

func bindReviewFolders(fs *flag.FlagSet) func(context.Context, *call) error {
	folder := fs.Int64("folder", 0, "folder whose subfolder rows to show (0 for root)")
	tab := fs.String("tab", "", "list to count: all, mine, my-approvals (default all)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		folderID, err := boardFolderFlag(*folder)
		if err != nil {
			return err
		}
		t, err := boardChoice("tab", *tab, boardTabs)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ListReviewFolders(ctx, project, folderID, t)
		if err != nil {
			return err
		}
		if len(res.Path) > 0 {
			names := make([]string, len(res.Path))
			for i, p := range res.Path {
				names[i] = oneLine(p.Name)
			}
			c.notice("path: /%s", strings.Join(names, "/"))
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "FOLDER_ID\tNAME\tFILES")
		for _, f := range res.Folders {
			fmt.Fprintf(tw, "%d\t%s\t%d\n", f.ID, oneLine(f.Name), f.FileCount)
		}
		return tw.Flush()
	}
}

func bindReviewFiles(fs *flag.FlagSet) func(context.Context, *call) error {
	tab := fs.String("tab", "", "all, mine (tasks assigned to me), my-approvals (awaiting my approval) (default all)")
	search := fs.String("search", "", "substring search on document name; when set, subfolders are searched too")
	folder := fs.Int64("folder", 0, "folder (0 for the whole project)")
	scope := fs.String("scope", "", "subtree (include subfolders) or direct (folder only) (default subtree)")
	orderBy := fs.String("order-by", "", "sort key: document-name, category-name, total-pages, progress, my-assigned-pages, updated-at, ai-confidence (default updated-at)")
	order := fs.String("order", "", "asc or desc (default desc)")
	limit := fs.Int64("limit", 0, "page size 1-200 (default 50)")
	offset := fs.Int64("offset", 0, "number of documents to skip")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		q := api.ReviewFilesQuery{Search: *search}
		var err error
		if q.FolderID, err = boardFolderFlag(*folder); err != nil {
			return err
		}
		if q.Tab, err = boardChoice("tab", *tab, boardTabs); err != nil {
			return err
		}
		if q.OrderBy, err = boardChoice("order-by", *orderBy, boardOrderBys); err != nil {
			return err
		}
		if q.FolderScope, err = boardChoice("scope", *scope, map[string]string{"subtree": "subtree", "direct": "direct"}); err != nil {
			return err
		}
		if q.Order, err = boardChoice("order", *order, map[string]string{"asc": "asc", "desc": "desc"}); err != nil {
			return err
		}
		// The server's MaxLength counts JS string length (UTF-16 code units).
		if n := len(utf16.Encode([]rune(*search))); n > boardSearchMaxLen {
			return usageError("--search must be at most %d characters (got %d)", boardSearchMaxLen, n)
		}
		if *limit != 0 {
			if *limit < 1 || *limit > boardFilesMaxLimit {
				return usageError("--limit must be 1-%d: %d", boardFilesMaxLimit, *limit)
			}
			q.Limit = limit
		}
		if *offset < 0 {
			return usageError("--offset must be non-negative: %d", *offset)
		}
		if *offset > 0 {
			q.Offset = offset
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ListReviewFiles(ctx, project, q)
		if err != nil {
			return err
		}
		if next := *offset + int64(len(res.Items)); len(res.Items) > 0 && next < res.Total {
			c.notice("showing %[2]d-%[3]d of %[1]d; next page: --offset %[4]d", res.Total, *offset+1, next, next)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "PROJECT_DOCUMENT_ID\tNAME\tPAGES\tIN_PROGRESS\tSUBMITTED\tREJECTED\tDONE\tPROGRESS\tMINE\tAPPROVAL\tUPDATED")
		for _, f := range res.Items {
			sc := f.StateCounts
			fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%d\t%d\t%d\t%.1f\t%d\t%t\t%s\n", f.ProjectDocumentID, oneLine(f.DocumentName), f.TotalPages,
				sc["IN_PROGRESS"], sc["SUBMITTED"], sc["REJECTED"], sc["DONE"], f.ProgressPercent, f.MyAssignedPages, f.ApprovalEnabled, f.UpdatedAt)
		}
		return tw.Flush()
	}
}

// boardDocArg reads the first positional argument, projectDocumentId.
func (c *call) boardDocArg() (int64, error) {
	if len(c.args) == 0 {
		return 0, usageError("projectDocumentId is required")
	}
	return int4IDArg("projectDocumentId", c.args[0])
}

func bindReviewAssignees(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		pd, err := c.boardDocArg()
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ListAssignableMembers(ctx, project, pd)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "USER_ID\tNAME\tREVIEW_ROLE\tADMIN\tROLE")
		for _, m := range res.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\n", m.UserID, boardDash(m.Name), boardDash(m.Role), m.IsAdmin, m.RbacRoleName)
		}
		return tw.Flush()
	}
}

func boardDash(s *string) string {
	if s == nil || *s == "" {
		return "-"
	}
	return *s
}

func bindReviewSettings(fs *flag.FlagSet) func(context.Context, *call) error {
	var approval optionalBool
	fs.Var(&approval, "approval", "enable the approval (second review) step: true|false")
	yes := confirmFlag(fs, "confirm that disabling the approval step returns submitted and rejected pages to in progress")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		pd, err := c.boardDocArg()
		if err != nil {
			return err
		}
		if approval.v == nil {
			return usageError("--approval true|false is required")
		}
		if !*approval.v {
			if err := needYes(*yes, "disabling the approval step returns all SUBMITTED and REJECTED pages of this document to IN_PROGRESS."); err != nil {
				return err
			}
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.SetReviewApproval(ctx, project, pd, *approval.v)
		if err != nil {
			return err
		}
		if !res.ApprovalEnabled {
			c.notice("approval step is off; if it was on, submitted and rejected pages were returned to in progress. Assignments are unchanged")
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%t\n", pd, res.ApprovalEnabled)
		return err
	}
}
