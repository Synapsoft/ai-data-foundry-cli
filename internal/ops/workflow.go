package ops

import (
	"context"
	"errors"
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// ErrNoActiveFlowSet means no flow was chosen and the project has no active flow either.
var ErrNoActiveFlowSet = errors.New("the project has no active flow")

// ActiveFlowID is the project's active flow id. If none, ErrNoActiveFlowSet.
func ActiveFlowID(ctx context.Context, client *api.Client, projectID string) (string, error) {
	a, err := client.GetActiveFlow(ctx, projectID)
	if err != nil {
		return "", err
	}
	if a.ActiveFlowID == nil || *a.ActiveFlowID == "" {
		return "", ErrNoActiveFlowSet
	}
	return *a.ActiveFlowID, nil
}

// MaxTracePageSize caps one page of the trace list (same value as the server).
const MaxTracePageSize = 100

var traceStatuses = map[string]bool{"ok": true, "error": true, "unset": true}

// ValidateTraceQuery filters conditions the server would reject with 400. The server judges the time format.
func ValidateTraceQuery(q api.TraceQuery) error {
	switch {
	case q.Page < 0:
		return fmt.Errorf("page must be 1 or greater: %d", q.Page)
	case q.Size < 0 || q.Size > MaxTracePageSize:
		return fmt.Errorf("size must be 1-%d: %d", MaxTracePageSize, q.Size)
	case q.Status != "" && !traceStatuses[q.Status]:
		return fmt.Errorf("status must be one of ok, error, unset: %q", q.Status)
	}
	return nil
}
