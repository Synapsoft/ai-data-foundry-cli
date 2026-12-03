package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// runNextSteps returns follow-up commands for a finished run. runId is the traceId.
func runNextSteps(flowID, runID string) string {
	return fmt.Sprintf("per-step results: aidf flow trace %s %s --nodes, raw outputs: aidf flow outputs %s %s", flowID, runID, flowID, runID)
}

func runFlowOutputs(ctx context.Context, c *call) error {
	flowID, runID, err := c.flowRunArgs(2)
	if err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	list, err := cl.ListNodeOutputs(ctx, flowID, runID)
	if err != nil {
		return err
	}
	if !list.CanDownload {
		c.notice("not a project admin; raw outputs cannot be downloaded (only the list is shown)")
	}
	if c.g.json {
		return c.printRaw(list.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "NODE_ID\tOUTPUT\tSTATUS\tSIZE\tTYPE\tEXPIRES")
	for _, o := range list.Outputs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", o.NodeID, o.OutputName, o.Status, o.SizeBytes, o.ContentType, o.ExpiresAt)
	}
	return tw.Flush()
}

// savedOutput and skippedOutput are entries of flow output --json.
type savedOutput struct {
	NodeID      string `json:"node_id"`
	OutputName  string `json:"output_name"`
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

type skippedOutput struct {
	NodeID     string `json:"node_id"`
	OutputName string `json:"output_name"`
	Status     string `json:"status"`
}

type outputsResult struct {
	FlowID  string          `json:"flow_id"`
	RunID   string          `json:"run_id"`
	Files   []savedOutput   `json:"files"`
	Skipped []skippedOutput `json:"skipped"`
}

func bindFlowOutput(fs *flag.FlagSet) func(context.Context, *call) error {
	dest := fs.String("dest", ".", "directory for outputs; writes to <dest>/<nodeId>/<outputName>/<file name>")
	all := fs.Bool("all", false, "download all downloadable (stored) outputs of the run")
	return func(ctx context.Context, c *call) error {
		want := 4
		if *all {
			want = 2
		}
		flowID, runID, err := c.flowRunArgs(want)
		if err != nil {
			return err
		}
		destDir, err := filepath.Abs(*dest)
		if err != nil {
			return usageError("invalid --dest path: %v", err)
		}
		var refs []ops.NodeOutputRef
		if !*all {
			ref := ops.NodeOutputRef{FlowID: flowID, RunID: runID, NodeID: c.args[2], OutputName: c.args[3]}
			if err := ref.Validate(); err != nil {
				return usageError("%v", err)
			}
			refs = append(refs, ref)
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		res := outputsResult{FlowID: flowID, RunID: runID, Files: []savedOutput{}, Skipped: []skippedOutput{}}
		if *all {
			if refs, res.Skipped, err = storedOutputs(ctx, cl, flowID, runID); err != nil {
				return err
			}
		}
		for _, ref := range refs {
			saved, err := saveOutput(ctx, cl, cfg, ref, destDir)
			if err != nil {
				// Keep files already downloaded. Their paths are printed first so they need not be fetched again.
				if len(res.Files) > 0 {
					_ = c.printOutputs(res)
				}
				return err
			}
			res.Files = append(res.Files, savedOutput{ref.NodeID, ref.OutputName, saved.Path, saved.SizeBytes, saved.ContentType})
		}
		if err := c.printOutputs(res); err != nil {
			return err
		}
		return c.skippedResult(res)
	}
}

// storedOutputs splits outputs into those --all downloads and those it skips. It stops before downloading if raw outputs are not viewable.
func storedOutputs(ctx context.Context, cl *api.Client, flowID, runID string) ([]ops.NodeOutputRef, []skippedOutput, error) {
	list, err := cl.ListNodeOutputs(ctx, flowID, runID)
	if err != nil {
		return nil, nil, err
	}
	if !list.CanDownload {
		return nil, nil, &Error{Code: "full_view_required", Exit: ExitError,
			Message: "Only project admins can download raw outputs; aidf flow outputs shows the list only"}
	}
	refs := []ops.NodeOutputRef{}
	skipped := []skippedOutput{}
	for _, o := range list.Outputs {
		ref := ops.NodeOutputRef{FlowID: flowID, RunID: runID, NodeID: o.NodeID, OutputName: o.OutputName}
		// Server-provided names also become directory names, so they are filtered by the same rule.
		if o.Status != api.NodeOutputStored || ref.Validate() != nil {
			skipped = append(skipped, skippedOutput{o.NodeID, o.OutputName, o.Status})
			continue
		}
		refs = append(refs, ref)
	}
	return refs, skipped, nil
}

// saveOutput applies an AIDF_ZIP_TIMEOUT transfer deadline to each output.
func saveOutput(ctx context.Context, cl *api.Client, cfg *config.Config, ref ops.NodeOutputRef, dir string) (ops.SavedNodeOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, ops.ZipTimeout(cfg, 0))
	defer cancel()
	saved, err := ops.SaveNodeOutput(ctx, cl, cfg, ref, dir)
	if errors.Is(err, context.DeadlineExceeded) {
		return saved, &Error{Code: outcomeTimeout, Exit: ExitTimeout,
			Message: fmt.Sprintf("transfer of output %s/%s exceeded the time limit (AIDF_ZIP_TIMEOUT)", ref.NodeID, ref.OutputName)}
	}
	return saved, err
}

func (c *call) printOutputs(res outputsResult) error {
	if c.g.json {
		return c.printJSON(res)
	}
	for _, f := range res.Files {
		fmt.Fprintln(c.app.Stdout, f.Path)
	}
	return nil
}

// skippedResult reports outputs --all skipped. If any are still uploading, it exits 5 asking to rerun.
func (c *call) skippedResult(res outputsResult) error {
	pending := 0
	for _, s := range res.Skipped {
		c.notice("skipped: %s/%s (%s)", s.NodeID, s.OutputName, s.Status)
		if s.Status == api.NodeOutputPending {
			pending++
		}
	}
	if pending > 0 {
		return &Error{Code: "output_pending", Exit: ExitTimeout,
			Message: fmt.Sprintf("%d outputs are still uploading; download them again shortly with aidf flow output %s %s --all", pending, res.FlowID, res.RunID)}
	}
	return nil
}
