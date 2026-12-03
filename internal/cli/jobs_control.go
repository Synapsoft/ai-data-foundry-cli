package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// confirmFlag is the --yes flag of a hard-to-undo command. help states what is being confirmed.
func confirmFlag(fs *flag.FlagSet, help string) *bool {
	return fs.Bool("yes", false, help)
}

// needYes, without --yes, explains what will change and stops without calling the server.
func needYes(yes bool, format string, args ...any) error {
	if yes {
		return nil
	}
	return usageError(format+" If that is intended, rerun with --yes", args...)
}

const projectWideYes = "Confirm the project-wide impact"

func bindJobsStopAll(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, projectWideYes)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := needYes(*yes, "jobs stop-all stops all queued and in-progress documents in the project and turns off auto-run."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.StopAll(ctx, project)
		if err != nil {
			return err
		}
		c.notice("%s", ops.StopAllMessage(res.StoppedCount, "aidf jobs resume-all --yes"))
		if c.g.json {
			return c.printJSON(struct {
				StoppedCount int `json:"stopped_count"`
			}{res.StoppedCount})
		}
		_, err = fmt.Fprintln(c.app.Stdout, res.StoppedCount)
		return err
	}
}

func bindJobsResumeAll(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, projectWideYes)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := needYes(*yes, "jobs resume-all sends every unprocessed document in the project to the workflow and turns on auto-run, so later uploads also run automatically."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.ResumeAll(ctx, project)
		if err != nil {
			return err
		}
		c.notice("%s", ops.ResumeAllMessage(res.SentCount))
		if c.g.json {
			return c.printJSON(struct {
				SentCount             int     `json:"sent_count"`
				DispatchedDocumentIDs []int64 `json:"dispatched_document_ids"`
			}{res.SentCount, orEmpty(res.DispatchedDocumentIDs)})
		}
		_, err = fmt.Fprintln(c.app.Stdout, res.SentCount)
		return err
	}
}
