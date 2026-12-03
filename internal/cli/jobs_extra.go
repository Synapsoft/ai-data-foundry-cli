package cli

import (
	"context"
	"flag"
	"fmt"
)

// bindJobsPause stops one document. The server sets STOPPED regardless of the current status, so even a finished document becomes STOPPED.
func bindJobsPause(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "Confirm that even a finished document becomes STOPPED")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		uuid, err := handleArg("documentUuid", c.args[0])
		if err != nil {
			return err
		}
		if err := needYes(*yes, "jobs pause sets the document to STOPPED regardless of its status and removes queued jobs. Even a finished document is overwritten as STOPPED; the only way back is to run it again."); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		res, err := cl.PauseDocument(ctx, uuid)
		if err != nil {
			return err
		}
		c.notice("set document %s (documentId %d) to STOPPED and removed queued jobs. To run it again, use aidf jobs resume-all or batch start rerun", uuid, res.DocumentID)
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, uuid)
		return err
	}
}

func bindJobsGet(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("jobId", c.args[0])
		if err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		j, err := cl.GetWorkerJob(ctx, id)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(j.Raw)
		}
		code := ""
		if j.ErrorData != nil {
			code = j.ErrorData.Code
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tFEATURE\tSTATUS\tCREATED\tCOMPLETED\tERROR_CODE")
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", j.ID, j.FeatureName, j.Status, j.CreatedAt, orDash(j.CompletedAt), docDash(code))
		return tw.Flush()
	}
}

func bindJobsStatus(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		s, err := cl.GetWorkflowStatus(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(s.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "AUTO_RUN\tPROCESSING\tLAST_RUN_AT")
		auto := "off"
		if s.IsRunning {
			auto = "on"
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\n", auto, s.ProcessingCount, orDash(s.LastRunAt))
		return tw.Flush()
	}
}
