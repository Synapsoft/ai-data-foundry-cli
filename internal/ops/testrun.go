package ops

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// Test run statuses. The first two are in progress; the rest are terminal.
const (
	TestRunQueued        = "queued"
	TestRunRunning       = "running"
	TestRunSucceeded     = "succeeded"
	TestRunReviewPending = "review_pending"
	TestRunFailed        = "failed"
	TestRunCancelled     = "cancelled"
)

// testRunTerminal tells whether a status is terminal. Statuses not in the table have no key.
var testRunTerminal = map[string]bool{
	TestRunQueued:        false,
	TestRunRunning:       false,
	TestRunSucceeded:     true,
	TestRunReviewPending: true,
	TestRunFailed:        true,
	TestRunCancelled:     true,
}

// IsTestRunTerminal reports whether the test run has finished. The trace is complete only after it finishes.
func IsTestRunTerminal(status string) bool { return testRunTerminal[status] }

// TestRunSource is the input for a test run. Set exactly one of Path and DocumentUUID.
type TestRunSource struct {
	Path         string
	DocumentUUID string
}

// ErrTestRunSource means both or neither of a file and an existing document were given.
var ErrTestRunSource = errors.New("specify exactly one of a file path and an existing document (document_uuid)")

// Validate checks that exactly one input was given and that the document uuid is safe in a path.
// File path validation gives different hints depending on where it runs, so adapters do it separately with ValidateUploadPath.
func (s TestRunSource) Validate() error {
	if (s.Path == "") == (s.DocumentUUID == "") {
		return ErrTestRunSource
	}
	if s.DocumentUUID != "" {
		return ValidateDocumentUUID(s.DocumentUUID)
	}
	return nil
}

// StartTestRun starts a test run of the flow. Production documents, webhooks, and automatic runs are unaffected.
// Starting is not retried: resending would create another test document in the server's test folder ("테스트").
func StartTestRun(ctx context.Context, client *api.Client, flowID string, src TestRunSource) (*api.TestRun, error) {
	if err := src.Validate(); err != nil {
		return nil, err
	}
	if src.Path != "" {
		return client.StartTestRunFile(ctx, flowID, src.Path)
	}
	return client.StartTestRunDocument(ctx, flowID, src.DocumentUUID)
}

// TestRunWait is the result of WaitTestRun. If TimedOut, Run is the last status seen;
// if no status was ever seen, only RunID and FlowID are set. Keep waiting with this run id.
type TestRunWait struct {
	Run               api.TestRun
	TimedOut          bool
	TransientFailures int // if TimedOut was caused by consecutive transient failures (5xx), their count; otherwise 0
}

// WaitTestRun polls status until the test run finishes, with the same rules as Wait (exponential backoff, deadline,
// consecutive 5xx cap). A terminal status is returned as a result whether it succeeded or failed. A timeout is also
// a TimedOut result, not an error. A status not in the table is an error instead of waiting forever. If timeout<=0, cfg.PollTimeout is used.
func WaitTestRun(ctx context.Context, client *api.Client, cfg *config.Config, flowID, runID string, timeout time.Duration) (TestRunWait, error) {
	p := newPoller(client, cfg, runID, timeout)
	last := TestRunWait{Run: api.TestRun{RunID: runID, FlowID: flowID}}
	for {
		run, err := client.GetTestRun(ctx, flowID, runID)
		switch {
		case err != nil && !api.IsRetryable(err):
			return TestRunWait{}, err
		case err != nil:
			p.transient++
			if cfg.MaxRetries > 0 && p.transient > cfg.MaxRetries {
				last.TimedOut, last.TransientFailures = true, p.transient
				return last, nil
			}
		default:
			p.transient = 0
			last.Run = *run
			terminal, known := testRunTerminal[run.Status]
			if !known {
				return TestRunWait{}, fmt.Errorf("unknown test run status (status=%q, run id %s); stopping", run.Status, runID)
			}
			if terminal {
				return last, nil
			}
		}
		done, err := p.pause(ctx)
		if err != nil {
			return TestRunWait{}, err
		}
		if done {
			last.TimedOut = true
			return last, nil
		}
	}
}
