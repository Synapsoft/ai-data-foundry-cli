package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// APIError represents a non-2xx AIDF response as an error safe to show to the user (PRD §11).
// Message is a user-facing message and never contains the API key (R13).
type APIError struct {
	Status        int    // HTTP status code
	Code          string // errorCode from the body (or code if absent), e.g. ACTIVE_FLOW_NOT_SET. Empty if none
	FlowID        string // flowId from the body. Only sent by responses that failed after creating a flow
	Op            string // label of the operation in progress (e.g. "GET /projects/summary"). Never contains the key.
	Message       string // user-facing message
	Retryable     bool   // 5xx — the caller may retry with backoff
	NotExportable bool   // 409 NOT_EXPORTABLE — the caller goes back to polling

	// Structured body of a rejected spec apply. Unlike Message, it is passed through so the caller can fix the spec.
	SpecErrors      []SpecError    // errors of 422 SPEC_INVALID
	CurrentRevision *int           // current_revision of 409 REVISION_CONFLICT (nil if the flow was deleted)
	ManualReasons   []ManualReason // reasons of 409 FLOW_MANUAL
	CurrentCount    *int64         // currentCount of 400 CONFIRM_COUNT_MISMATCH (current size of the selection)

	// ServerMessage is the message from the server body. Only serverReasonOps routes carry it; it is collapsed to one line,
	// truncated, and has the API key masked.
	ServerMessage string
	// serverRaw is the message before collapsing and truncating (API key masked). RedactServer masks more in it and
	// rebuilds ServerMessage.
	serverRaw string
}

func (e *APIError) Error() string { return e.Message }

// RedactServer masks secrets in ServerMessage. Collapsing whitespace or truncating changes values so they would no longer
// match, so it masks the original first and then collapses and truncates again.
func (e *APIError) RedactServer(secrets []string) {
	if e.serverRaw == "" {
		return
	}
	e.serverRaw = redactAll(e.serverRaw, secrets)
	e.ServerMessage = normalizeReason(e.serverRaw)
}

// IsNotExportable reports whether export returned 409 (not retrievable yet).
// The parse_file polling loop uses this signal to postpone export (KTD5).
func IsNotExportable(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.NotExportable
}

// IsRetryable reports whether the error is a transient 5xx (PRD §11, R11).
func IsRetryable(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Retryable
}

// IsPermissionDenied reports a permission denial (403, or a 200 dataAccessDenied from a soft-gate route) (R21).
func IsPermissionDenied(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusForbidden
}

// IsBadRequest reports whether AIDF rejected the request format with 400.
func IsBadRequest(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusBadRequest
}

// dataAccessDeniedError turns the 200 {dataAccessDenied:true} that soft-gate routes return instead of 403
// into an explicit permission error (R21, KTD4). Returns nil for any other shape.
// Without it, an unauthorized query looks like an "empty list" or "0 documents" and misleads the caller.
func dataAccessDeniedError(op string, body []byte) error {
	var probe struct {
		DataAccessDenied bool `json:"dataAccessDenied"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || !probe.DataAccessDenied {
		return nil
	}
	return &APIError{
		Status:  http.StatusForbidden,
		Op:      op,
		Message: "You do not have access to data in this project/folder. Check the project permissions of the API key user",
	}
}

// opExportDocument is the op label of the result export route. Whether a 409 means NOT_EXPORTABLE is decided
// by this label alone, so it must match the label ExportDocumentTo in client.go passes, character for character.
// If they diverge the back-to-polling signal is lost — the end-to-end test in errors_test.go pins the two together.
const opExportDocument = "GET /external/documents/{uuid}/export"

// errorCode values in response bodies. Used by flow creation (flows:from-preset) responses.
const (
	CodePresetNotFound        = "PRESET_NOT_FOUND"
	CodeWorkflowFolderMissing = "WORKFLOW_FOLDER_MISSING"
	CodeActiveFlowNotSet      = "ACTIVE_FLOW_NOT_SET"
	CodeWorkflowUnavailable   = "WORKFLOW_UNAVAILABLE"
	// 400 reasons of changing the active flow (PATCH /projects/{id}/active-flow).
	CodeActiveFlowNotExecutable = "ACTIVE_FLOW_NOT_EXECUTABLE"
	CodeActiveFlowRequired      = "ACTIVE_FLOW_REQUIRED"
	// Rejection reasons of spec apply (apply-spec, from-spec).
	CodeRevisionConflict = "REVISION_CONFLICT"
	CodeFlowManual       = "FLOW_MANUAL"
	CodeSpecInvalid      = "SPEC_INVALID"
	CodeRevisionRequired = "REVISION_REQUIRED"
	// 403 reason of starting a test run. The chosen document is in a folder with restricted visibility.
	CodeTestRunSourceRestricted = "TEST_RUN_SOURCE_RESTRICTED"
	// 409 reason of export. The workflow ends with a block that produces no result (such as data input or file format
	// detection), so waiting or running again never produces one. Unlike NOT_EXPORTABLE it is not a polling signal.
	CodeNoFinalResult = "NO_FINAL_RESULT"
)

// Body values are accepted only in these shapes, so server body text is never copied into messages.
var (
	errorCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	flowIDPattern    = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)
)

// errorDetail extracts errorCode (or code if absent) and flowId from an error body.
// For WORKFLOW_UNAVAILABLE the key is code, not errorCode.
func errorDetail(body []byte) (code, flowID string) {
	var probe struct {
		ErrorCode string `json:"errorCode"`
		Code      any    `json:"code"`
		FlowID    any    `json:"flowId"`
	}
	if json.Unmarshal(body, &probe) != nil {
		return "", ""
	}
	code = probe.ErrorCode
	if s, ok := probe.Code.(string); ok && code == "" {
		code = s
	}
	if !errorCodePattern.MatchString(code) {
		code = ""
	}
	if s, ok := probe.FlowID.(string); ok && flowIDPattern.MatchString(s) {
		flowID = s
	}
	return code, flowID
}

// classifyHTTPError turns a non-2xx AIDF response into a meaningful error.
// Only errorCode and flowId are taken from the body; body text is never copied into the message (no leaks, key protection).
func classifyHTTPError(op string, status int, body []byte) error {
	e := statusError(op, status)
	e.Code, e.FlowID = errorDetail(body)
	applyRouteText(e)
	switch e.Code {
	case CodePresetNotFound:
		e.Message = "Preset not found (404 PRESET_NOT_FOUND). No flow was created"
	case CodeWorkflowFolderMissing:
		if e.FlowID != "" {
			e.Message = fmt.Sprintf("Flow %s was created outside the project folder (409 WORKFLOW_FOLDER_MISSING). Retrying will not fix this; contact an administrator", e.FlowID)
		} else {
			e.Message = "Could not create the flow because no workflow folder is linked to the project (409 WORKFLOW_FOLDER_MISSING). Contact an administrator"
		}
	case CodeActiveFlowNotSet:
		// The flow was already created. Sending the same request again would create another flow, so it is not retryable.
		e.Retryable = false
		flow := e.FlowID
		if flow == "" {
			flow = "(no id)"
		}
		e.Message = fmt.Sprintf("Flow %s was created but could not be set as the active flow (503 ACTIVE_FLOW_NOT_SET). Check it in the console. Running again will create another flow", flow)
	case CodeWorkflowUnavailable:
		e.Message = fmt.Sprintf("Cannot reach the workflow engine (%d WORKFLOW_UNAVAILABLE): try again shortly", status)
	case CodeActiveFlowNotExecutable:
		e.Message = "The flow cannot run, so it was not set as active (400 ACTIVE_FLOW_NOT_EXECUTABLE). Check the flow configuration"
	case CodeActiveFlowRequired:
		e.Message = "A project that has flows cannot have an empty active flow (400 ACTIVE_FLOW_REQUIRED)"
	case CodeRevisionConflict:
		var b struct {
			CurrentRevision *int `json:"current_revision"`
		}
		_ = json.Unmarshal(body, &b)
		e.CurrentRevision = b.CurrentRevision
		if b.CurrentRevision == nil {
			e.Message = "The flow was deleted after the spec was read (409 REVISION_CONFLICT). Nothing was saved"
		} else {
			e.Message = fmt.Sprintf("The flow was saved elsewhere after the spec was read (409 REVISION_CONFLICT, current revision %d). Nothing was saved. Read the spec again, fix it and resend", *b.CurrentRevision)
		}
	case CodeFlowManual:
		var b struct {
			Reasons []ManualReason `json:"reasons"`
		}
		_ = json.Unmarshal(body, &b)
		e.ManualReasons = b.Reasons
		e.Message = fmt.Sprintf("The flow cannot be expressed as a spec, so it was not changed (409 FLOW_MANUAL, reasons: %d)", len(b.Reasons))
	case CodeSpecInvalid:
		var b struct {
			Errors []SpecError `json:"errors"`
		}
		_ = json.Unmarshal(body, &b)
		e.SpecErrors = b.Errors
		e.Message = fmt.Sprintf("The spec is invalid, so nothing was saved (422 SPEC_INVALID, errors: %d)", len(b.Errors))
	case CodeRevisionRequired:
		e.Message = "No revision given, so nothing was saved (428 REVISION_REQUIRED). Pass the revision you got when reading the spec"
	case CodeNodeOutputFullViewRequired:
		e.Message = "Only project admins can download raw outputs (403 NODE_OUTPUT_FULL_VIEW_REQUIRED). The list (name, size, status) is still visible"
	case CodeNodeOutputNotFound:
		e.Message = "That run has no output with this step and output name (404 NODE_OUTPUT_NOT_FOUND). Check node_id and the output name in the output list"
	case CodeNodeOutputPending:
		e.Message = "The output is still being uploaded (409 NODE_OUTPUT_PENDING). Try again shortly"
	case CodeNodeOutputTooLarge:
		var b struct {
			SizeBytes int64 `json:"sizeBytes"`
		}
		_ = json.Unmarshal(body, &b)
		e.Message = fmt.Sprintf("The output exceeded the storage limit and was not kept (409 NODE_OUTPUT_TOO_LARGE, %d bytes). It cannot be downloaded", b.SizeBytes)
	case CodeNodeOutputExpired:
		var b struct {
			ExpiredAt string `json:"expiredAt"`
		}
		_ = json.Unmarshal(body, &b)
		e.Message = "The output's retention period has passed and it was deleted (410 NODE_OUTPUT_EXPIRED" + expiredSuffix(b.ExpiredAt) + "). Run the flow again to produce a new output"
	case CodeConfirmCountMismatch:
		var b struct {
			CurrentCount *int64 `json:"currentCount"`
		}
		_ = json.Unmarshal(body, &b)
		e.CurrentCount = b.CurrentCount
		if b.CurrentCount == nil {
			e.Message = "The confirmed count differs from the selection's current count, so nothing was started (400 CONFIRM_COUNT_MISMATCH). Check the count again with aidf selection get"
		} else {
			e.Message = fmt.Sprintf("The confirmed count differs from the selection's current count (%d), so nothing was started (400 CONFIRM_COUNT_MISMATCH). Check the count and run again with --confirm-count %d", *b.CurrentCount, *b.CurrentCount)
		}
	case CodeInsufficientCredit:
		e.Message = "Not enough credits, so nothing was analyzed (402 INSUFFICIENT_CREDIT). Top up credits and run again"
	case CodeNoFinalResult:
		// The export route sets NotExportable on every 409. This one never clears, so the polling loop must stop.
		e.NotExportable = false
		e.Message = "The workflow ends with a block that produces no result, such as data input or file format detection, so there is nothing to export (409 NO_FINAL_RESULT). Waiting or running again will not change this; end the workflow with a block that produces a result"
	case CodeTestRunSourceRestricted:
		e.Message = "The chosen document is in a folder with restricted visibility, so it cannot be test-run (403 TEST_RUN_SOURCE_RESTRICTED). Nothing was created. Upload that file directly to test it"
	}
	return e
}

// serverReasonOps are the routes whose body message is carried as ServerMessage. When an ingestion source's connection check
// fails, the server writes a sentence meant for people (a domain not on the allowlist, robots.txt, an external HTTP status,
// and so on), and a fixed message alone does not show what to fix. Of the routes that check the connection, only create and
// update are included, because the CLI knows the credentials the caller sent and can mask them. browse connects with stored
// credentials the CLI does not know, so it could not mask credentials echoed in the external response and is left out.
var serverReasonOps = map[string]bool{
	opCreateIngestionSource: true,
	opUpdateIngestionSource: true,
}

const maxServerReason = 300

// setServerReason puts the body message on ae. secret (the API key) is masked in the original.
func setServerReason(ae *APIError, body []byte, secret string) {
	ae.serverRaw = redactAll(serverReasonRaw(body), []string{secret})
	ae.ServerMessage = normalizeReason(ae.serverRaw)
}

// redactAll masks secrets in s with ***. Longer values are replaced first, so when one value contains another
// (admin, admin123) the shorter one cannot be replaced first and leave the rest of the longer one exposed.
func redactAll(s string, secrets []string) string {
	sorted := slices.Clone(secrets)
	slices.SortStableFunc(sorted, func(a, b string) int { return len(b) - len(a) })
	for _, v := range sorted {
		if v != "" {
			s = strings.ReplaceAll(s, v, "***")
		}
	}
	return s
}

// normalizeReason collapses control characters and line breaks into single spaces and truncates the result, so the server
// body is never copied to the terminal as is. Masking must happen before this.
func normalizeReason(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxServerReason {
		s = string(r[:maxServerReason]) + "…"
	}
	return s
}

// serverReasonRaw extracts the body message (a string or an array of strings) without processing it.
func serverReasonRaw(body []byte) string {
	var probe struct {
		Message any `json:"message"`
	}
	if json.Unmarshal(body, &probe) != nil {
		return ""
	}
	var parts []string
	switch m := probe.Message.(type) {
	case string:
		parts = []string{m}
	case []any:
		for _, v := range m {
			if s, ok := v.(string); ok {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "; ")
}

// routeText holds messages whose meaning differs per route even for the same status. Empty means the status default.
type routeText struct {
	badRequest, forbidden, notFound, conflict string
	// badGateway is the 502 message. If empty, workflowRoutes use bridgeFailed and routeTexts use the generic server error.
	badGateway string
	// codes maps body errorCode to a message. Takes precedence over status messages.
	codes map[string]string
}

// routeTexts holds messages for routes that do not go through the workflow engine. 502 is not treated as an engine session failure.
var routeTexts = map[string]routeText{}

// On routes that find the project through a flow, project, job or document, the server rejects a missing target, a project
// the key owner is not a member of, and a malformed id all with the same 404. 403 means the member lacks permission, so the
// membership hint goes in the 404 messages.
const (
	flowForbidden    = "No permission to view the flow (403): check the API key user's permissions on the project"
	flowNotFound     = "Flow not found (404): the flow does not exist or the API key user is not a member of the flow's project"
	projectForbidden = "No permission to view the project (403): check the API key user's permissions on the project"
	traceNotFound    = "Run record not found (404): the flow does not exist, the API key user is not a member of the flow's project, or the run belongs to another flow. Non-admins can only see their own runs"
	bridgeFailed     = "Could not create a workflow engine session (502): try again shortly"
)

// workflowRoutes holds per-route messages for workflow read routes (from the server contract's error table).
var workflowRoutes = map[string]routeText{
	opFlowStages:   {},
	opProjectFlows: {forbidden: projectForbidden, notFound: projectNotFoundText},
	opActiveFlow:   {forbidden: projectForbidden, notFound: projectNotFoundText},
	opSetActiveFlow: {
		forbidden: "No permission to change the active flow (403): the API key user needs flow.edit_run on the project",
		notFound:  "Project or flow not found (404): the project or flow does not exist, or the API key user is not a member of the project",
	},
	opProjectRuns: {
		badRequest: "Invalid run status query (400): limit must be an integer 1-200 and cursor must come from the previous page",
		forbidden:  "No permission to view run status (403): check the API key user's data access permission on the project",
		notFound:   projectNotFoundText,
	},
	opFlowSpec: {forbidden: flowForbidden, notFound: flowNotFound},
	opFlowTraces: {
		badRequest: "Invalid run record query (400): page must be 1 or more, size 1-100, status ok, error or unset, and times ISO 8601",
		forbidden:  flowForbidden,
		notFound:   flowNotFound,
	},
	opFlowTrace:  {forbidden: flowForbidden, notFound: traceNotFound},
	opTraceNodes: {forbidden: flowForbidden, notFound: "Run record or step not found (404): the flow does not exist, the API key user is not a member of the flow's project, the run belongs to another flow, or the step id does not exist"},
	opApplySpec: {
		badRequest: "Invalid spec apply request (400): check that the body is an object and dryRun is true or false",
		forbidden:  "No permission to change the flow (403): the API key user needs flow.edit_run on the project",
		notFound:   flowNotFound + ". An older AIDF server may not have the spec apply route",
	},
	opFlowFromSpec: {
		badRequest: "Invalid flow creation request (400): check the body shape, the dryRun value and the project's workflow folder",
		forbidden:  "No permission to create flows (403): the API key user needs flow.edit_run on the project",
		notFound:   projectNotFoundText,
	},
	// classifyHTTPError replaces a 404 with body errorCode PRESET_NOT_FOUND with the preset message. A 404 without a code is the project boundary.
	opCreateFlowFromPreset: {
		forbidden: "No permission to create flows (403): the API key user needs flow.edit_run on the project",
		notFound:  projectNotFoundText,
	},
	opStartTestRun: {
		badRequest: "Invalid test run request (400): send exactly one of a file or documentUuid; documents without an original file cannot be tested",
		forbidden:  testRunForbidden,
		notFound:   "Flow or document not found (404): the flow does not exist, the API key user is not a member of the flow's project, the document is in another project, or the API key user cannot see its original file",
	},
	opNodeOutputs: {
		badRequest: nodeOutputBadRequest,
		forbidden:  flowForbidden,
		notFound:   runOutputsNotFound,
	},
	opNodeOutput: {
		badRequest: nodeOutputBadRequest,
		forbidden:  flowForbidden,
		notFound:   runOutputsNotFound,
	},
	opTestRun:        {forbidden: testRunForbidden, notFound: testRunNotFound},
	opStopTestRun:    {forbidden: testRunForbidden, notFound: testRunNotFound},
	opListCategories: {forbidden: projectForbidden, notFound: projectNotFoundText},
	opCreateCategory: {
		badRequest: "Could not create the category (400): a category with the same name already exists or the name is empty",
		forbidden:  categoryWriteForbidden,
		notFound:   projectNotFoundText,
	},
	opUpdateCategory: {
		badRequest: "Could not change the category (400): a category with the same name already exists or the name is empty",
		forbidden:  categoryWriteForbidden,
		notFound:   categoryNotFound,
	},
	opDeleteCategory: {
		forbidden: categoryWriteForbidden,
		notFound:  categoryNotFound,
		conflict:  "The category is used by documents or roles, so it was not deleted (409): reclassify the documents or remove it from roles, then try again",
	},
	opStartBatchJob: {
		badRequest: "Invalid batch job request (400): check the per-kind options, the selection uuid and the --confirm-count value",
		forbidden:  "No permission to start the batch job (403): rerun needs flow.edit_run, other kinds need data.access.all, and move needs access to the target folder",
		notFound:   "Project, selection or move target folder not found (404): the API key user is not a member of the project, the handle belongs to another project, or its retention period has passed",
		conflict:   "The selection is not ready, so nothing was started (409): check its status with aidf selection get",
	},
	opListBatchJobs: {
		badRequest: "Invalid batch job list query (400): cursor must come from the previous page",
		forbidden:  bulkReadForbidden,
		notFound:   projectNotFoundText,
	},
	opBatchJob:        {forbidden: bulkReadForbidden, notFound: batchJobNotFound},
	opBatchJobResults: {forbidden: bulkReadForbidden, notFound: batchJobNotFound},
	opBatchJobResult: {
		forbidden: bulkReadForbidden,
		notFound:  "Result file not found (404): check the name with aidf batch results. The job may not exist, its retention period may have passed, or the API key user is not a member of the project",
	},
	opCancelBatchJob: {
		forbidden: "No permission to cancel the batch job (403): rerun needs flow.edit_run, other kinds need data.access.all",
		notFound:  batchJobNotFound,
		conflict:  "The job has already finished, so it was not canceled (409): check its status with aidf batch get",
	},
	opCreateSelection: {
		badRequest: "Invalid selection criteria (400): dates must be ISO 8601, external IDs key=value or key=prefix*, and --outcome requires --from-job",
		forbidden:  bulkReadForbidden,
		notFound:   "Project, folder, source selection or source job not found (404): the API key user is not a member of the project, the handle belongs to another project, or its retention period has passed",
		conflict:   "The source selection is not ready (409): check its status with aidf selection get",
	},
	opCombineSelections: {
		badRequest: "Invalid selection combine request (400): the operation must be difference or intersection and both handles must be uuids",
		forbidden:  bulkReadForbidden,
		notFound:   selectionNotFound,
		conflict:   "Both selections must be ready to combine (409): check their status with aidf selection get",
	},
	opListSelections: {
		badRequest: "Invalid selection list query (400): cursor must come from the previous page",
		forbidden:  bulkReadForbidden,
		notFound:   projectNotFoundText,
	},
	opSelection: {forbidden: bulkReadForbidden, notFound: selectionNotFound},
	opSelectionItems: {
		badRequest: "Invalid selection item query (400): cursor must come from the previous page",
		forbidden:  bulkReadForbidden,
		notFound:   selectionNotFound,
		conflict:   selectionNotReady,
	},
	opRecomputeSelection: {forbidden: bulkReadForbidden, notFound: selectionNotFound, conflict: selectionNotReady},
	opDocumentExternalIDs: {
		badRequest: "External IDs were not saved (400): keys up to 64 chars, values up to 512 chars, at most 32 per document; no empty keys/values or control characters",
		forbidden:  "No permission to change external IDs (403): the API key user needs data.access.all on the project",
		notFound:   "Project or document not found (404): the project does not exist, the API key user is not a member of the project, or projectDocumentId is not the project's document id (the id in the document list)",
	},
	opAnalyzeByUUID: {
		badRequest: "Invalid analyze request (400): --format must be json, md or xml and --parser da, docling or mineru",
		forbidden:  "No permission to analyze this document (403): check that the API key user is a member of the document's project",
		notFound:   "Document not found (404): check document_uuid and --project",
	},
	opEnableReview: {
		forbidden: "No permission to enable review on this document (403): check that the API key user is a member of the document's project",
		notFound:  "Document not found (404): check that document_uuid is a document in the project",
	},
	opCreateOntology: {
		badRequest: "The ontology definition does not match the contract, so it was not registered (400): it must be a JSON object with name; unknown keys and wrong value shapes are rejected",
		forbidden:  ontologyForbidden,
		notFound:   projectNotFoundText,
	},
	opListOntologies:    {forbidden: ontologyForbidden, notFound: projectNotFoundText},
	opConfirmedOntology: {forbidden: ontologyForbidden, notFound: projectNotFoundText},
	opOntology:          {forbidden: ontologyForbidden, notFound: "Ontology draft not found (404): the uuid does not exist (check with aidf ontology list) or the API key user is not a member of the project"},
	opDecideOntologyItem: {
		badRequest: "Specify the items to decide (400)",
		forbidden:  ontologyForbidden,
		notFound:   "Nothing was decided because the ontology draft does not exist, some ids are not items of this draft, or the API key user is not a member of the project (404): check ITEM_ID with aidf ontology get",
	},
}

const ontologyForbidden = "Cannot view the ontology (403): check the API key user's permissions on the project"

const (
	selectionNotFound = "Selection not found (404): the handle belongs to another project, its retention period (90 days) has passed, or the API key user is not a member of the project"
	selectionNotReady = "The selection is not ready yet (409): check its status with aidf selection get"
)

const (
	bulkReadForbidden = "No permission to view batch jobs or selections (403): the API key user needs data.access.all on the project"
	batchJobNotFound  = "Batch job not found (404): it belongs to another project, its retention period (90 days after finishing) has passed, or the API key user is not a member of the project"
)

const (
	categoryWriteForbidden = "No permission to change categories (403): the API key user needs flow.edit_run on the project"
	categoryNotFound       = "Category not found (404): it may already have been deleted, or the API key user is not a member of the project"
)

const (
	nodeOutputBadRequest = "Invalid output query (400): flow_id and run_id must be UUIDs; node_id and output names must be alphanumerics, _, . or - up to 160 chars"
	runOutputsNotFound   = "Run record not found (404): the flow or run does not exist, the API key user is not a member of the flow's project, or the run belongs to another flow. Non-admins only see their own runs, and running runs have no record yet"
)

// expiredSuffix appends the expiry time to the message. Used only for RFC 3339 times so server body text is never copied.
func expiredSuffix(v string) string {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return ""
	}
	return ", expired " + t.UTC().Format(time.RFC3339)
}

const (
	testRunForbidden = "No permission to test-run the flow (403): the API key user needs flow.edit_run on the project"
	testRunNotFound  = "Test run not found (404): the flow does not exist, the API key user is not a member of the flow's project, the run belongs to another flow, or the test document was rerun by another run and cannot be found by this run id"
)

// applyRouteText replaces the status message with the route message.
func applyRouteText(e *APIError) {
	t, ok := routeTexts[e.Op]
	if !ok {
		if t, ok = workflowRoutes[e.Op]; !ok {
			return
		}
		if t.badGateway == "" {
			t.badGateway = bridgeFailed
		}
	}
	if msg := t.codes[e.Code]; e.Code != "" && msg != "" {
		e.Message = msg
		return
	}
	msg := map[int]string{
		http.StatusBadRequest: t.badRequest,
		http.StatusForbidden:  t.forbidden,
		http.StatusNotFound:   t.notFound,
		http.StatusConflict:   t.conflict,
		http.StatusBadGateway: t.badGateway,
	}[e.Status]
	if msg != "" {
		e.Message = msg
	}
}

// projectScoped reports whether op is under /projects/{id}, where the server answers a missing project, a project the key
// owner is not a member of, and a malformed id with the same 404, and 403 only for a member who lacks permission.
func projectScoped(op string) bool {
	return strings.Contains(op, " /projects/{id}")
}

// statusError is an error decided by status code alone. If the body errorCode is known, classifyHTTPError overrides the message.
func statusError(op string, status int) *APIError {
	switch {
	case status == http.StatusUnauthorized: // 401
		return &APIError{Status: status, Op: op, Message: "AIDF authentication failed (401): check the API key"}
	case status == http.StatusForbidden && projectScoped(op): // 403
		return &APIError{Status: status, Op: op, Message: "AIDF permission denied (403): the API key user lacks the required permission on the project (uploads and other admin actions need a project admin)"}
	case status == http.StatusForbidden: // 403
		return &APIError{Status: status, Op: op, Message: "AIDF permission denied (403): check that the API key user is an admin of the target project"}
	case status == http.StatusNotFound && projectScoped(op): // 404
		return &APIError{Status: status, Op: op, Message: "Not found (404): the project or the requested item does not exist, or the API key user is not a member of the project"}
	case status == http.StatusNotFound: // 404
		return &APIError{Status: status, Op: op, Message: "Document not found (404)"}
	case status == http.StatusConflict && op == opExportDocument: // 409 NOT_EXPORTABLE
		return &APIError{Status: status, Op: op, Message: "The result cannot be exported yet (409 NOT_EXPORTABLE)", NotExportable: true}
	case status == http.StatusConflict: // 409 — generic conflict on routes other than export
		// Do not set NotExportable. That flag is a control signal for the polling loop; setting it on unrelated
		// 409s such as folder deletion would be misread as "not retrievable yet → back to polling".
		return &APIError{Status: status, Op: op, Message: "The request conflicted (409): check the target's state"}
	case status == http.StatusRequestEntityTooLarge: // 413
		return &APIError{Status: status, Op: op, Message: "The file is too large (413): only files up to 100MB can be uploaded"}
	case status == http.StatusUnsupportedMediaType: // 415
		return &APIError{Status: status, Op: op, Message: "Unsupported file type (415)"}
	case status >= 300 && status < 400:
		return &APIError{Status: status, Op: op, Message: fmt.Sprintf("AIDF redirected to another address (%d) and it was not followed. Check the AIDF address (base_url) and server version", status)}
	case status >= 500:
		return &APIError{Status: status, Op: op, Message: fmt.Sprintf("AIDF transient error (%d): try again shortly", status), Retryable: true}
	default:
		return &APIError{Status: status, Op: op, Message: fmt.Sprintf("AIDF request failed: %s (status %d)", op, status)}
	}
}
