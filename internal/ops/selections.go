package ops

import (
	"context"
	"fmt"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// SelectionWait is the result of WaitSelection. If TimedOut, Selection is the last status seen (building).
type SelectionWait struct {
	Selection api.Selection
	TimedOut  bool
}

// WaitSelection polls until the selection leaves building, with the same rules as Wait (exponential backoff, deadline,
// consecutive 5xx cap). ready and failed are returned as results; a timeout as a TimedOut result.
// An unknown status is an error instead of waiting forever. If timeout<=0, cfg.PollTimeout is used.
func WaitSelection(ctx context.Context, client *api.Client, cfg *config.Config, projectID, sid string, timeout time.Duration) (SelectionWait, error) {
	p := newPoller(client, cfg, sid, timeout)
	last := SelectionWait{Selection: api.Selection{ID: sid, Status: api.SelectionBuilding}}
	for {
		sel, err := client.GetSelection(ctx, projectID, sid)
		switch {
		case err != nil && !api.IsRetryable(err):
			return SelectionWait{}, err
		case err != nil:
			p.transient++
			if cfg.MaxRetries > 0 && p.transient > cfg.MaxRetries {
				last.TimedOut = true
				return last, nil
			}
		default:
			p.transient = 0
			last.Selection = *sel
			switch sel.Status {
			case api.SelectionReady, api.SelectionFailed:
				return last, nil
			case api.SelectionBuilding:
			default:
				return SelectionWait{}, fmt.Errorf("unknown selection status (status=%q, id %s); stopping", sel.Status, sid)
			}
		}
		done, err := p.pause(ctx)
		if err != nil {
			return SelectionWait{}, err
		}
		if done {
			last.TimedOut = true
			return last, nil
		}
	}
}
