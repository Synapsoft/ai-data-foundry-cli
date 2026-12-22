package cli

import (
	"net/http"
	"testing"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// A server 409 is a conflict (6) for every command. Only output_pending, which clears on retry, is 5.
func TestClassifyConflictExitCode(t *testing.T) {
	cases := []struct {
		err  *api.APIError
		code string
		exit int
	}{
		{&api.APIError{Status: http.StatusConflict, Op: "DELETE /categories/{key}", Message: "in use"}, "conflict", ExitConflict},
		{&api.APIError{Status: http.StatusConflict, Code: api.CodeRevisionConflict, Message: "stale"}, "revision_conflict", ExitConflict},
		{&api.APIError{Status: http.StatusConflict, Code: api.CodeFlowManual, Message: "manual"}, "flow_manual", ExitConflict},
		{&api.APIError{Status: http.StatusConflict, Code: api.CodeNodeOutputPending, Message: "pending"}, "output_pending", ExitTimeout},
		{&api.APIError{Status: http.StatusConflict, Code: api.CodeNoFinalResult, Message: "no result"}, "no_final_result", ExitConflict},
		{&api.APIError{Status: http.StatusInternalServerError, Message: "boom"}, "api_error", ExitError},
	}
	for _, c := range cases {
		if got := classify(c.err); got.Code != c.code || got.Exit != c.exit {
			t.Errorf("%+v: code=%s exit=%d", c.err, got.Code, got.Exit)
		}
	}
}
