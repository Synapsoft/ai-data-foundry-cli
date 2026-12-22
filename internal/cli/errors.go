package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// Exit codes. Not changed within a major version (docs/cli.md compatibility promise).
// Every server 409 is ExitConflict. Only a 409 that clears on retry (output_pending) is ExitTimeout.
const (
	ExitOK            = 0
	ExitError         = 1
	ExitUsage         = 2
	ExitAuth          = 3
	ExitReviewPending = 4
	ExitTimeout       = 5
	ExitConflict      = 6
	ExitUnreachable   = 7
)

// Error is a CLI error carrying an exit code and a machine-readable code. With --json it goes to stderr in this shape.
type Error struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Exit    int           `json:"exit_code"`
	FlowID  string        `json:"flow_id,omitempty"` // id of the flow created before the failure
	Details *ErrorDetails `json:"details,omitempty"`
}

// ErrorDetails is the structured content of a rejected spec apply. In human output each item is printed on its own line under the message.
type ErrorDetails struct {
	Errors          []api.SpecError    `json:"errors,omitempty"`           // spec_invalid: what to fix
	CurrentRevision *int               `json:"current_revision,omitempty"` // revision_conflict: the current revision
	Reasons         []api.ManualReason `json:"reasons,omitempty"`          // flow_manual: why it cannot be expressed as a spec
	ExistingKey     string             `json:"existing_key,omitempty"`     // category_exists: key of the existing category. Also in the message, so not printed separately for humans
	CurrentCount    *int64             `json:"current_count,omitempty"`    // confirm_count_mismatch: the selection's current count. Also in the message
	ProjectID       string             `json:"project_id,omitempty"`       // default_project_exists: the existing default project. Also in the message

	// The reason the server gave for rejecting an ingestion source write. Also in the message
	ServerCode    string `json:"server_code,omitempty"`
	ServerMessage string `json:"server_message,omitempty"`

	// folder_not_empty, confirm_count_mismatch from folder delete, and folder delete --recursive without the confirm flags: what the folder holds now (all levels). Also in the message
	Subfolders *int   `json:"subfolders,omitempty"`
	Documents  *int64 `json:"documents,omitempty"`

	// server_unreachable: the URL used, its source and the original network error. URL and source are in the message, so not printed separately for humans
	BaseURL       string `json:"base_url,omitempty"`
	BaseURLSource string `json:"base_url_source,omitempty"`
	Cause         string `json:"cause,omitempty"`
}

func apiDetails(ae *api.APIError) *ErrorDetails {
	if len(ae.SpecErrors) == 0 && ae.CurrentRevision == nil && len(ae.ManualReasons) == 0 && ae.CurrentCount == nil {
		return nil
	}
	return &ErrorDetails{Errors: ae.SpecErrors, CurrentRevision: ae.CurrentRevision, Reasons: ae.ManualReasons, CurrentCount: ae.CurrentCount}
}

// flowErrors maps the errorCode of flow create/activate/spec apply responses to CLI error codes and exit codes.
var flowErrors = map[string]struct {
	code string
	exit int
	hint string
}{
	api.CodePresetNotFound:          {"preset_not_found", ExitUsage, ". Check the name with aidf flow presets"},
	api.CodeWorkflowFolderMissing:   {"workflow_folder_missing", ExitError, ""},
	api.CodeActiveFlowNotSet:        {"active_flow_not_set", ExitError, ""},
	api.CodeWorkflowUnavailable:     {"workflow_unavailable", ExitError, ""},
	api.CodeActiveFlowNotExecutable: {"active_flow_not_executable", ExitUsage, ""},
	api.CodeActiveFlowRequired:      {"active_flow_required", ExitUsage, ""},
	api.CodeRevisionConflict:        {"revision_conflict", ExitError, " (re-read with aidf flow describe, edit, then apply)"},
	api.CodeFlowManual:              {"flow_manual", ExitError, ". This flow can only be edited in the AIDF console editor"},
	api.CodeSpecInvalid:             {"spec_invalid", ExitUsage, ""},
	api.CodeRevisionRequired:        {"revision_required", ExitUsage, ""},
	api.CodeTestRunSourceRestricted: {"test_run_source_restricted", ExitError, ""},
	// Output downloads. "Still uploading" resolves on retry, so it is 5 like a timeout.
	api.CodeNodeOutputPending:          {"output_pending", ExitTimeout, ""},
	api.CodeNodeOutputTooLarge:         {"output_too_large", ExitError, ""},
	api.CodeNodeOutputExpired:          {"output_expired", ExitError, " (aidf flow test)"},
	api.CodeNodeOutputFullViewRequired: {"full_view_required", ExitError, ""},
	api.CodeNodeOutputNotFound:         {"output_not_found", ExitUsage, ". Check the name with aidf flow outputs"},
	api.CodeConfirmCountMismatch:       {"confirm_count_mismatch", ExitUsage, ""},
	// Export of a workflow that produces no result. Waiting does not help, so it is a conflict (6), not "not ready yet".
	api.CodeNoFinalResult: {"no_final_result", ExitError, ""},
}

func (e *Error) Error() string { return e.Message }

const noActiveFlowMessage = "not run: the project has no active parse flow. Set the default flow first with aidf flow use parse"

func usageError(format string, args ...any) *Error {
	return &Error{Code: "usage", Message: fmt.Sprintf(format, args...), Exit: ExitUsage}
}

func authError(msg string) *Error {
	return &Error{Code: "auth", Message: msg, Exit: ExitAuth}
}

// classify turns any error into an *Error with a defined exit code.
func classify(err error) *Error {
	var ce *Error
	if errors.As(err, &ce) {
		return ce
	}
	var exists *ops.CategoryExistsError
	if errors.As(err, &exists) {
		return &Error{Code: "category_exists", Message: exists.Error(), Exit: ExitConflict, Details: &ErrorDetails{ExistingKey: exists.Category.Key}}
	}
	if errors.Is(err, ops.ErrCategoryNotFound) {
		return &Error{Code: "category_not_found", Message: err.Error() + ". Check the key with aidf category list", Exit: ExitUsage}
	}
	if fe := folderRefusalError(err); fe != nil {
		return fe
	}
	if errors.Is(err, ops.ErrNoActiveFlow) {
		return &Error{Code: "no_active_flow", Message: noActiveFlowMessage, Exit: ExitUsage}
	}
	var ue *api.UnreachableError
	if errors.As(err, &ue) {
		return &Error{Code: api.CodeServerUnreachable, Message: ue.Message(), Exit: ExitUnreachable,
			Details: &ErrorDetails{BaseURL: ue.BaseURL, BaseURLSource: ue.Source, Cause: ue.Err.Error()}}
	}
	var ae *api.APIError
	if errors.As(err, &ae) {
		if f, ok := flowErrors[ae.Code]; ok {
			exit := f.exit
			if ae.Status == http.StatusConflict && exit == ExitError {
				exit = ExitConflict
			}
			return &Error{Code: f.code, Message: ae.Message + f.hint, Exit: exit, FlowID: ae.FlowID, Details: apiDetails(ae)}
		}
		switch ae.Status {
		case http.StatusUnauthorized:
			return authError(ae.Message)
		case http.StatusForbidden:
			return &Error{Code: "permission_denied", Message: ae.Message, Exit: ExitError}
		case http.StatusBadRequest:
			return &Error{Code: "invalid_input", Message: ae.Message, Exit: ExitUsage}
		case http.StatusConflict:
			return &Error{Code: "conflict", Message: ae.Message, Exit: ExitConflict}
		default:
			return &Error{Code: "api_error", Message: ae.Message, Exit: ExitError}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: "timeout", Message: err.Error(), Exit: ExitTimeout}
	}
	return &Error{Code: "error", Message: err.Error(), Exit: ExitError}
}

// write prints structured details as human-readable lines. Spec errors are "stageId.key: code".
func (d *ErrorDetails) write(w io.Writer) {
	if d == nil {
		return
	}
	for _, e := range d.Errors {
		fmt.Fprintf(w, "  %s: %s%s\n", specErrorPlace(e), e.Code, detailSuffix(e.Detail))
	}
	for _, r := range d.Reasons {
		place := r.NodeID
		if place == "" {
			place = "flow"
		}
		fmt.Fprintf(w, "  %s: %s%s\n", place, r.Code, detailSuffix(r.Detail))
	}
}

func detailSuffix(detail string) string {
	if detail = oneLine(detail); detail != "" {
		return " (" + detail + ")"
	}
	return ""
}
