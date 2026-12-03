package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testRunTimedOut is the status of a result that ended while waiting. This tool sets it; it is not a server status.
const testRunTimedOut = "timeout"

// TestRunInput is the test_run input.
type TestRunInput struct {
	FlowID         string `json:"flow_id" jsonschema:"Id of the flow to test. Runs the saved flow whether or not it is active"`
	Path           string `json:"path,omitempty" jsonschema:"Absolute path of a file to upload and test. Must be a path on the machine running the MCP server (the user's local computer); sandbox paths of files attached in chat (such as /mnt/user-data) are not accessible. Cannot be combined with document_uuid"`
	DocumentUUID   string `json:"document_uuid,omitempty" jsonschema:"Test with an existing document in the same project (a copy runs; the original is unchanged). Cannot be combined with path"`
	Wait           *bool  `json:"wait,omitempty" jsonschema:"Defaults to true (wait until it finishes). When false, only starts the run and returns run_id"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to wait (default AIDF_POLL_TIMEOUT)"`
}

// TestRunStatusInput is the test_run_status input.
type TestRunStatusInput struct {
	FlowID         string `json:"flow_id" jsonschema:"Flow id"`
	RunID          string `json:"run_id" jsonschema:"run_id returned by test_run"`
	Wait           bool   `json:"wait,omitempty" jsonschema:"When true, keep waiting until it finishes. By default checks once"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to wait (only when wait is true; default AIDF_POLL_TIMEOUT)"`
}

// StopTestRunInput is the stop_test_run input.
type StopTestRunInput struct {
	FlowID string `json:"flow_id" jsonschema:"Flow id"`
	RunID  string `json:"run_id" jsonschema:"run_id of the test run to stop"`
}

// TestRunOutput is the state of one test run. run_id equals the run record (trace) id.
type TestRunOutput struct {
	Common
	RunID             string              `json:"run_id" jsonschema:"Test run id. Use it as trace_id for get_trace and get_trace_nodes"`
	FlowID            string              `json:"flow_id"`
	Status            string              `json:"status" jsonschema:"One of queued, running, succeeded, review_pending, failed, cancelled. timeout if waiting ran out of time"`
	LastStatus        string              `json:"last_status,omitempty" jsonschema:"Last server status seen when status is timeout"`
	Document          api.TestRunDocument `json:"document" jsonschema:"The document the run uses, in the \"테스트\" (Test) folder (a copy when an existing document was chosen)"`
	LastRunAt         *string             `json:"last_run_at"`
	TransientFailures int                 `json:"transient_failures,omitempty" jsonschema:"When the timeout came from consecutive transient errors (5xx), how many there were"`
	Message           string              `json:"message"`
}

func testRunOutput(run api.TestRun) TestRunOutput {
	return TestRunOutput{RunID: run.RunID, FlowID: run.FlowID, Status: run.Status, Document: run.Document, LastRunAt: run.LastRunAt}
}

// waitedOutput turns a waited result into output. A timeout is not an error but a result carrying the run_id to keep waiting on.
func waitedOutput(w ops.TestRunWait) TestRunOutput {
	out := testRunOutput(w.Run)
	if !w.TimedOut {
		out.Message = testRunMessage(out)
		return out
	}
	out.LastStatus, out.Status, out.TransientFailures = out.Status, testRunTimedOut, w.TransientFailures
	out.Message = fmt.Sprintf("Not finished yet (run_id %s). Call test_run_status with run_id and wait=true to keep waiting. Until it finishes, the run record is missing or incomplete.", out.RunID)
	return out
}

// testRunMessage says what to do next for each status.
func testRunMessage(o TestRunOutput) string {
	trace := fmt.Sprintf("See per-stage status with get_trace(flow_id=%s, trace_id=%s) and per-stage results with get_trace_nodes. See the untruncated original outputs with list_node_outputs(flow_id=%s, run_id=%s).", o.FlowID, o.RunID, o.FlowID, o.RunID)
	switch o.Status {
	case ops.TestRunSucceeded:
		return "The test run finished (succeeded). " + trace
	case ops.TestRunFailed:
		return "The test run failed (failed). For the failed stage and error: " + trace
	case ops.TestRunReviewPending:
		return "The run ended at a review stage waiting for a person (review_pending). The run that continues after the review has a new run id. " + trace
	case ops.TestRunCancelled:
		return "The test run was stopped (cancelled). For the record up to the stop: " + trace
	default:
		return fmt.Sprintf("The test run is %s. Call test_run_status with run_id and wait=true to wait until it finishes.", o.Status)
	}
}

func timeoutArg(seconds int) (time.Duration, error) {
	if seconds < 0 {
		return 0, fmt.Errorf("timeout_seconds must be 0 or greater: %d", seconds)
	}
	return time.Duration(seconds) * time.Second, nil
}

func testRunHandler(client *api.Client, cfg *config.Config) opsHandler[TestRunInput, TestRunOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in TestRunInput) (*mcp.CallToolResult, TestRunOutput, error) {
		src := ops.TestRunSource{Path: in.Path, DocumentUUID: in.DocumentUUID}
		timeout, err := timeoutArg(in.TimeoutSeconds)
		if err = errors.Join(ops.ValidateID("flow_id", in.FlowID), src.Validate(), err); err != nil {
			return nil, TestRunOutput{}, err
		}
		if src.Path != "" {
			if err := validateUploadPath(src.Path); err != nil {
				return nil, TestRunOutput{}, err
			}
		}
		run, err := ops.StartTestRun(ctx, client, in.FlowID, src)
		if err != nil {
			return nil, TestRunOutput{}, err
		}
		if in.Wait != nil && !*in.Wait {
			out := testRunOutput(*run)
			out.Message = testRunMessage(out)
			return nil, out, nil
		}
		w, err := ops.WaitTestRun(ctx, client, cfg, in.FlowID, run.RunID, timeout)
		if err != nil {
			return nil, TestRunOutput{}, fmt.Errorf("failed while waiting for the test run (run_id %s): %w", run.RunID, err)
		}
		return nil, waitedOutput(w), nil
	}
}

func testRunStatusHandler(client *api.Client, cfg *config.Config) opsHandler[TestRunStatusInput, TestRunOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in TestRunStatusInput) (*mcp.CallToolResult, TestRunOutput, error) {
		timeout, err := timeoutArg(in.TimeoutSeconds)
		if err = errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateID("run_id", in.RunID), err); err != nil {
			return nil, TestRunOutput{}, err
		}
		if in.Wait {
			w, err := ops.WaitTestRun(ctx, client, cfg, in.FlowID, in.RunID, timeout)
			if err != nil {
				return nil, TestRunOutput{}, err
			}
			return nil, waitedOutput(w), nil
		}
		run, err := client.GetTestRun(ctx, in.FlowID, in.RunID)
		if err != nil {
			return nil, TestRunOutput{}, err
		}
		out := testRunOutput(*run)
		out.Message = testRunMessage(out)
		return nil, out, nil
	}
}

func stopTestRunHandler(client *api.Client) opsHandler[StopTestRunInput, TestRunOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in StopTestRunInput) (*mcp.CallToolResult, TestRunOutput, error) {
		if err := errors.Join(ops.ValidateID("flow_id", in.FlowID), ops.ValidateID("run_id", in.RunID)); err != nil {
			return nil, TestRunOutput{}, err
		}
		run, err := client.StopTestRun(ctx, in.FlowID, in.RunID)
		if err != nil {
			return nil, TestRunOutput{}, err
		}
		out := testRunOutput(*run)
		out.Message = testRunMessage(out)
		return nil, out, nil
	}
}

const testRunIsolation = "It does not affect production documents, webhooks or auto-run. The run uses a document in the project root \"테스트\" (Test) folder (a copy when an existing document is chosen), and that document is not deleted automatically. Credits are consumed as in a production run. The API key user needs the flow.edit_run permission."

// registerTestRunTools registers the flow test run tools.
func registerTestRunTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	set := func(o *TestRunOutput, n string) { o.UpdateNotice = n }

	mcp.AddTool(server, &mcp.Tool{
		Name: "test_run",
		Description: "Test-runs an edited flow with one file (path) or one existing document (document_uuid) and, by default, waits until it finishes. " + testRunIsolation + " " +
			"When done it returns status and run_id; pass run_id as trace_id to get_trace and get_trace_nodes to see per-stage results. " +
			"If waiting runs out of time, you get status=timeout and run_id rather than an error; call test_run_status with wait=true to keep waiting (calling test_run again creates another run). " +
			"path must be a file path on the machine running this MCP server (the user's local computer). Files attached in chat (sandbox paths such as /mnt/user-data) are not accessible, so ask the user for a local disk path. " +
			"Documents in folders with restricted visibility are rejected with TEST_RUN_SOURCE_RESTRICTED; upload that file via path to test it.",
	}, withUpdateNotice(testRunHandler(client, cfg), notice, set))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "test_run_status",
		Description: "Status of a test run (run_id). With wait=true it keeps waiting until it finishes (use it when test_run returned timeout). Finished states are succeeded, review_pending, failed and cancelled.",
	}, withUpdateNotice(testRunStatusHandler(client, cfg), notice, set))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "stop_test_run",
		Description: "Stops a queued or running test run. A run that already finished is left alone and its current state is returned.",
	}, withUpdateNotice(stopTestRunHandler(client), notice, set))
}
