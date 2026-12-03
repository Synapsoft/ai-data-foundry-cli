package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/archive"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

const maxPollInterval = 60 * time.Second

// ErrNoActiveFlow means nothing was run because the project has no active flow.
// The CLI detects it with errors.Is and adds its own hint (aidf flow use) and exit code.
var ErrNoActiveFlow = errors.New("nothing was run because the project has no active parsing flow. Set an active flow in the AIDF console")

// Submit uploads the file, runs only that document via run-selected, and returns its document_uuid.
// A blockedReason becomes an error; sentCount==0 with nothing dispatched is checked against status to detect a missing active flow.
func Submit(ctx context.Context, client *api.Client, projectID, path string) (string, error) {
	up, err := client.UploadDocument(ctx, projectID, path)
	if err != nil {
		return "", err
	}
	uuid := up.DocumentUUID
	// The uuid later names output_dir/<uuid>/, which retrieval deletes and recreates, so a server value is checked
	// like user input before anything runs.
	if err := ValidateDocumentUUID(uuid); err != nil {
		return "", fmt.Errorf("AIDF returned an unexpected upload response: %w", err)
	}

	run, err := client.RunSelected(ctx, projectID, api.ByDocumentIDs([]int64{up.DocumentID}))
	if err != nil {
		return "", err
	}
	switch run.BlockedReason {
	case "":
	case api.BlockedNoActiveFlow:
		return "", ErrNoActiveFlow
	default:
		return "", fmt.Errorf("AIDF blocked the run (%s). Check the project's flow status in the AIDF console", run.BlockedReason)
	}
	if run.SentCount == 0 && !slices.Contains(run.DispatchedDocumentIDs, up.DocumentID) {
		if err := classifyZeroSent(ctx, client, uuid); err != nil {
			return "", err
		}
	}
	return uuid, nil
}

// classifyZeroSent is called when run-selected returns sentCount==0 with nothing dispatched.
// It checks status to tell an auto-triggered run (PENDING) from a project with no active flow.
// Returning nil means continue polling. A transient status failure does not conclude "no flow";
// it defers to polling (the poll loop handles 5xx retries and timeouts).
func classifyZeroSent(ctx context.Context, client *api.Client, uuid string) error {
	st, serr := client.GetStatus(ctx, uuid)
	switch {
	case serr != nil:
		return nil // transient status failure — continue polling
	case ClassifyStatus(st) == StatusFailed:
		return fmt.Errorf("document processing failed (status=%s)", st)
	case statusProgressingOrDone(st):
		return nil // auto-triggered — continue polling
	default:
		// Not progressing and sentCount==0 → no active flow.
		// ⚠️ The status vocabulary is unverified; confirm it in the first end-to-end run.
		return ErrNoActiveFlow
	}
}

// poller holds polling progress for one document. It lives outside the loop so that returning to polling
// after an export 409 does not restart the deadline, interval, or consecutive failure count.
type poller struct {
	client    *api.Client
	cfg       *config.Config
	uuid      string
	deadline  time.Time
	interval  time.Duration
	transient int // consecutive transient (5xx) failures
}

func newPoller(client *api.Client, cfg *config.Config, uuid string, timeout time.Duration) *poller {
	if timeout <= 0 {
		timeout = cfg.PollTimeout
	}
	interval := cfg.PollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &poller{client: client, cfg: cfg, uuid: uuid, deadline: time.Now().Add(timeout), interval: interval}
}

func (p *poller) timedOut() Result {
	return Result{DocumentUUID: p.uuid, Outcome: OutcomeTimedOut}
}

// untilTerminal polls status until the document completes, waits for review, or the deadline passes.
// Completion yields OutcomeSucceeded without Files. Failed and unknown states are errors.
func (p *poller) untilTerminal(ctx context.Context) (Result, error) {
	for {
		st, err := p.client.GetStatus(ctx, p.uuid)
		switch {
		case err != nil && !api.IsRetryable(err):
			return Result{}, err
		case err != nil:
			// Returning a hard error would lose the document_uuid and make later retrieval impossible,
			// so once consecutive transient failures exceed the limit, end like a timeout with a result that carries the uuid.
			p.transient++
			if p.cfg.MaxRetries > 0 && p.transient > p.cfg.MaxRetries {
				r := p.timedOut()
				r.TransientFailures = p.transient
				return r, nil
			}
		default:
			p.transient = 0
			switch ClassifyStatus(st) {
			case StatusSucceeded:
				return Result{DocumentUUID: p.uuid, Outcome: OutcomeSucceeded, Status: st}, nil
			case StatusReviewPending:
				return Result{DocumentUUID: p.uuid, Outcome: OutcomeReviewPending, Status: st}, nil
			case StatusFailed:
				return Result{}, fmt.Errorf("document processing failed (status=%s). Check whether processing was stopped or credits ran out", st)
			case StatusInProgress:
			default: // StatusUnknown — fail instead of waiting forever
				return Result{}, fmt.Errorf("unknown processing status (status=%q); stopping", st)
			}
		}
		done, err := p.pause(ctx)
		if err != nil {
			return Result{}, err
		}
		if done {
			return p.timedOut(), nil
		}
	}
}

// pause passes the deadline gate, sleeps one interval, and grows the interval. Shared by in-progress, transient 5xx, and 409 returns.
func (p *poller) pause(ctx context.Context) (deadlinePassed bool, err error) {
	if !time.Now().Before(p.deadline) {
		return true, nil
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(p.interval):
	}
	p.interval = min(p.interval*2, maxPollInterval)
	return false, nil
}

// Wait polls status with exponential backoff and returns completed, awaiting review, or timed out. It does not download results.
// If timeout<=0, cfg.PollTimeout is used.
func Wait(ctx context.Context, client *api.Client, cfg *config.Config, uuid string, timeout time.Duration) (Result, error) {
	return newPoller(client, cfg, uuid, timeout).untilTerminal(ctx)
}

// Retriever fetches a completed document's results and returns file paths. ctx carries the polling deadline.
// Returning a 409 (api.IsNotExportable) unchanged makes PollAndRetrieveWith go back to polling.
type Retriever func(ctx context.Context) ([]string, error)

// PollAndRetrieve extracts the export under outputDir/<uuid>/ on completion and returns the paths (used by MCP).
func PollAndRetrieve(ctx context.Context, client *api.Client, cfg *config.Config, uuid, outputDir string, timeout time.Duration) (Result, error) {
	return PollAndRetrieveWith(ctx, client, cfg, uuid, timeout, func(ctx context.Context) ([]string, error) {
		return retrieveResult(ctx, client, uuid, outputDir, cfg.MaxResultBytes)
	})
}

// PollAndRetrieveWith polls with the same rules as Wait and fetches results with retrieve on completion.
// Returns to polling after an export 409 (NOT_EXPORTABLE) share the same deadline, which prevents infinite loops.
// Timeouts and review waits are returned as a Result carrying the uuid, not as errors.
func PollAndRetrieveWith(ctx context.Context, client *api.Client, cfg *config.Config, uuid string, timeout time.Duration, retrieve Retriever) (Result, error) {
	p := newPoller(client, cfg, uuid, timeout)
	for {
		r, err := p.untilTerminal(ctx)
		if err != nil || r.Outcome != OutcomeSucceeded {
			return r, err
		}
		// Bind result retrieval to the overall polling deadline so a body stall after 200 cannot hang.
		exportCtx, cancel := context.WithDeadline(ctx, p.deadline)
		files, eerr := retrieve(exportCtx)
		cancel()
		switch {
		case eerr == nil:
			r.Files = files
			return r, nil
		case api.IsNotExportable(eerr):
		case errors.Is(eerr, context.DeadlineExceeded):
			return p.timedOut(), nil // export cut off by the job deadline → return a result (not an error)
		default:
			return Result{}, eerr
		}
		done, err := p.pause(ctx)
		if err != nil {
			return Result{}, err
		}
		if done {
			return p.timedOut(), nil
		}
	}
}

// retrieveResult runs export → extract → list of absolute paths.
// Shared by the parse_file completion path and check_result. A 409 (NotExportable) propagates unchanged
// so the caller can branch to polling again (parse_file) or "still processing" (check_result).
// The caller passes ctx with the overall job deadline so an export body stall cannot
// wait forever. maxBytes caps both download and extraction.
// export (slow network) runs outside the lock; writing dest runs inside the uuid lock to serialize concurrent retrievals.
func retrieveResult(ctx context.Context, client *api.Client, uuid, outputDir string, maxBytes int64) ([]string, error) {
	// dest below is removed and recreated, so uuid must be a real UUID (never "..", "." or ".git").
	if err := ValidateDocumentUUID(uuid); err != nil {
		return nil, err
	}
	tmpZip, err := os.CreateTemp("", "aidf-export-*.zip")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary ZIP file: %w", err)
	}
	defer func() { _ = os.Remove(tmpZip.Name()) }() // always remove the temporary ZIP (prevents leaks)
	if err := client.ExportDocumentTo(ctx, uuid, tmpZip, maxBytes); err != nil {
		_ = tmpZip.Close()
		return nil, err
	}
	if err := tmpZip.Close(); err != nil {
		return nil, fmt.Errorf("failed to write temporary ZIP file: %w", err)
	}
	dest := filepath.Join(outputDir, uuid)

	unlock := resultLocks.lock(uuid)
	defer unlock()

	// Recreate dest inside the lock: prevents mixing with earlier results on concurrent retrieval, refreshes mtime, and removes partial files.
	if err := os.RemoveAll(dest); err != nil {
		return nil, fmt.Errorf("failed to clean up previous result directory: %w", err)
	}
	if err := makeResultDir(dest); err != nil {
		return nil, err
	}
	// AIDF export nests text_results.zip and image_results.zip inside the ZIP. Extracting only one level
	// would return ZIP paths the agent cannot Read, so extract the inner archives too, like aidf result.
	files, err := archive.ExtractNested(tmpZip.Name(), dest, maxBytes)
	if err != nil {
		_ = os.RemoveAll(dest) // remove partial files on failure (e.g. zip-bomb blocked)
		return nil, err
	}
	return files, nil
}
