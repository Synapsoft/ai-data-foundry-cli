package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SpecApplyOutput is the result of applying a spec or creating a flow. Spec errors are returned in this shape too, not as errors,
// because the normal flow is for the agent to read stage and key in errors, fix the spec and call again.
type SpecApplyOutput struct {
	Common
	Flow        api.SpecFlow        `json:"flow"`
	DryRun      bool                `json:"dry_run" jsonschema:"true means it only validated and did not save"`
	Valid       bool                `json:"valid" jsonschema:"false means errors must be fixed. Nothing was saved"`
	Applied     bool                `json:"applied" jsonschema:"true means it saved. false on a real apply means nothing changed"`
	Errors      []api.SpecError     `json:"errors" jsonschema:"Spec errors. stage is the stage id (null for a spec-wide error); key is the location inside the stage (from, inputs.<slot>, options.<option>, ...)"`
	Revision    int                 `json:"revision" jsonschema:"Current revision. Use this value for the next apply"`
	Changes     api.SpecChanges     `json:"changes" jsonschema:"Node ids that are (or would be) added, removed or changed"`
	IDMap       map[string]string   `json:"id_map,omitempty" jsonschema:"New stage spec id → node id assigned by the server. Present only when saved (empty on dry_run)"`
	FlowVersion *api.FlowVersionRef `json:"flow_version,omitempty"`
	Stages      []SpecStageOut      `json:"stages,omitempty" jsonschema:"The spec re-read after applying. When saved, new stages carry their real node ids; use these stages and revision for further edits. On dry_run, new stages keep the spec ids you sent"`
	Message     string              `json:"message"`
}

// specOutput does not cut stages (same reason as describe_flow: it is the full spec that gets sent back).
func specOutput(res *api.SpecApplyResult) SpecApplyOutput {
	stages := res.Stages
	out := SpecApplyOutput{
		Flow:        res.Flow,
		DryRun:      res.DryRun,
		Valid:       res.Valid,
		Applied:     res.Applied,
		Errors:      nonNil(res.Errors),
		Revision:    res.Revision,
		Changes:     api.SpecChanges{Added: nonNil(res.Changes.Added), Removed: nonNil(res.Changes.Removed), Modified: nonNil(res.Changes.Modified)},
		IDMap:       res.IDMap,
		FlowVersion: res.FlowVersion,
		Stages:      make([]SpecStageOut, len(stages)),
	}
	for i, s := range stages {
		out.Stages[i] = stageOut(s)
	}
	return out
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// specInvalidOutput turns a 422 SPEC_INVALID into the same shape as a dry run's valid:false.
// Other errors are returned as they are.
func specInvalidOutput(err error, flow api.SpecFlow, revision int) (SpecApplyOutput, bool) {
	var ae *api.APIError
	if !errors.As(err, &ae) || ae.Code != api.CodeSpecInvalid {
		return SpecApplyOutput{}, false
	}
	return SpecApplyOutput{
		Flow:     flow,
		Errors:   nonNil(ae.SpecErrors),
		Revision: revision,
		Changes:  api.SpecChanges{Added: []string{}, Removed: []string{}, Modified: []string{}},
	}, true
}

// specRejection adds next steps to rejections that resending the same request will not resolve.
func specRejection(err error) error {
	var ae *api.APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Code {
	case api.CodeRevisionConflict:
		return errors.New(ae.Message + ". Read the flow again with describe_flow, re-apply your edits to that revision and stages, and call again. Overwriting with the current revision as is would discard changes made elsewhere")
	case api.CodeFlowManual:
		parts := make([]string, len(ae.ManualReasons))
		for i, r := range ae.ManualReasons {
			parts[i] = strings.TrimSpace(r.Code + " " + r.NodeID)
		}
		return fmt.Errorf("%s: %s. This flow can only be edited in the AIDF console editor", ae.Message, strings.Join(parts, ", "))
	}
	return err
}

func specMessage(o *SpecApplyOutput) {
	switch {
	case !o.Valid:
		o.Message = fmt.Sprintf("Not saved because of %d spec error(s). Fix the stage (stage id) and key (location) in errors and call again.", len(o.Errors))
	case o.DryRun:
		o.Message = "Validation passed. Nothing was saved (dry_run). Show changes to the user and get confirmation, then call again with the same input and only dry_run=false to save. Node ids of new stages are assigned on save, so new stages in this result keep their spec ids."
	case o.Applied:
		o.Message = fmt.Sprintf("Saved. The current revision is %d. Use this revision and stages (real node ids) for further edits. Documents already processed do not run again; the new content applies from the next run.", o.Revision)
	default:
		o.Message = "Nothing changed, so nothing was saved."
	}
}

// toSpecStages turns tool input stages into client stages. from and inputs are a string or a list of strings.
func toSpecStages(in []SpecStageOut) ([]api.SpecStage, error) {
	if in == nil {
		return nil, errors.New("stages is required. Edit the stages from describe_flow and send the whole flow")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	return ops.DecodeStages(raw)
}

// ── apply_flow_spec ───────────────────────────────────────────────────────────

// ApplyFlowSpecInput is the apply_flow_spec input. When dry_run is omitted it only validates.
type ApplyFlowSpecInput struct {
	FlowID   string         `json:"flow_id" jsonschema:"Id of the flow to change (flow.id from describe_flow)"`
	Revision int            `json:"revision" jsonschema:"revision read with describe_flow. Rejected if the flow was saved elsewhere since then"`
	Stages   []SpecStageOut `json:"stages" jsonschema:"All stages of the flow. Send the stages from describe_flow with your edits. Missing stages are removed and ids not in the flow are new stages"`
	DryRun   *bool          `json:"dry_run,omitempty" jsonschema:"Defaults to true (validate and show changes without saving). Set false to save"`
}

func applyFlowSpecHandler(client *api.Client) opsHandler[ApplyFlowSpecInput, SpecApplyOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ApplyFlowSpecInput) (*mcp.CallToolResult, SpecApplyOutput, error) {
		if err := ops.ValidateID("flow_id", in.FlowID); err != nil {
			return nil, SpecApplyOutput{}, err
		}
		stages, err := toSpecStages(in.Stages)
		if err != nil {
			return nil, SpecApplyOutput{}, err
		}
		dryRun := in.DryRun == nil || *in.DryRun
		res, err := client.ApplySpec(ctx, in.FlowID, api.ApplySpecRequest{Revision: in.Revision, Stages: stages}, dryRun)
		var out SpecApplyOutput
		if err != nil {
			var ok bool
			if out, ok = specInvalidOutput(err, api.SpecFlow{ID: in.FlowID}, in.Revision); !ok {
				return nil, SpecApplyOutput{}, specRejection(err)
			}
		} else {
			out = specOutput(res)
		}
		specMessage(&out)
		return nil, out, nil
	}
}

// ── create_flow_from_spec ─────────────────────────────────────────────────────

// CreateFlowFromSpecInput is the create_flow_from_spec input.
type CreateFlowFromSpecInput struct {
	ProjectID   string         `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	Name        string         `json:"name" jsonschema:"Name of the new flow"`
	Description string         `json:"description,omitempty" jsonschema:"Description of the new flow"`
	Stages      []SpecStageOut `json:"stages" jsonschema:"All stages of the flow. Every stage id is a new stage and is used for references within the same spec. New stages cannot use {\"$masked\": true}"`
	DryRun      bool           `json:"dry_run,omitempty" jsonschema:"When true, only validates and does not create"`
	Activate    bool           `json:"activate,omitempty" jsonschema:"When true, makes it the active flow after creation (affects the whole project; needs user confirmation). By default the active flow is left unchanged"`
}

// CreateFlowFromSpecOutput is the created flow.
type CreateFlowFromSpecOutput struct {
	SpecApplyOutput
	ProjectID string `json:"project_id"`
	Activated bool   `json:"activated" jsonschema:"true means the new flow became the active flow"`
}

func createFlowFromSpecHandler(client *api.Client, cfg *config.Config) opsHandler[CreateFlowFromSpecInput, CreateFlowFromSpecOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in CreateFlowFromSpecInput) (*mcp.CallToolResult, CreateFlowFromSpecOutput, error) {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return nil, CreateFlowFromSpecOutput{}, errors.New("name is required")
		}
		stages, err := toSpecStages(in.Stages)
		if err != nil {
			return nil, CreateFlowFromSpecOutput{}, err
		}
		p, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, CreateFlowFromSpecOutput{}, err
		}
		req := api.CreateFlowFromSpecRequest{Name: name, Description: strings.TrimSpace(in.Description), Stages: stages}
		res, err := client.CreateFlowFromSpec(ctx, p.projectID, req, in.DryRun)
		out := CreateFlowFromSpecOutput{ProjectID: p.projectID}
		if err != nil {
			var ok bool
			if out.SpecApplyOutput, ok = specInvalidOutput(err, api.SpecFlow{Name: name}, 0); !ok {
				return nil, CreateFlowFromSpecOutput{}, specRejection(err)
			}
			specMessage(&out.SpecApplyOutput)
			return nil, out, nil
		}
		out.SpecApplyOutput = specOutput(res)
		specMessage(&out.SpecApplyOutput)
		if !out.Valid || out.DryRun {
			return nil, out, nil
		}
		out.Message = fmt.Sprintf("Created flow %s (revision %d).", res.Flow.ID, res.Revision)
		if !in.Activate {
			out.Message += " The active flow is unchanged. To run with this flow, use set_active_flow."
			return nil, out, nil
		}
		if _, err := client.SetActiveFlow(ctx, p.projectID, res.Flow.ID); err != nil {
			return nil, CreateFlowFromSpecOutput{}, fmt.Errorf("created flow %s but could not make it the active flow: %w. Do not create it again; set it with set_active_flow", res.Flow.ID, err)
		}
		out.Activated = true
		out.Message += " Made it the active flow. New incoming documents run with this flow."
		return nil, out, nil
	}
}

// ── Registration ─────────────────────────────────────────────────────────────

const specApplyRules = "Read the flow with describe_flow first, pass the revision you got as is, and send the whole flow with edited stages (there is no operation that changes a single node). " +
	"Missing stages are removed, and ids not in the flow are new stages. A stage's type (stage) cannot be changed. Only the options you write are changed; {\"$masked\": true} means the secret stays unchanged, so leave it as is. " +
	"manual flows cannot be changed with a spec (only in the console editor). Spec errors come back as valid=false and errors[{code, stage, key, detail}]; fix the stage (stage id) and key (location) and call again. " +
	"If the flow was saved elsewhere after you read it, the call is rejected with REVISION_CONFLICT; read it again and redo the edits."

// registerWorkflowSpecTools registers the tools that change flows with a spec.
func registerWorkflowSpecTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name: "apply_flow_spec",
		Description: "Replaces a flow with a full declarative spec. When dry_run is omitted it only validates and shows the changes without saving. " +
			"Save (dry_run=false) only after showing changes to the user and getting confirmation. The API key user needs the flow.edit_run permission. " + specApplyRules,
	}, withUpdateNotice(applyFlowSpecHandler(client), notice, func(o *SpecApplyOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name: "create_flow_from_spec",
		Description: "Creates a new flow in the project from a declarative spec. Every stage id is a new stage; after saving, the response id_map gives the node ids assigned by the server (not assigned on dry_run). " +
			"The active flow is not changed (with activate=true it is changed after creation). Sending the same request again creates another flow. dry_run=true only validates. " +
			"Spec errors come back as valid=false and errors[{code, stage, key, detail}] (a name error has key=name). You may model it on describe_flow's stages, but {\"$masked\": true} is not allowed.",
	}, withUpdateNotice(createFlowFromSpecHandler(client, cfg), notice, func(o *CreateFlowFromSpecOutput, n string) { o.UpdateNotice = n }))
}
