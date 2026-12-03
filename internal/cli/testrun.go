package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// testRunOut is the --json shape of a test run. status is the server status, or timeout if waiting ran out.
type testRunOut struct {
	RunID      string        `json:"run_id"`
	FlowID     string        `json:"flow_id"`
	Status     string        `json:"status"`
	LastStatus string        `json:"last_status,omitempty"`
	Document   testRunDocOut `json:"document"`
	LastRunAt  *string       `json:"last_run_at"`
}

type testRunDocOut struct {
	DocumentUUID      string `json:"document_uuid"`
	ProjectDocumentID int64  `json:"project_document_id"`
	Name              string `json:"name"`
}

// printTestRun writes one `<runId>\t<status>` line (or JSON) to stdout, even on failure or timeout,
// because the run id is needed to view the trace or keep waiting.
func (c *call) printTestRun(w ops.TestRunWait) error {
	out := testRunOut{
		RunID: w.Run.RunID, FlowID: w.Run.FlowID, Status: w.Run.Status,
		Document: testRunDocOut(w.Run.Document), LastRunAt: w.Run.LastRunAt,
	}
	if w.TimedOut {
		out.LastStatus, out.Status = out.Status, outcomeTimeout
	}
	if c.g.json {
		return c.printJSON(out)
	}
	_, err := fmt.Fprintf(c.app.Stdout, "%s\t%s\n", out.RunID, out.Status)
	return err
}

// testRunResult maps a finished (or no-longer-awaited) test run to an exit code and suggests the next command.
// succeeded 0, review_pending 4, failed/cancelled 1, timeout 5.
func (c *call) testRunResult(flowID string, w ops.TestRunWait) error {
	runID := w.Run.RunID
	next := runNextSteps(flowID, runID)
	if w.TimedOut {
		return &Error{Code: outcomeTimeout, Exit: ExitTimeout,
			Message: fmt.Sprintf("test run not finished yet (run id %s). Keep waiting with aidf flow test-status %s %s --wait", runID, flowID, runID)}
	}
	switch w.Run.Status {
	case ops.TestRunSucceeded:
		c.notice("test run finished (succeeded). %s", next)
		return nil
	case ops.TestRunReviewPending:
		return &Error{Code: outcomeReviewPending, Exit: ExitReviewPending,
			Message: "test run ended waiting for a human at a review stage (review_pending). The run that continues after review has a new run id. " + next}
	case ops.TestRunFailed:
		return &Error{Code: "test_run_failed", Exit: ExitError, Message: "test run failed. " + next}
	case ops.TestRunCancelled:
		return &Error{Code: "test_run_cancelled", Exit: ExitError, Message: "test run was stopped. " + next}
	default:
		c.notice("test run is %s. To wait: aidf flow test-status %s %s --wait", w.Run.Status, flowID, runID)
		return nil
	}
}

func bindFlowTest(fs *flag.FlagSet) func(context.Context, *call) error {
	active := fs.Bool("active", false, "Test the project's active flow instead of a flowId")
	document := fs.String("document", "", "Test with an existing document (uuid) in the same project instead of a file. The original is not changed")
	wait := fs.Bool("wait", true, "Wait until finished (default)")
	noWait := fs.Bool("no-wait", false, "Only start and print the run id")
	timeout := timeoutFlag(fs)
	return func(ctx context.Context, c *call) error {
		waitSet := false
		fs.Visit(func(f *flag.Flag) { waitSet = waitSet || f.Name == "wait" })
		if *noWait && waitSet && *wait {
			return usageError("--wait and --no-wait cannot be used together")
		}
		args := c.args
		var flowID string
		if !*active {
			if len(args) == 0 {
				return usageError("flowId is required (use --active to test the active flow)")
			}
			var err error
			if flowID, err = idArg("flowId", args[0]); err != nil {
				return err
			}
			args = args[1:]
		}
		if len(args) > 1 {
			return usageError("only one file allowed (got %d)", len(args))
		}
		src := ops.TestRunSource{DocumentUUID: *document}
		if len(args) == 1 {
			src.Path = args[0]
		}
		if err := src.Validate(); err != nil {
			return usageError("%v", err)
		}
		if *timeout < 0 {
			return usageError("--timeout must be at least 0: %d", *timeout)
		}
		if src.Path != "" {
			if err := validateUploadPath(src.Path); err != nil {
				return err
			}
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		if *active {
			if flowID, err = c.activeFlowID(ctx, cl, cfg); err != nil {
				return err
			}
		}
		run, err := ops.StartTestRun(ctx, cl, flowID, src)
		if err != nil {
			return err
		}
		c.notice("test run started (run id %s, test document %s %s)", run.RunID, run.Document.DocumentUUID, run.Document.Name)
		c.notice("The test document stays in the project's \"테스트\" folder and is not deleted automatically. To remove it: aidf doc delete %d --yes", run.Document.ProjectDocumentID)
		if !*wait || *noWait {
			c.notice("to wait: aidf flow test-status %s %s --wait", flowID, run.RunID)
			return c.printTestRun(ops.TestRunWait{Run: *run})
		}
		w, err := ops.WaitTestRun(ctx, cl, cfg, flowID, run.RunID, time.Duration(*timeout)*time.Second)
		if err != nil {
			return fmt.Errorf("failed while waiting for test run %s: %w", run.RunID, err)
		}
		if err := c.printTestRun(w); err != nil {
			return err
		}
		return c.testRunResult(flowID, w)
	}
}

// activeFlowID is the flow id for --active. No active flow is a usage error.
func (c *call) activeFlowID(ctx context.Context, cl *api.Client, cfg *config.Config) (string, error) {
	project, err := c.resolveProject(ctx, cl, cfg)
	if err != nil {
		return "", err
	}
	id, err := ops.ActiveFlowID(ctx, cl, project)
	if errors.Is(err, ops.ErrNoActiveFlowSet) {
		return "", &Error{Code: "no_active_flow", Exit: ExitUsage,
			Message: "the project has no active flow. Pass a flowId or set one first with aidf flow activate <flowId>"}
	}
	return id, err
}

// testRunArgs is the <flowId> <runId> argument pair.
// flowRunArgs validates the first two args (flowId, runId). n is the total arg count.
func (c *call) flowRunArgs(n int) (flowID, runID string, err error) {
	if err = c.wantArgs(n); err != nil {
		return "", "", err
	}
	if flowID, err = idArg("flowId", c.args[0]); err != nil {
		return "", "", err
	}
	runID, err = idArg("runId", c.args[1])
	return flowID, runID, err
}

func bindFlowTestStatus(fs *flag.FlagSet) func(context.Context, *call) error {
	wait := fs.Bool("wait", false, "Wait until finished. The exit code reports the outcome")
	timeout := timeoutFlag(fs)
	return func(ctx context.Context, c *call) error {
		flowID, runID, err := c.flowRunArgs(2)
		if err != nil {
			return err
		}
		if *timeout < 0 {
			return usageError("--timeout must be at least 0: %d", *timeout)
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		if *wait {
			w, err := ops.WaitTestRun(ctx, cl, cfg, flowID, runID, time.Duration(*timeout)*time.Second)
			if err != nil {
				return err
			}
			if err := c.printTestRun(w); err != nil {
				return err
			}
			return c.testRunResult(flowID, w)
		}
		run, err := cl.GetTestRun(ctx, flowID, runID)
		if err != nil {
			return err
		}
		if ops.IsTestRunTerminal(run.Status) {
			c.notice("%s", runNextSteps(flowID, runID))
		} else {
			c.notice("not finished yet. To wait: aidf flow test-status %s %s --wait", flowID, runID)
		}
		return c.printTestRun(ops.TestRunWait{Run: *run})
	}
}

func runFlowTestStop(ctx context.Context, c *call) error {
	flowID, runID, err := c.flowRunArgs(2)
	if err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	run, err := cl.StopTestRun(ctx, flowID, runID)
	if err != nil {
		return err
	}
	c.notice("the test run is now %s. Trace up to the stop: aidf flow trace %s %s --nodes", run.Status, flowID, runID)
	return c.printTestRun(ops.TestRunWait{Run: *run})
}
