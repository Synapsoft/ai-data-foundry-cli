package cli

import (
	"context"
	"flag"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

var (
	creditFlows             = []string{"earned", "spent"}
	webhookDeliveryStatuses = []string{"PENDING", "IN_FLIGHT", "RETRYING", "SUCCEEDED", "FAILED", "DEAD"}
	webhookEventTypes       = []string{"flow.completed", "flow.failed", "ingestion.completed", "ingestion.failed"}
	maxCreditHistoryLimit   = 50
	maxKGRunsLimit          = 100
	maxWebhookDeliveryLimit = 100
)

func bindWhoami(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		u, err := cl.Whoami(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(u.Raw)
		}
		return c.projectKVTable([]projectKV{
			{"id", strconv.FormatInt(u.ID, 10)},
			{"userId", u.UserID},
			{"name", deref(u.Name)},
			{"role", u.Role},
			{"status", u.Status},
			{"joinType", deref(u.JoinType)},
			{"createdAt", u.CreatedAt},
		})
	}
}

// creditSum adds decimal string amounts exactly as the server sent them, without floating-point error.
func creditSum(values ...string) string {
	sum := new(big.Rat)
	for _, v := range values {
		r, ok := new(big.Rat).SetString(v)
		if !ok {
			return ""
		}
		sum.Add(sum, r)
	}
	if sum.IsInt() {
		return sum.RatString()
	}
	return strings.TrimSuffix(strings.TrimRight(sum.FloatString(4), "0"), ".")
}

func bindCreditsBalance(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		b, err := cl.CreditBalance(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(b.Raw)
		}
		v := b.Balance
		tw := c.table()
		fmt.Fprintln(tw, "SOURCE\tAMOUNT")
		fmt.Fprintf(tw, "WELCOME\t%s\nSUBSCRIPTION\t%s\nADMIN\t%s\nPURCHASED\t%s\n", v.WelcomeCredit, v.SubscriptionCredit, v.AdminCredit, v.PurchasedCredit)
		fmt.Fprintf(tw, "TOTAL\t%s\n", creditSum(v.WelcomeCredit, v.SubscriptionCredit, v.AdminCredit, v.PurchasedCredit))
		return tw.Flush()
	}
}

func bindCreditsCaps(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		caps, err := cl.CreditCaps(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(caps.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "SOURCE\tCAP")
		fmt.Fprintf(tw, "PURCHASED\t%s\n", caps.PurchasedCap)
		return tw.Flush()
	}
}

// creditDate validates --from and --to as YYYY-MM-DD. The server does not check the format.
func creditDate(flagName, v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, v); err != nil {
		return usageError("--%s must be YYYY-MM-DD: %q", flagName, v)
	}
	return nil
}

func bindCreditsHistory(fs *flag.FlagSet) func(context.Context, *call) error {
	from := fs.String("from", "", "from this date (YYYY-MM-DD)")
	to := fs.String("to", "", "up to this date (YYYY-MM-DD)")
	flow := fs.String("flow", "", "only earned or spent (both if omitted)")
	limit := fs.Int("limit", 0, fmt.Sprintf("page size 1-%d (default 10)", maxCreditHistoryLimit))
	cursor := fs.String("cursor", "", "next page cursor (from the previous output)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := creditDate("from", *from); err != nil {
			return err
		}
		if err := creditDate("to", *to); err != nil {
			return err
		}
		if *from != "" && *to != "" && *from > *to {
			return usageError("--from is after --to: %s > %s", *from, *to)
		}
		if *flow != "" && !slices.Contains(creditFlows, *flow) {
			return usageError("--flow must be one of %s: %q", strings.Join(creditFlows, ", "), *flow)
		}
		if *limit < 0 || *limit > maxCreditHistoryLimit {
			return usageError("--limit must be 1-%d: %d", maxCreditHistoryLimit, *limit)
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		page, err := cl.CreditHistory(ctx, api.CreditHistoryQuery{StartDate: *from, EndDate: *to, Flow: *flow, Limit: *limit, Cursor: *cursor})
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more results; next page: aidf credits history --cursor %s (keep the other options)", *page.NextCursor)
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tCREATED\tACTION\tSOURCE\tAMOUNT\tFEATURE\tDOCUMENT")
		for _, h := range page.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", h.ID, h.CreatedAt, h.Action, h.CreditSource, h.Amount, deref(h.FeatureName), deref(h.DocumentName))
		}
		return tw.Flush()
	}
}

// accountOffsetFlags are --limit and --offset for offset-paged lists (kg runs, webhook deliveries).
type accountOffsetFlags struct {
	limit, offset *int
	max           int
}

func bindAccountOffsetFlags(fs *flag.FlagSet, max int, defLimit int) accountOffsetFlags {
	return accountOffsetFlags{
		limit:  fs.Int("limit", 0, fmt.Sprintf("page size 1-%d (default %d)", max, defLimit)),
		offset: fs.Int("offset", 0, "number of items to skip (the previous output gives the next page value)"),
		max:    max,
	}
}

func (p accountOffsetFlags) check() error {
	if *p.limit < 0 || *p.limit > p.max {
		return usageError("--limit must be 1-%d: %d", p.max, *p.limit)
	}
	if *p.offset < 0 {
		return usageError("--offset must be non-negative: %d", *p.offset)
	}
	return nil
}

func bindKGRuns(fs *flag.FlagSet) func(context.Context, *call) error {
	pf := bindAccountOffsetFlags(fs, maxKGRunsLimit, 50)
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
		page, err := cl.ListKGRuns(ctx, project, *pf.limit, *pf.offset)
		if err != nil {
			return err
		}
		if page.HasMore {
			c.notice("more results; next page: aidf kg runs --offset %d", *pf.offset+len(page.Items))
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "RUN_ID\tDOCUMENT_UUID\tDOCUMENT\tVERSION\tSTATUS\tNODES\tEDGES\tCHUNKS\tCREATED")
		for _, r := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%d\t%d\t%d\t%s\n", r.RunID, r.DocumentUUID, r.DocumentName, r.VersionNo, r.Status, r.NodeCount, r.EdgeCount, r.ChunkCount, r.CreatedAt)
		}
		return tw.Flush()
	}
}

// bindKGRun prints only a run's summary and distribution. Use --json for full triples and chunks.
func bindKGRun(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		runID, err := handleArg("runId", c.args[0])
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		r, err := cl.GetKGRun(ctx, project, runID)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(r.Raw)
		}
		c.notice("use --json to see all %d triples and %d chunks", len(r.Triples), len(r.Chunks))
		if err := c.projectKVTable([]projectKV{
			{"runId", r.RunID},
			{"documentUuid", r.DocumentUUID},
			{"documentName", r.DocumentName},
			{"versionNo", strconv.FormatInt(r.VersionNo, 10)},
			{"status", r.Status},
			{"ontologyProfile", deref(r.OntologyProfile)},
			{"nodeCount", strconv.FormatInt(r.NodeCount, 10)},
			{"edgeCount", strconv.FormatInt(r.EdgeCount, 10)},
			{"chunkCount", strconv.FormatInt(r.ChunkCount, 10)},
			{"createdAt", r.CreatedAt},
		}); err != nil {
			return err
		}
		fmt.Fprintln(c.app.Stdout)
		tw := c.table()
		fmt.Fprintln(tw, "DISTRIBUTION\tKEY\tCOUNT")
		for _, d := range []struct {
			name string
			m    map[string]int64
		}{{"predicate", r.PredicateDistribution}, {"entity_type", r.EntityTypeDistribution}, {"chunk_type", r.ChunkTypeDistribution}} {
			keys := make([]string, 0, len(d.m))
			for k := range d.m {
				keys = append(keys, k)
			}
			// Sort by count descending, then by name.
			sort.Slice(keys, func(i, j int) bool {
				if d.m[keys[i]] != d.m[keys[j]] {
					return d.m[keys[i]] > d.m[keys[j]]
				}
				return keys[i] < keys[j]
			})
			for _, k := range keys {
				fmt.Fprintf(tw, "%s\t%s\t%d\n", d.name, k, d.m[k])
			}
		}
		return tw.Flush()
	}
}

func bindWebhookDeliveries(fs *flag.FlagSet) func(context.Context, *call) error {
	webhook := fs.String("webhook", "", "only deliveries for this webhook subscription (uuid) (whole project if omitted)")
	status := fs.String("status", "", "delivery status: "+strings.Join(webhookDeliveryStatuses, ", "))
	event := fs.String("event", "", "event: "+strings.Join(webhookEventTypes, ", "))
	pf := bindAccountOffsetFlags(fs, maxWebhookDeliveryLimit, 20)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if *webhook != "" {
			if _, err := handleArg("--webhook", *webhook); err != nil {
				return err
			}
		}
		st := strings.ToUpper(*status)
		if st != "" && !slices.Contains(webhookDeliveryStatuses, st) {
			return usageError("--status must be one of %s: %q", strings.Join(webhookDeliveryStatuses, ", "), *status)
		}
		ev := strings.ToLower(*event)
		if ev != "" && !slices.Contains(webhookEventTypes, ev) {
			return usageError("--event must be one of %s: %q", strings.Join(webhookEventTypes, ", "), *event)
		}
		if err := pf.check(); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.ListWebhookDeliveries(ctx, project, api.WebhookDeliveryQuery{
			WebhookUUID: *webhook, Status: st, EventType: ev, Limit: *pf.limit, Offset: *pf.offset,
		})
		if err != nil {
			return err
		}
		if page.TotalCount != nil {
			next := *pf.offset + len(page.Items)
			if int64(next) < *page.TotalCount && len(page.Items) > 0 {
				c.notice("%d total; next page: aidf webhook deliveries --offset %d (keep the other options)", *page.TotalCount, next)
			} else {
				c.notice("%d total", *page.TotalCount)
			}
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "UUID\tEVENT\tSTATUS\tATTEMPTS\tHTTP\tTARGET\tWEBHOOK\tCREATED")
		for _, d := range page.Items {
			target := deref(d.DocumentUUID)
			if target == "" {
				target = deref(d.IngestionJobUUID)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\n", d.UUID, d.EventType, d.Status, d.AttemptCount, projectIntCell(d.LastHTTPStatus), target, deref(d.WebhookName), d.CreatedAt)
		}
		return tw.Flush()
	}
}

// bindWebhookDelivery shows one delivery. The receiver's raw response comes from an external server, so it is quoted to expose control characters.
func bindWebhookDelivery(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := handleArg("deliveryUuid", c.args[0])
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		d, err := cl.GetWebhookDelivery(ctx, project, id)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(d.Raw)
		}
		body := ""
		if d.LastResponseBody != nil {
			body = strconv.Quote(*d.LastResponseBody)
		}
		return c.projectKVTable([]projectKV{
			{"uuid", d.UUID},
			{"webhookUuid", deref(d.WebhookUUID)},
			{"webhookName", deref(d.WebhookName)},
			{"eventId", d.EventID},
			{"eventType", d.EventType},
			{"documentUuid", deref(d.DocumentUUID)},
			{"ingestionJobUuid", deref(d.IngestionJobUUID)},
			{"status", d.Status},
			{"attemptCount", strconv.FormatInt(d.AttemptCount, 10)},
			{"lastHttpStatus", projectIntCell(d.LastHTTPStatus)},
			{"failureReason", deref(d.FailureReason)},
			{"createdAt", d.CreatedAt},
			{"completedAt", deref(d.CompletedAt)},
			{"lastResponseBody", body},
		})
	}
}
