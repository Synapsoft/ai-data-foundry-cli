package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// readSpec reads a spec file; "-" means stdin.
func (c *call) readSpec(path string) (*ops.SpecFile, error) {
	var r io.Reader = c.app.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, usageError("cannot open spec file: %v", err)
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	spec, err := ops.LoadSpec(r)
	switch {
	case errors.Is(err, ops.ErrManualSpec):
		return nil, &Error{Code: "flow_manual", Exit: ExitConflict, Message: err.Error()}
	case err != nil:
		return nil, usageError("%v", err)
	}
	return spec, nil
}

// bindFlowApply changes a flow from a spec file. revision comes from the file, or else only from --revision/--latest-revision.
// Silently reading the current value would overwrite changes made elsewhere in the meantime.
func bindFlowApply(fs *flag.FlagSet) func(context.Context, *call) error {
	flowFlag := fs.String("flow", "", "Flow id to apply to (default: flow.id in the spec file)")
	dryRun := fs.Bool("dry-run", false, "Validate and show changes without saving")
	revision := fs.String("revision", "", "Use this value instead of the spec file's revision")
	latest := fs.Bool("latest-revision", false, "Read and use the flow's current revision. Overwrites changes made elsewhere in the meantime")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		if *revision != "" && *latest {
			return usageError("--revision and --latest-revision cannot be used together")
		}
		spec, err := c.readSpec(c.args[0])
		if err != nil {
			return err
		}
		flowID, err := specFlowID(*flowFlag, spec.FlowID)
		if err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		rev, err := c.specRevision(ctx, cl, flowID, spec.Revision, *revision, *latest)
		if err != nil {
			return err
		}
		res, err := cl.ApplySpec(ctx, flowID, api.ApplySpecRequest{Revision: rev, Stages: spec.Stages}, *dryRun)
		if err != nil {
			return err
		}
		if err := c.reportSpecResult(res); err != nil || res.DryRun {
			return err
		}
		if res.Applied {
			c.notice("applied. revision %d → %d%s. Already processed documents are not rerun; new runs use the new spec", rev, res.Revision, flowVersionText(res.FlowVersion))
		} else {
			c.notice("no changes, nothing saved (revision %d)", res.Revision)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, res.Revision)
		return err
	}
}

func specFlowID(flagID, fileID string) (string, error) {
	switch {
	case flagID == "" && fileID == "":
		return "", usageError("no target flow. Pass --flow <id> or use a file from aidf flow describe (it includes flow.id)")
	case flagID != "" && fileID != "" && flagID != fileID:
		return "", usageError("the spec file belongs to flow %s but --flow is %s. To create a new flow from a spec, use aidf flow create --spec", fileID, flagID)
	case flagID != "":
		return idArg("flowId", flagID)
	default:
		return idArg("flow.id", fileID)
	}
}

func (c *call) specRevision(ctx context.Context, cl *api.Client, flowID string, fromFile *int, flagRev string, latest bool) (int, error) {
	switch {
	case flagRev != "":
		n, err := strconv.Atoi(flagRev)
		if err != nil || n < 0 {
			return 0, usageError("--revision must be an integer >= 0: %q", flagRev)
		}
		return n, nil
	case latest:
		cur, err := cl.GetFlowSpec(ctx, flowID)
		if err != nil {
			return 0, err
		}
		c.notice("applying at current revision %d. Changes made elsewhere since you read the spec will be overwritten", cur.Revision)
		return cur.Revision, nil
	case fromFile != nil:
		return *fromFile, nil
	default:
		return 0, &Error{Code: "revision_required", Exit: ExitUsage,
			Message: "the spec has no revision. Edit a file from aidf flow describe, or pass --revision <N> or --latest-revision"}
	}
}

// bindFlowCreate creates a new flow from a spec file. It does not retry on failure.
func bindFlowCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	specPath := fs.String("spec", "", "Spec file (YAML or JSON, - for stdin). Required")
	name := fs.String("name", "", "New flow name (default: the spec file's name, then flow.name)")
	description := fs.String("description", "", "New flow description (default: the spec file's description)")
	activate := fs.Bool("activate", false, "Make it the active flow after creating it")
	dryRun := fs.Bool("dry-run", false, "Validate only; do not create")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if *specPath == "" {
			return usageError("--spec <file> is required")
		}
		spec, err := c.readSpec(*specPath)
		if err != nil {
			return err
		}
		flowName := firstNonEmpty(*name, spec.Name, spec.FlowName)
		if flowName == "" {
			return usageError("no flow name. Pass --name")
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		req := api.CreateFlowFromSpecRequest{Name: flowName, Description: firstNonEmpty(*description, spec.Description), Stages: spec.Stages}
		res, err := cl.CreateFlowFromSpec(ctx, project, req, *dryRun)
		if err != nil {
			return err
		}
		if err := c.reportSpecResult(res); err != nil || res.DryRun {
			return err
		}
		id := res.Flow.ID
		if *activate {
			if _, err := cl.SetActiveFlow(ctx, project, id); err != nil {
				return &Error{Code: "activate_failed", Exit: ExitError, FlowID: id,
					Message: fmt.Sprintf("created flow %s but could not make it active: %s. Do not create it again; activate it with aidf flow activate %s", id, classify(err).Message, id)}
			}
			c.notice("created flow %s and made it active. Newly arriving documents run with this flow", id)
		} else {
			c.notice("created flow %s. The active flow is unchanged (to switch: aidf flow activate %s)", id, id)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, id)
		return err
	}
}

// reportSpecResult turns validation failures into an error and reports changes. With dry-run it also prints the result.
func (c *call) reportSpecResult(res *api.SpecApplyResult) error {
	if !res.Valid {
		return specInvalidError(res.Errors)
	}
	ch := res.Changes
	c.notice("added %d, removed %d, modified %d", len(ch.Added), len(ch.Removed), len(ch.Modified))
	for _, specID := range slices.Sorted(maps.Keys(res.IDMap)) {
		if nodeID := res.IDMap[specID]; specID != nodeID {
			c.notice("new stage %s → %s", specID, nodeID)
		}
	}
	if !res.DryRun {
		return nil
	}
	c.notice("validation passed. Nothing saved (--dry-run)")
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "CHANGE\tNODE")
	for _, row := range []struct {
		kind string
		ids  []string
	}{{"added", ch.Added}, {"removed", ch.Removed}, {"modified", ch.Modified}} {
		for _, id := range row.ids {
			fmt.Fprintf(tw, "%s\t%s\n", row.kind, id)
		}
	}
	return tw.Flush()
}

func specInvalidError(errs []api.SpecError) *Error {
	return &Error{Code: "spec_invalid", Exit: ExitUsage, Details: &ErrorDetails{Errors: errs},
		Message: fmt.Sprintf("not saved: %d spec errors", len(errs))}
}

// specErrorPlace writes an error location as stageId.key. Spec-wide errors use the key only; with neither it is spec.
func specErrorPlace(e api.SpecError) string {
	stage := deref(e.Stage)
	switch {
	case stage != "" && e.Key != "":
		return stage + "." + e.Key
	case stage != "":
		return stage
	case e.Key != "":
		return e.Key
	default:
		return "spec"
	}
}

func flowVersionText(v *api.FlowVersionRef) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf(", flow version %d", v.VersionNumber)
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
