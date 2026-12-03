package ops

import (
	"context"
	"errors"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// ErrRetrieveTimeout means Check's result retrieval did not finish within cfg.PollTimeout.
// The returned error also wraps context.DeadlineExceeded. It is separate to distinguish it from the status-query deadline.
var ErrRetrieveTimeout = errors.New("result retrieval timed out")

// Check queries the status of a started job once (no polling).
// If complete, it exports and extracts, returning the same Result as a PollAndRetrieve completion (shared helper);
// otherwise it returns OutcomePending with the current status.
func Check(ctx context.Context, client *api.Client, cfg *config.Config, uuid, outputDir string) (Result, error) {
	st, err := client.GetStatus(ctx, uuid)
	if err != nil {
		return Result{}, err
	}

	switch ClassifyStatus(st) {
	case StatusSucceeded:
		// This is a single query, so put a PollTimeout-based deadline on the export retrieval.
		exportCtx, cancel := context.WithTimeout(ctx, cfg.PollTimeout)
		files, eerr := retrieveResult(exportCtx, client, uuid, outputDir, cfg.MaxResultBytes)
		cancel()
		switch {
		case eerr == nil:
			return Result{DocumentUUID: uuid, Outcome: OutcomeSucceeded, Status: st, Files: files}, nil
		case api.IsNotExportable(eerr):
			return Result{DocumentUUID: uuid, Outcome: OutcomeNotExportable, Status: st}, nil
		case errors.Is(eerr, context.DeadlineExceeded):
			return Result{}, fmt.Errorf("%w: %w", ErrRetrieveTimeout, eerr)
		default:
			return Result{}, eerr
		}
	case StatusFailed:
		return Result{}, fmt.Errorf("document processing failed (status=%s)", st)
	default:
		return Result{DocumentUUID: uuid, Outcome: OutcomePending, Status: st}, nil
	}
}
