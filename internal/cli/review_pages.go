package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// reviewPageNums parses page numbers and drops duplicates, keeping first-seen order.
func reviewPageNums(args []string) ([]int64, error) {
	seen := map[int64]bool{}
	var out []int64
	for _, a := range args {
		n, err := int4IDArg("pageNum", a)
		if err != nil {
			return nil, err
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}

// reviewLockFlag is --lock-version. 0 is a valid value, so whether it was set is tracked separately.
type reviewLockFlag struct {
	v   int64
	set bool
}

func (f *reviewLockFlag) String() string {
	if f == nil || !f.set {
		return ""
	}
	return strconv.FormatInt(f.v, 10)
}

func (f *reviewLockFlag) Set(s string) error {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt32 {
		return fmt.Errorf("must be a non-negative integer: %q", s)
	}
	f.v, f.set = n, true
	return nil
}

// reviewWriteError turns optimistic-lock conflicts and rejected state transitions from review writes into readable errors.
func reviewWriteError(err error) error {
	var ae *api.APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch {
	case ae.Status == http.StatusConflict:
		return &Error{Code: "lock_conflict", Message: ae.Message, Exit: ExitConflict}
	case ae.Code == api.CodeInvalidStateTransition:
		return &Error{Code: "invalid_input", Exit: ExitUsage,
			Message: "not applied: this action is not allowed in the page's current state (400 INVALID_STATE_TRANSITION); check STATUS with aidf review page"}
	case ae.Code == api.CodeApproverRequired:
		return &Error{Code: "invalid_input", Exit: ExitUsage,
			Message: "not submitted: the document has an approval step but the page has no approver (400 APPROVER_REQUIRED); assign one with aidf assign"}
	case ae.Code == api.CodeReviewerRequired:
		return &Error{Code: "invalid_input", Exit: ExitUsage,
			Message: "the page has no reviewer (400 REVIEWER_REQUIRED); assign one with aidf assign"}
	}
	return err
}

// reviewDocArgs reads projectDocumentId from the first argument and page numbers from the rest.
func (c *call) reviewDocArgs(minPages, maxPages int) (int64, []int64, error) {
	n := len(c.args) - 1
	if n < minPages || (maxPages >= 0 && n > maxPages) {
		if minPages == maxPages {
			return 0, nil, c.wantArgs(minPages + 1)
		}
		return 0, nil, usageError("requires projectDocumentId and at least one pageNum")
	}
	pd, err := int4IDArg("projectDocumentId", c.args[0])
	if err != nil {
		return 0, nil, err
	}
	pages, err := reviewPageNums(c.args[1:])
	return pd, pages, err
}

func reviewOnOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func reviewDash[T any](p *T) any {
	if p == nil {
		return "-"
	}
	return *p
}

func reviewConfidenceCell(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func bindReviewTasks(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		tasks, err := cl.GetPendingTasks(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(tasks.Raw)
		}
		if len(tasks.Projects) == 0 {
			c.notice("no review tasks assigned")
		}
		tw := c.table()
		fmt.Fprintln(tw, "PROJECT\tPROJECT_DOCUMENT_ID\tNAME\tASSIGNED\tREVIEW_REQUESTS\tREJECTED")
		for _, p := range tasks.Projects {
			for _, d := range p.Documents {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%d\t%d\t%d\n", p.ProjectPublicID, d.ProjectDocumentID, oneLine(d.DocumentName), d.AssignedTasks, d.ReviewRequests, d.RejectedTasks)
			}
		}
		return tw.Flush()
	}
}

func bindReviewPages(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		pd, _, err := c.reviewDocArgs(0, 0)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ListReviewPages(ctx, project, pd)
		if err != nil {
			return err
		}
		confidence := reviewOnOff(res.AIConfidenceEnabled)
		if res.AIConfidenceJudging {
			confidence += " (judging)"
		}
		c.notice("document %s: review %s, approval step %s, AI confidence %s", oneLine(res.DocumentName), reviewOnOff(res.ReviewEnabled), reviewOnOff(res.ApprovalEnabled), confidence)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "PAGE\tSTATUS\tLOCK_VERSION\tREVIEWER\tAPPROVER\tMODIFIED\tAI_CONFIDENCE\tUPDATED")
		for _, p := range res.Pages {
			conf := reviewConfidenceCell(p.AIConfidence)
			if p.AIConfidenceSkipped {
				conf = "skipped"
			}
			fmt.Fprintf(tw, "%d\t%s\t%d\t%v\t%v\t%t\t%s\t%s\n", p.PageNum, p.State, p.LockVersion, reviewDash(p.ReviewerID), reviewDash(p.ApproverID), p.HasModification, conf, p.UpdatedAt)
		}
		return tw.Flush()
	}
}

func bindReviewStats(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		pd, _, err := c.reviewDocArgs(0, 0)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.GetReviewPageStats(ctx, project, pd)
		if err != nil {
			return err
		}
		c.notice("%d pages total", res.Total)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "STATUS\tCOUNT")
		for _, s := range res.Stats {
			fmt.Fprintf(tw, "%s\t%d\n", s.State, s.Count)
		}
		return tw.Flush()
	}
}

// bindReviewPage prints page metadata as KEY VALUE. The XML body is fetched and written only with --xml-out.
func bindReviewPage(fs *flag.FlagSet) func(context.Context, *call) error {
	xmlOut := fs.String("xml-out", "", "write the page XML to this file; - writes only the XML to stdout")
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.reviewDocArgs(1, 1)
		if err != nil {
			return err
		}
		if *xmlOut == "-" && c.g.json {
			return usageError("--xml-out - and --json both write to stdout and cannot be combined")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.GetReviewPage(ctx, project, pd, pages[0])
		if err != nil {
			return err
		}
		if *xmlOut != "" {
			if page.XMLPath == nil {
				return errors.New("this page has no XML")
			}
			if *xmlOut == "-" {
				c.notice("status %s, lockVersion %d", page.Status, page.LockVersion)
				return cl.DownloadReviewPageXML(ctx, *page.XMLPath, c.app.Stdout)
			}
			var buf bytes.Buffer
			if err := cl.DownloadReviewPageXML(ctx, *page.XMLPath, &buf); err != nil {
				return err
			}
			if err := os.WriteFile(*xmlOut, buf.Bytes(), 0o644); err != nil {
				return fmt.Errorf("save XML: %w", err)
			}
			c.notice("saved page XML to %s (%d bytes)", *xmlOut, buf.Len())
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "KEY\tVALUE")
		for _, kv := range [][2]any{
			{"PAGE", pages[0]},
			{"STATUS", page.Status},
			{"LOCK_VERSION", page.LockVersion},
			{"ROLE", reviewDash(page.Role)},
			{"TOTAL_PAGES", page.TotalPages},
			{"REVIEW_ENABLED", page.ReviewEnabled},
			{"APPROVAL_ENABLED", page.ApprovalEnabled},
			{"XML_PATH", reviewDash(page.XMLPath)},
			{"IMG_PATH", reviewDash(page.ImgPath)},
		} {
			fmt.Fprintf(tw, "%v\t%v\n", kv[0], kv[1])
		}
		return tw.Flush()
	}
}

func bindReviewConfidence(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.reviewDocArgs(0, 1)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		if len(pages) == 1 {
			return c.reviewPageConfidence(ctx, cl, project, pd, pages[0])
		}
		res, err := cl.GetReviewConfidenceStatus(ctx, project, pd)
		if err != nil {
			return err
		}
		if res.Judging {
			c.notice("judging is in progress; some pages may not have values yet")
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "PAGE_ID\tAI_CONFIDENCE")
		for _, p := range res.Pages {
			conf := reviewConfidenceCell(p.Confidence)
			if p.Skipped {
				conf = "skipped"
			}
			fmt.Fprintf(tw, "%d\t%s\n", p.ID, conf)
		}
		return tw.Flush()
	}
}

func (c *call) reviewPageConfidence(ctx context.Context, cl *api.Client, project string, pd, pageNum int64) error {
	res, err := cl.GetReviewPageConfidence(ctx, project, pd, pageNum)
	if err != nil {
		return err
	}
	msg := "status " + res.Status
	if res.Confidence != nil {
		msg += ", confidence " + reviewConfidenceCell(res.Confidence)
	}
	if res.DocumentModified {
		msg += ", page edited after judging (flagged positions may have shifted)"
	}
	c.notice("%s", msg)
	if res.Summary != nil && res.Summary.Ko != "" {
		c.notice("summary: %s", oneLine(res.Summary.Ko))
	}
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "SEVERITY\tCATEGORY\tTAG\tCHILD_INDEX\tHINT")
	for _, is := range res.Issues {
		fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\n", is.Severity, is.Category, reviewDash(is.Tag), reviewDash(is.ChildIndex), oneLine(is.Hint.Ko))
	}
	return tw.Flush()
}

// bindReviewRejudge re-judges only pages without a judgment. It costs LLM usage, so it requires --yes.
func bindReviewRejudge(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "confirm re-judging, which incurs LLM cost")
	return func(ctx context.Context, c *call) error {
		pd, _, err := c.reviewDocArgs(0, 0)
		if err != nil {
			return err
		}
		if err := needYes(*yes, "review rejudge re-judges pages without a judgment using the LLM, which incurs cost."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.RejudgeReviewConfidence(ctx, project, pd)
		if err != nil {
			return err
		}
		switch {
		case res.TargetCount == 0:
			c.notice("no pages without a judgment; nothing requested")
		case !res.Enqueued:
			c.notice("judging is already in progress; nothing new requested. Check with aidf review confidence")
		default:
			c.notice("requested re-judging of %d pages. Track progress with aidf review confidence", res.TargetCount)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%t\t%d\n", res.Enqueued, res.TargetCount)
		return err
	}
}

var reviewLatestTypes = map[string]string{"submit": "SUBMIT_REVIEW", "reject": "REJECT"}

func bindReviewHistory(fs *flag.FlagSet) func(context.Context, *call) error {
	latest := fs.String("latest", "", "show only the latest entry of this kind (submit|reject)")
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.reviewDocArgs(1, 1)
		if err != nil {
			return err
		}
		typ := ""
		if *latest != "" {
			var ok bool
			if typ, ok = reviewLatestTypes[strings.ToLower(*latest)]; !ok {
				return usageError("--latest must be submit or reject: %q", *latest)
			}
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.GetReviewHistory(ctx, project, pd, pages[0], typ)
		if err != nil {
			return err
		}
		if len(res.Items) == 0 {
			c.notice("no history")
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "CREATED\tACTION\tACTOR\tCOMMENT")
		for _, a := range res.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", a.CreatedAt, a.Action, a.ActorID, oneLine(deref(a.Comment)))
		}
		return tw.Flush()
	}
}

// reviewWriteFlags are the flags shared by single and bulk write commands.
type reviewWriteFlags struct {
	lock    reviewLockFlag
	xml     *string
	comment *string
	yes     *bool
}

func newReviewWriteFlags(fs *flag.FlagSet, withXML, withYes bool) *reviewWriteFlags {
	f := &reviewWriteFlags{}
	fs.Var(&f.lock, "lock-version", "lockVersion `N` from when the page was read (if omitted, the current value is read; single page only)")
	if withXML {
		f.xml = fs.String("xml", "", "page XML file (- for stdin)")
	}
	f.comment = fs.String("comment", "", "comment")
	if withYes {
		f.yes = confirmFlag(fs, "confirm changing multiple pages at once")
	}
	return f
}

func bindReviewDraft(fs *flag.FlagSet) func(context.Context, *call) error {
	f := newReviewWriteFlags(fs, true, false)
	return func(ctx context.Context, c *call) error { return c.reviewWrite(ctx, "draft", f, 1) }
}

func bindReviewSubmit(fs *flag.FlagSet) func(context.Context, *call) error {
	f := newReviewWriteFlags(fs, true, true)
	return func(ctx context.Context, c *call) error { return c.reviewWrite(ctx, "submit", f, -1) }
}

func bindReviewApprove(fs *flag.FlagSet) func(context.Context, *call) error {
	f := newReviewWriteFlags(fs, false, true)
	return func(ctx context.Context, c *call) error { return c.reviewWrite(ctx, "approve", f, -1) }
}

func bindReviewReject(fs *flag.FlagSet) func(context.Context, *call) error {
	f := newReviewWriteFlags(fs, false, true)
	return func(ctx context.Context, c *call) error { return c.reviewWrite(ctx, "reject", f, -1) }
}

// reviewWrite saves, submits, approves, or rejects pages. One page uses the single path (lockVersion check);
// several use the bulk path (the server uses the current lockVersion in one transaction).
func (c *call) reviewWrite(ctx context.Context, action string, f *reviewWriteFlags, maxPages int) error {
	pd, pages, err := c.reviewDocArgs(1, maxPages)
	if err != nil {
		return err
	}
	if action == "draft" && *f.xml == "" {
		return usageError("pass the page XML file to save with --xml (- for stdin)")
	}
	comment := strings.TrimSpace(*f.comment)
	if action == "reject" && comment == "" {
		return usageError("reject requires a reason via --comment")
	}
	bulk := len(pages) > 1
	if bulk {
		if f.lock.set {
			return usageError("--lock-version applies to a single page only; bulk operations use the current value on the server")
		}
		if f.xml != nil && *f.xml != "" {
			return usageError("--xml applies to a single page only")
		}
		if action == "approve" && comment != "" {
			return usageError("bulk approve does not store comments on the server; drop --comment or approve pages one by one")
		}
		if f.yes != nil && !*f.yes {
			if action == "submit" {
				return usageError("review submit got %d pages. If the document has no approval step, submitted pages become DONE right away, and once every page is DONE the post-review flow runs; with an approval step they wait for approval (SUBMITTED). Run again with --yes to confirm", len(pages))
			}
			return usageError("review %s got %d pages. Run again with --yes to confirm changing them all at once", action, len(pages))
		}
	}
	var xml []byte
	if f.xml != nil && *f.xml != "" {
		if xml, err = c.readInput(*f.xml, "page XML"); err != nil {
			return err
		}
		if len(bytes.TrimSpace(xml)) == 0 {
			return usageError("page XML is empty")
		}
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	if bulk {
		res, err := cl.WriteReviewPages(ctx, project, pd, action, pages, comment)
		if err != nil {
			return reviewWriteError(err)
		}
		c.reviewWriteNotice(action, pages, res)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		for _, r := range res.Results {
			fmt.Fprintln(c.app.Stdout, r.PageNum)
		}
		return nil
	}
	lock := f.lock.v
	if !f.lock.set {
		page, err := cl.GetReviewPage(ctx, project, pd, pages[0])
		if err != nil {
			return err
		}
		lock = page.LockVersion
		c.notice("no --lock-version given; used the current value %d. To avoid overwriting concurrent changes, pass the value read with aidf review page", lock)
	}
	res, err := cl.WriteReviewPage(ctx, project, pd, pages[0], action, api.ReviewPageInput{LockVersion: lock, XMLContent: string(xml), Comment: comment})
	if err != nil {
		return reviewWriteError(err)
	}
	c.reviewWriteNotice(action, pages, nil)
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	if res.LockVersion != nil {
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%d\n", pages[0], *res.LockVersion)
		return err
	}
	_, err = fmt.Fprintln(c.app.Stdout, pages[0])
	return err
}

func (c *call) reviewWriteNotice(action string, pages []int64, bulk *api.ReviewBulkWrite) {
	if action == "submit" && bulk != nil && len(bulk.Results) < len(pages) {
		done := map[int64]bool{}
		for _, r := range bulk.Results {
			done[r.PageNum] = true
		}
		var skipped []string
		for _, p := range pages {
			if !done[p] {
				skipped = append(skipped, strconv.FormatInt(p, 10))
			}
		}
		c.notice("skipped pages already DONE: %s", strings.Join(skipped, ", "))
	}
	switch action {
	case "approve":
		c.notice("once every page of the document is DONE, the server runs the review-completion follow-up (final ZIP and follow-up flow)")
	case "submit":
		c.notice("without an approval step, submitted pages become DONE immediately, and once every page is DONE the review-completion follow-up runs")
	}
}
