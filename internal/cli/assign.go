package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

const assignNotifyNotice = "changed reviewers and approvers are notified of the assignment (only those with email notifications on)"

// assignUserFlag validates a user id flag value (USER_ID from aidf project members).
func assignUserFlag(name, v string) error {
	if strings.TrimSpace(v) == "" || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return usageError("--%s must be a non-empty user id (USER_ID from aidf project members)", name)
	}
	return nil
}

// assignArgs reads projectDocumentId and page numbers. Duplicate pages are rejected up front because the server reports them as not found.
func (c *call) assignArgs() (int64, []int64, error) {
	if len(c.args) < 2 {
		return 0, nil, usageError("requires projectDocumentId and at least one pageNum")
	}
	pd, err := int4IDArg("projectDocumentId", c.args[0])
	if err != nil {
		return 0, nil, err
	}
	pages := make([]int64, 0, len(c.args)-1)
	seen := map[int64]bool{}
	for _, a := range c.args[1:] {
		n, err := int4IDArg("pageNum", a)
		if err != nil {
			return 0, nil, err
		}
		if seen[n] {
			return 0, nil, usageError("page given twice: %d", n)
		}
		seen[n] = true
		pages = append(pages, n)
	}
	return pd, pages, nil
}

func assignPair(reviewer, approver string) error {
	if err := assignUserFlag("reviewer", reviewer); err != nil {
		return err
	}
	if err := assignUserFlag("approver", approver); err != nil {
		return err
	}
	if reviewer == approver {
		return usageError("reviewer and approver must be different users")
	}
	return nil
}

func assignCell(s *string) string {
	if s == nil || *s == "" {
		return "-"
	}
	return *s
}

// printAssignments prints write results. Write responses lack page numbers, so PAGE_ID (internal id) is shown.
func (c *call) printAssignments(res *api.Assignments) error {
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "PAGE_ID\tREVIEWER_ID\tAPPROVER_ID")
	for _, a := range res.Items {
		fmt.Fprintf(tw, "%d\t%s\t%s\n", a.PageID, assignCell(a.ReviewerID), assignCell(a.ApproverID))
	}
	return tw.Flush()
}

func bindAssignList(fs *flag.FlagSet) func(context.Context, *call) error {
	role := fs.String("role", "", "reviewer or approver: only pages where the API key user has that role")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		pd, err := int4IDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		if *role != "" && *role != "reviewer" && *role != "approver" {
			return usageError("--role must be reviewer or approver: %q", *role)
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ListAssignments(ctx, project, pd, *role)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "PAGE_NUM\tSTATE\tREVIEWER_ID\tAPPROVER_ID\tUPDATED")
		for _, a := range res.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", countCell(a.PageNum), a.State, assignCell(a.ReviewerID), assignCell(a.ApproverID), a.UpdatedAt)
		}
		return tw.Flush()
	}
}

func bindAssignSet(fs *flag.FlagSet) func(context.Context, *call) error {
	reviewer := fs.String("reviewer", "", "reviewer (first-pass) user id")
	approver := fs.String("approver", "", "approver (second-pass) user id")
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.assignArgs()
		if err != nil {
			return err
		}
		if err := assignPair(*reviewer, *approver); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.AssignPages(ctx, project, pd, pages, *reviewer, *approver)
		if err != nil {
			return err
		}
		c.notice("assigned %d pages. %s", len(res.Items), assignNotifyNotice)
		return c.printAssignments(res)
	}
}

func bindAssignUpdate(fs *flag.FlagSet) func(context.Context, *call) error {
	reviewer := fs.String("reviewer", "", "new reviewer (first-pass) user id")
	approver := fs.String("approver", "", "new approver (second-pass) user id")
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.assignArgs()
		if err != nil {
			return err
		}
		// Both are required: the server treats a missing role as "not a member" and returns 404.
		if err := assignUserFlag("reviewer", *reviewer); err != nil {
			return err
		}
		if err := assignUserFlag("approver", *approver); err != nil {
			return err
		}
		if *reviewer == *approver {
			return usageError("reviewer and approver must be different users")
		}
		rev, app := reviewer, approver
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.UpdateAssignments(ctx, project, pd, pages, rev, app)
		if err != nil {
			return err
		}
		c.notice("updated assignments for %d pages. %s", len(res.Items), assignNotifyNotice)
		return c.printAssignments(res)
	}
}

func bindAssignReplace(fs *flag.FlagSet) func(context.Context, *call) error {
	reviewer := fs.String("reviewer", "", "reviewer (first-pass) user id")
	approver := fs.String("approver", "", "approver (second-pass) user id")
	yes := confirmFlag(fs, "confirm overwriting the current assignments")
	return func(ctx context.Context, c *call) error {
		pd, pages, err := c.assignArgs()
		if err != nil {
			return err
		}
		if err := assignPair(*reviewer, *approver); err != nil {
			return err
		}
		if err := needYes(*yes, "assign replace overwrites the current assignments of %d pages with this reviewer and approver (creating them if missing).", len(pages)); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ReplaceAssignments(ctx, project, pd, pages, *reviewer, *approver)
		if err != nil {
			return err
		}
		c.notice("overwrote assignments for %d pages. %s", len(res.Items), assignNotifyNotice)
		return c.printAssignments(res)
	}
}

// assignApplyItem is one entry of the apply file. Field names match the server DTO.
type assignApplyItem struct {
	PageNum    *int64  `json:"pageNum"`
	ReviewerID *string `json:"reviewerId"`
	ApproverID *string `json:"approverId"`
}

// readAssignApply reads and validates a [{"pageNum":1,"reviewerId":"u","approverId":"v"}] array.
func (c *call) readAssignApply(path string) ([]api.AssignmentItem, error) {
	b, err := c.readInput(path, "assignment file")
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var rows []assignApplyItem
	if t := bytes.TrimSpace(b); len(t) == 0 || t[0] != '[' {
		return nil, usageError(`assignment file must be a JSON array like [{"pageNum":1,"reviewerId":"…","approverId":"…"}]`)
	}
	if err := dec.Decode(&rows); err != nil {
		return nil, usageError("cannot parse assignment file (only pageNum, reviewerId, approverId are allowed): %v", err)
	}
	if len(rows) == 0 {
		return nil, usageError("assignment file has no pages")
	}
	out := make([]api.AssignmentItem, 0, len(rows))
	seen := map[int64]bool{}
	for i, r := range rows {
		if r.PageNum == nil || *r.PageNum < 1 || *r.PageNum > math.MaxInt32 {
			return nil, usageError("entry %d: pageNum must be 1-%d", i+1, math.MaxInt32)
		}
		if seen[*r.PageNum] {
			return nil, usageError("page listed twice: %d", *r.PageNum)
		}
		seen[*r.PageNum] = true
		if r.ReviewerID == nil {
			return nil, usageError("entry %d (page %d): missing reviewerId", i+1, *r.PageNum)
		}
		if err := assignUserFlag("reviewer", *r.ReviewerID); err != nil {
			return nil, usageError("entry %d (page %d): reviewerId is empty", i+1, *r.PageNum)
		}
		if r.ApproverID != nil {
			if err := assignUserFlag("approver", *r.ApproverID); err != nil {
				return nil, usageError("entry %d (page %d): approverId is empty; use null to clear the approver", i+1, *r.PageNum)
			}
			if *r.ApproverID == *r.ReviewerID {
				return nil, usageError("entry %d (page %d): reviewer and approver are the same", i+1, *r.PageNum)
			}
		}
		out = append(out, api.AssignmentItem{PageNum: *r.PageNum, ReviewerID: *r.ReviewerID, ApproverID: r.ApproverID})
	}
	return out, nil
}

func bindAssignApply(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "confirm overwriting assignments for the pages in the file")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(2); err != nil {
			return err
		}
		pd, err := int4IDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		items, err := c.readAssignApply(c.args[1])
		if err != nil {
			return err
		}
		if err := needYes(*yes, "assign apply overwrites assignments for the %d pages in the file (omitting approverId or setting it to null clears the approver).", len(items)); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ApplyAssignments(ctx, project, pd, items)
		if err != nil {
			return err
		}
		c.notice("saved assignments for %d pages; pages not in the file keep their assignments. %s", res.Saved, assignNotifyNotice)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, res.Saved)
		return err
	}
}
