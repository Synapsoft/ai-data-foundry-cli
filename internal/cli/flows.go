package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

type presetOut struct {
	Name            string `json:"name"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	NeedsCategories bool   `json:"needs_categories"`
}

func runFlowPresets(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	presets, err := cl.ListFlowPresets(ctx)
	if err != nil {
		return err
	}
	if c.g.json {
		out := make([]presetOut, len(presets))
		for i, p := range presets {
			out[i] = presetOut(p)
		}
		return c.printJSON(struct {
			Presets []presetOut `json:"presets"`
		}{out})
	}
	tw := tabwriter.NewWriter(c.app.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tTITLE\tDESCRIPTION")
	for _, p := range presets {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", p.Name, p.Title, p.Description)
	}
	return tw.Flush()
}

// bindFlowUse creates a flow from a preset. It does not retry on failure,
// because resending the same request would create another flow.
func bindFlowUse(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "Flow name (default: server default)")
	description := fs.String("description", "", "Flow description")
	activate := fs.Bool("activate", false, "Create a new flow and make it active even if a flow is already active")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		preset := strings.TrimSpace(c.args[0])
		if preset == "" {
			return usageError("preset name is empty. See aidf flow presets")
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		project, err := c.resolveProject(ctx, cl, cfg)
		if err != nil {
			return err
		}
		// If a flow is already active, do not create one. Reruns don't pile up unused flows, and the id on
		// stdout is always "the flow runs use", so scripts get the same result however many times they run.
		if !*activate {
			a, err := cl.GetActiveFlow(ctx, project)
			if err != nil {
				return err
			}
			if a.ActiveFlowID != nil {
				return c.reportExistingActive(*a.ActiveFlowID, a.Flow)
			}
		}
		flow, err := cl.CreateFlowFromPreset(ctx, project, api.CreateFlowRequest{
			Preset:      preset,
			Name:        strings.TrimSpace(*name),
			Description: strings.TrimSpace(*description),
			Activate:    *activate,
		})
		if err != nil {
			return err
		}
		if flow.Active {
			c.notice("created flow %s and made it active", flow.FlowID)
		} else {
			c.notice("created flow %s, but active flow %s already exists and was left as is. Runs use the existing flow.\n"+
				"To switch to the new flow, pass --activate (rerunning creates yet another flow and makes it active)", flow.FlowID, flow.ActiveFlowID)
		}
		if c.g.json {
			return c.printJSON(struct {
				FlowID       string `json:"flow_id"`
				Name         string `json:"name"`
				Preset       string `json:"preset"`
				Active       bool   `json:"active"`
				ActiveFlowID string `json:"active_flow_id"`
				Created      bool   `json:"created"`
			}{flow.FlowID, flow.Name, flow.Preset, flow.Active, flow.ActiveFlowID, true})
		}
		_, err = fmt.Fprintln(c.app.Stdout, flow.FlowID)
		return err
	}
}

// reportExistingActive is the output when flow use skipped creation because a flow is already active.
func (c *call) reportExistingActive(id string, f *api.FlowSummary) error {
	c.notice("active flow %s already exists, so no new flow was created. You can use aidf parse as is.\n"+
		"To create a new flow and make it active, pass --activate", id)
	if c.g.json {
		name := ""
		if f != nil {
			name = f.Name
		}
		return c.printJSON(struct {
			FlowID       string `json:"flow_id"`
			Name         string `json:"name"`
			Preset       string `json:"preset"`
			Active       bool   `json:"active"`
			ActiveFlowID string `json:"active_flow_id"`
			Created      bool   `json:"created"`
		}{id, name, "", true, id, false})
	}
	_, err := fmt.Fprintln(c.app.Stdout, id)
	return err
}
