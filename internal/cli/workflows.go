package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// printRaw prints server JSON on one line. --json for specs, catalogs and traces keeps the contract shape as is.
func (c *call) printRaw(raw []byte) error {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return fmt.Errorf("server response is not JSON: %w", err)
	}
	buf.WriteByte('\n')
	_, err := c.app.Stdout.Write(buf.Bytes())
	return err
}

func (c *call) table() *tabwriter.Writer {
	return tabwriter.NewWriter(c.app.Stdout, 0, 0, 2, ' ', 0)
}

// idArg validates an id argument that goes into a path. A malformed id is a usage error.
func idArg(kind, v string) (string, error) {
	if err := ops.ValidateID(kind, v); err != nil {
		return "", usageError("%v", err)
	}
	return v, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func runFlowStages(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	cat, err := cl.ListFlowStages(ctx)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printRaw(cat.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "STAGE\tCOMPONENT\tINPUTS\tOUTPUTS")
	for _, s := range cat.Stages {
		outputs := portNames(s.Outputs)
		if p, ok := s.DynamicOutputs["pattern"].(string); ok {
			outputs = append(outputs, p)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Stage, s.Component, strings.Join(portNames(s.Inputs), ","), strings.Join(outputs, ","))
	}
	return tw.Flush()
}

func portNames(ports []api.StagePort) []string {
	names := make([]string, len(ports))
	for i, p := range ports {
		names[i] = p.Name
	}
	return names
}

type flowOut struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	UpdatedAt   string  `json:"updated_at"`
	IsActive    bool    `json:"is_active"`
}

func runFlowList(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	flows, err := cl.ListFlows(ctx, project)
	if err != nil {
		return err
	}
	if c.g.json {
		out := make([]flowOut, len(flows))
		for i, f := range flows {
			out[i] = flowOut(f)
		}
		return c.printJSON(struct {
			Flows []flowOut `json:"flows"`
		}{out})
	}
	tw := c.table()
	fmt.Fprintln(tw, "ID\tNAME\tACTIVE\tUPDATED")
	for _, f := range flows {
		active := ""
		if f.IsActive {
			active = "*"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", f.ID, f.Name, active, f.UpdatedAt)
	}
	return tw.Flush()
}

func runFlowActive(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	a, err := cl.GetActiveFlow(ctx, project)
	if err != nil {
		return err
	}
	switch {
	case a.ActiveFlowID == nil:
		c.notice("no active flow. Documents will not run in this state. If there is no flow, create one with aidf flow use parse; otherwise set one with aidf flow activate <flowId>")
	case a.Flow == nil:
		c.notice("active flow %s is not in the flow list. Check with aidf flow list", *a.ActiveFlowID)
	}
	if c.g.json {
		var flow *flowOut
		if a.Flow != nil {
			f := flowOut(*a.Flow)
			flow = &f
		}
		return c.printJSON(struct {
			ActiveFlowID *string  `json:"active_flow_id"`
			Flow         *flowOut `json:"flow"`
		}{a.ActiveFlowID, flow})
	}
	if a.ActiveFlowID == nil {
		return nil
	}
	name := ""
	if a.Flow != nil {
		name = a.Flow.Name
	}
	_, err = fmt.Fprintf(c.app.Stdout, "%s\t%s\n", *a.ActiveFlowID, name)
	return err
}

func runFlowActivate(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	flowID, err := idArg("flowId", c.args[0])
	if err != nil {
		return err
	}
	cl, project, err := c.projectSession(ctx)
	if err != nil {
		return err
	}
	id, err := cl.SetActiveFlow(ctx, project, flowID)
	if err != nil {
		return err
	}
	c.notice("active flow changed to %s. It applies to newly arriving documents; already processed documents are not rerun", id)
	if c.g.json {
		return c.printJSON(struct {
			ActiveFlowID string `json:"active_flow_id"`
		}{id})
	}
	_, err = fmt.Fprintln(c.app.Stdout, id)
	return err
}

// runFlowDescribe prints the spec as YAML. A manual flow is not an error: it prints the reasons and exits 0.
func runFlowDescribe(ctx context.Context, c *call) error {
	if len(c.args) > 1 {
		return usageError("wrong number of arguments (flowId takes 0 or 1, got %d)", len(c.args))
	}
	var (
		cl     *api.Client
		flowID string
		err    error
	)
	if len(c.args) == 1 {
		if flowID, err = idArg("flowId", c.args[0]); err != nil {
			return err
		}
		if cl, err = c.client(); err != nil {
			return err
		}
	} else {
		var project string
		if cl, project, err = c.projectSession(ctx); err != nil {
			return err
		}
		if flowID, err = ops.ActiveFlowID(ctx, cl, project); err != nil {
			if errors.Is(err, ops.ErrNoActiveFlowSet) {
				return &Error{Code: "no_active_flow", Exit: ExitUsage,
					Message: "the project has no active flow. Pass a flowId, or create a flow with aidf flow use parse if there is none, or set one with aidf flow activate <flowId>"}
			}
			return err
		}
	}
	spec, err := cl.GetFlowSpec(ctx, flowID)
	if err != nil {
		return err
	}
	if spec.Manual {
		c.notice("this flow cannot be expressed as a spec (manual). Printed %d reasons in reasons. Edit it in the AIDF console editor", len(spec.Reasons))
	}
	if c.g.json {
		return c.printRaw(spec.Raw)
	}
	return writeSpecYAML(c.app.Stdout, spec.Raw)
}

type runOut struct {
	DocumentUUID      string  `json:"document_uuid"`
	ProjectDocumentID int64   `json:"project_document_id"`
	Name              string  `json:"name"`
	Status            string  `json:"status"`
	FlowID            *string `json:"flow_id"`
	LastRunAt         string  `json:"last_run_at"`
}

// maxPageLimit is the server cap for one cursor page (runs, batch jobs, selections).
const maxPageLimit = 200

// pageFlags are --limit/--cursor for cursor-paged commands. check validates the --limit range.
type pageFlags struct {
	limit  *int
	cursor *string
}

func bindPageFlags(fs *flag.FlagSet) pageFlags {
	return pageFlags{
		limit:  fs.Int("limit", 0, "Entries per page, 1-200 (default 50)"),
		cursor: fs.String("cursor", "", "Next page (the value the previous output printed)"),
	}
}

func (p pageFlags) check() error {
	if *p.limit < 0 || *p.limit > maxPageLimit {
		return usageError("--limit must be 1-%d: %d", maxPageLimit, *p.limit)
	}
	return nil
}

func bindRuns(fs *flag.FlagSet) func(context.Context, *call) error {
	pf := bindPageFlags(fs)
	limit, cursor := pf.limit, pf.cursor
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
		page, err := cl.ListRuns(ctx, project, api.RunsQuery{Cursor: *cursor, Limit: *limit})
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more available. Next page: aidf runs --cursor %s", *page.NextCursor)
		}
		if c.g.json {
			items := make([]runOut, len(page.Items))
			for i, it := range page.Items {
				items[i] = runOut(it)
			}
			return c.printJSON(struct {
				ActiveFlowID *string  `json:"active_flow_id"`
				Items        []runOut `json:"items"`
				NextCursor   *string  `json:"next_cursor"`
				HasMore      bool     `json:"has_more"`
				TotalCount   *int     `json:"total_count,omitempty"`
			}{page.ActiveFlowID, items, page.NextCursor, page.HasMore, page.TotalCount})
		}
		tw := c.table()
		fmt.Fprintln(tw, "DOCUMENT_UUID\tNAME\tSTATUS\tFLOW\tLAST_RUN")
		for _, it := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.DocumentUUID, it.Name, it.Status, deref(it.FlowID), it.LastRunAt)
		}
		return tw.Flush()
	}
}

// sinceArg is a --since/--until value. A duration such as 24h becomes that long before now; anything else is sent as is.
func sinceArg(v string, now time.Time) string {
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return now.Add(-d).UTC().Format(time.RFC3339)
	}
	return v
}

func bindFlowTraces(fs *flag.FlagSet) func(context.Context, *call) error {
	page := fs.Int("page", 0, "Page (from 1, default 1)")
	size := fs.Int("size", 0, "Page size 1-100 (default 20)")
	status := fs.String("status", "", "Filter by one of ok, error, unset")
	since := fs.String("since", "", "After this time (ISO 8601 or a duration such as 24h)")
	until := fs.String("until", "", "Before this time (ISO 8601 or a duration)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		flowID, err := idArg("flowId", c.args[0])
		if err != nil {
			return err
		}
		now := time.Now()
		q := api.TraceQuery{Page: *page, Size: *size, Status: *status, StartTime: sinceArg(*since, now), EndTime: sinceArg(*until, now)}
		if err := ops.ValidateTraceQuery(q); err != nil {
			return usageError("%v", err)
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		res, err := cl.ListTraces(ctx, flowID, q)
		if err != nil {
			return err
		}
		c.notice("%d total, %d pages", res.Total, res.Pages)
		if !res.CanViewFull {
			c.notice("not an admin: only your own runs are shown")
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tSTATUS\tSTART\tLATENCY_MS\tFILE")
		for _, t := range res.Traces {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", t.ID, t.Status, t.StartTime, t.TotalLatencyMs, deref(t.FileName))
		}
		return tw.Flush()
	}
}

func bindFlowTrace(fs *flag.FlagSet) func(context.Context, *call) error {
	nodes := fs.Bool("nodes", false, "Show per-stage result previews")
	node := fs.String("node", "", "Show only this stage id's results (implies --nodes)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(2); err != nil {
			return err
		}
		flowID, err := idArg("flowId", c.args[0])
		if err != nil {
			return err
		}
		traceID, err := idArg("traceId", c.args[1])
		if err != nil {
			return err
		}
		if *node != "" {
			if _, err := idArg("node", *node); err != nil {
				return err
			}
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		if *nodes || *node != "" {
			return c.printTraceNodes(ctx, cl, flowID, traceID, *node)
		}
		tr, err := cl.GetTrace(ctx, flowID, traceID)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(tr.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "NAME\tSTATUS\tLATENCY_MS")
		for _, s := range tr.Spans {
			name := orBlank(s["name"])
			if n, ok := name.(string); ok {
				name = traceName(n)
			}
			fmt.Fprintf(tw, "%v\t%v\t%v\n", name, orBlank(s["status"]), orBlank(s["latencyMs"]))
		}
		return tw.Flush()
	}
}

// i18nDisplayName matches a step name where Langflow put the translation key as is (e.g. component.AnalyzeDocument.display_name).
// The translation table is not in the public API, so keep only the component name in the middle of the key.
var i18nDisplayName = regexp.MustCompile(`\bcomponent\.([A-Za-z0-9_]+)\.display_name\b`)

// traceName turns a step name from the execution trace into a human-readable form. Used only in the human table; --json keeps the original.
func traceName(name string) string {
	return i18nDisplayName.ReplaceAllString(name, "$1")
}

func (c *call) printTraceNodes(ctx context.Context, cl *api.Client, flowID, traceID, nodeID string) error {
	res, err := cl.GetTraceNodes(ctx, flowID, traceID, nodeID)
	if err != nil {
		return err
	}
	if !res.CanViewFull {
		c.notice("not an admin: results are summaries only, without raw error text")
	}
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "NODE_ID\tNAME\tSTATUS\tLATENCY_MS\tERROR")
	for _, n := range res.Nodes {
		latency := ""
		if n.LatencyMs != nil {
			latency = fmt.Sprint(*n.LatencyMs)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", deref(n.NodeID), n.Name, n.Status, latency, oneLine(deref(n.Error)))
	}
	return tw.Flush()
}

func orBlank(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// projectSession returns the client together with the resolved project id.
func (c *call) projectSession(ctx context.Context) (*api.Client, string, error) {
	cl, cfg, err := c.session()
	if err != nil {
		return nil, "", err
	}
	project, err := c.resolveProject(ctx, cl, cfg)
	return cl, project, err
}
