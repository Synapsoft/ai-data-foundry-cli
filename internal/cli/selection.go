package cli

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// flowStatusFilters are the processing status values the server accepts (same as the document list filter).
var flowStatusFilters = []string{"UPLOADED", "PROCESSING", "CONVERTED", "CREDIT_EXHAUSTED", "FAILED", "PENDING", "STOPPED", "REVIEW_PENDING"}

var batchOutcomes = []string{"sent", "failed", "skipped"}

// choiceList is a list of values from repeated or comma-separated flags. Values are normalized with fold, must be in allowed, and are deduplicated.
type choiceList struct {
	allowed []string
	fold    func(string) string
	values  []string
}

func (l *choiceList) String() string { return strings.Join(l.values, ",") }

func (l *choiceList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		c := l.fold(strings.TrimSpace(part))
		if !slices.Contains(l.allowed, c) {
			return fmt.Errorf("must be one of %s: %q", strings.Join(l.allowed, ", "), part)
		}
		if !slices.Contains(l.values, c) {
			l.values = append(l.values, c)
		}
	}
	return nil
}

// waitFlags are --wait and --timeout for creating and combining selection sets.
type waitFlags struct {
	wait    *bool
	timeout *int
}

func bindWaitFlags(fs *flag.FlagSet) waitFlags {
	return waitFlags{
		wait:    fs.Bool("wait", false, "wait until building finishes"),
		timeout: fs.Int("timeout", 0, "max seconds to wait with --wait (default AIDF_POLL_TIMEOUT)"),
	}
}

func (w waitFlags) check() error {
	if *w.timeout < 0 {
		return usageError("--timeout must be non-negative: %d", *w.timeout)
	}
	return nil
}

func bindSelectionCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	folder := fs.Int64("folder", 0, "target folder id (whole project if omitted)")
	subfolders := fs.Bool("subfolders", false, "include subfolders of --folder")
	statuses := &choiceList{allowed: flowStatusFilters, fold: strings.ToUpper}
	fs.Var(statuses, "status", "processing status (repeat or comma-separate; matches any)")
	flowVersion := fs.String("flow-version", "", "flow version id that was run")
	since := fs.String("since", "", "last run at or after (ISO 8601 or a duration like 24h)")
	until := fs.String("until", "", "last run before (ISO 8601 or a duration)")
	externalID := fs.String("external-id", "", "external ID: key=value for exact match, key=prefix* for prefix match")
	fromSelection := fs.String("from-selection", "", "narrow to documents in this selection set")
	fromJob := fs.String("from-job", "", "narrow to item documents of this batch job")
	outcome := fs.String("outcome", "", "only --from-job items with this outcome (sent, failed, skipped)")
	wf := bindWaitFlags(fs)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := wf.check(); err != nil {
			return err
		}
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		var q api.SelectionCriteria
		if set["folder"] {
			if *folder < 1 {
				return usageError("--folder must be a positive integer: %d", *folder)
			}
			q.FolderID = folder
		}
		if set["subfolders"] {
			if !set["folder"] {
				return usageError("--subfolders requires --folder")
			}
			q.IncludeSubfolders = subfolders
		}
		q.FlowStatuses = statuses.values
		q.FlowVersionID = strings.TrimSpace(*flowVersion)
		now := time.Now()
		q.Since, q.Until = sinceArg(*since, now), sinceArg(*until, now)
		if v := strings.TrimSpace(*externalID); v != "" {
			if k, _, ok := strings.Cut(v, "="); !ok || strings.TrimSpace(k) == "" {
				return usageError("--external-id must be key=value or key=prefix*: %q", v)
			}
			q.ExternalID = v
		}
		var err error
		if *fromSelection != "" {
			if q.SourceSelectionID, err = handleArg("--from-selection", *fromSelection); err != nil {
				return err
			}
		}
		if *fromJob != "" {
			if q.SourceJobID, err = handleArg("--from-job", *fromJob); err != nil {
				return err
			}
		}
		if *outcome != "" {
			if q.SourceJobID == "" {
				return usageError("--outcome requires --from-job")
			}
			if !slices.Contains(batchOutcomes, *outcome) {
				return usageError("--outcome must be one of %s: %q", strings.Join(batchOutcomes, ", "), *outcome)
			}
			q.Outcome = *outcome
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		project, err := c.resolveProject(ctx, cl, cfg)
		if err != nil {
			return err
		}
		sel, err := cl.CreateSelection(ctx, project, q)
		if err != nil {
			return err
		}
		return c.finishSelection(ctx, cl, cfg, project, sel, wf)
	}
}

func bindSelectionCombine(fs *flag.FlagSet) func(context.Context, *call) error {
	wf := bindWaitFlags(fs)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(3); err != nil {
			return err
		}
		if err := wf.check(); err != nil {
			return err
		}
		op := c.args[0]
		if op != "difference" && op != "intersection" {
			return usageError("operation must be difference or intersection: %q", op)
		}
		left, err := handleArg("left", c.args[1])
		if err != nil {
			return err
		}
		right, err := handleArg("right", c.args[2])
		if err != nil {
			return err
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		project, err := c.resolveProject(ctx, cl, cfg)
		if err != nil {
			return err
		}
		sel, err := cl.CombineSelections(ctx, project, op, left, right)
		if err != nil {
			return err
		}
		return c.finishSelection(ctx, cl, cfg, project, sel, wf)
	}
}

// finishSelection prints the created selection set. With --wait it prints the state after building finishes;
// failed exits with selection_failed (1) and a timeout with timeout (5). The handle is always printed to stdout first.
func (c *call) finishSelection(ctx context.Context, cl *api.Client, cfg *config.Config, project string, sel *api.Selection, wf waitFlags) error {
	timedOut := false
	if *wf.wait {
		w, err := ops.WaitSelection(ctx, cl, cfg, project, sel.ID, time.Duration(*wf.timeout)*time.Second)
		if err != nil {
			return err
		}
		if len(w.Selection.Raw) > 0 {
			sel = &w.Selection
		}
		timedOut = w.TimedOut
	}
	if err := c.printSelectionHandle(sel); err != nil {
		return err
	}
	switch {
	case timedOut:
		return &Error{Code: outcomeTimeout, Exit: ExitTimeout,
			Message: fmt.Sprintf("selection set %s is still building; check again with aidf selection get %s", sel.ID, sel.ID)}
	case sel.Status == api.SelectionFailed:
		code := "(no reason)"
		if sel.Error != nil {
			code = sel.Error.Code
		}
		return &Error{Code: "selection_failed", Exit: ExitError,
			Message: fmt.Sprintf("failed to build selection set %s (%s); create it again", sel.ID, code)}
	case sel.Status == api.SelectionBuilding:
		c.notice("building; check the count with aidf selection get %s", sel.ID)
	}
	return nil
}

// printSelectionHandle prints "<sid>\t<status>", adding a tab and the count when ready. --json prints the raw server response.
func (c *call) printSelectionHandle(sel *api.Selection) error {
	if c.g.json {
		return c.printRaw(sel.Raw)
	}
	line := sel.ID + "\t" + sel.Status
	if sel.Status == api.SelectionReady && sel.TotalCount != nil {
		line += fmt.Sprintf("\t%d", *sel.TotalCount)
	}
	_, err := fmt.Fprintln(c.app.Stdout, line)
	return err
}

func bindSelectionList(fs *flag.FlagSet) func(context.Context, *call) error {
	pf := bindPageFlags(fs)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := pf.check(); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.ListSelections(ctx, project, *pf.cursor, *pf.limit)
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more results; next page: aidf selection list --cursor %s", *page.NextCursor)
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tSTATUS\tTOTAL\tCREATED\tEXPIRES")
		for _, s := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.ID, s.Status, countCell(s.TotalCount), s.CreatedAt, s.ExpiresAt)
		}
		return tw.Flush()
	}
}

func countCell(n *int64) string {
	if n == nil {
		return ""
	}
	return fmt.Sprint(*n)
}

// selectionSession validates the first argument as a selection set id and resolves the client and project.
func (c *call) selectionSession(ctx context.Context) (*api.Client, string, string, error) {
	sid, err := handleArg("selectionId", c.args[0])
	if err != nil {
		return nil, "", "", err
	}
	cl, project, err := c.projectSession(ctx)
	return cl, project, sid, err
}

func runSelectionGet(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, sid, err := c.selectionSession(ctx)
	if err != nil {
		return err
	}
	sel, err := cl.GetSelection(ctx, project, sid)
	if err != nil {
		return err
	}
	if sel.Error != nil {
		c.notice("failure reason: %s %s", sel.Error.Code, oneLine(sel.Error.Message))
	}
	if c.g.json {
		return c.printRaw(sel.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "ID\tSTATUS\tTOTAL\tCREATED\tEXPIRES")
	fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", sel.ID, sel.Status, countCell(sel.TotalCount), sel.CreatedAt, sel.ExpiresAt)
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(sel.StatusCounts) == 0 {
		return nil
	}
	statuses := make([]string, 0, len(sel.StatusCounts))
	for st := range sel.StatusCounts {
		statuses = append(statuses, st)
	}
	sort.Strings(statuses)
	fmt.Fprintln(c.app.Stdout)
	tw = c.table()
	fmt.Fprintln(tw, "STATUS\tCOUNT")
	for _, st := range statuses {
		fmt.Fprintf(tw, "%s\t%d\n", st, sel.StatusCounts[st])
	}
	return tw.Flush()
}

func bindSelectionItems(fs *flag.FlagSet) func(context.Context, *call) error {
	pf := bindPageFlags(fs)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		if err := pf.check(); err != nil {
			return err
		}
		cl, project, sid, err := c.selectionSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.ListSelectionItems(ctx, project, sid, *pf.cursor, *pf.limit)
		if err != nil {
			return err
		}
		if page.TotalCount != nil {
			c.notice("%d total", *page.TotalCount)
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more results; next page: aidf selection items %s --cursor %s", sid, *page.NextCursor)
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "DOCUMENT_UUID\tNAME\tPRESENT\tSNAPSHOT_STATUS\tSTATUS\tFAILURE_CODE")
		for _, it := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%s\t%s\n", deref(it.DocumentUUID), deref(it.Name), it.Present,
				deref(it.SnapshotFlowStatus), deref(it.FlowStatus), deref(it.FailureCode))
		}
		return tw.Flush()
	}
}

func runSelectionRecompute(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, sid, err := c.selectionSession(ctx)
	if err != nil {
		return err
	}
	res, err := cl.RecomputeSelection(ctx, project, sid)
	if err != nil {
		return err
	}
	if res.Status == "running" {
		c.notice("too many items; the server continues computing in the background. Results appear under recompute in aidf selection get %s", sid)
	}
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	_, err = fmt.Fprintf(c.app.Stdout, "%s\t%s\t%s\n", res.Status, countCell(res.ChangedCount), countCell(res.MissingCount))
	return err
}
