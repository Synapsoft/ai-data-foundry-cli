package ops

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// selectionServer returns seq in order for single lookups (repeating the last value). Numeric items respond with that status code.
func selectionServer(t *testing.T, seq ...string) (*api.Client, *int) {
	t.Helper()
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/v1/projects/P1/selections/S1" {
			http.NotFound(w, r)
			return
		}
		v := seq[min(calls, len(seq)-1)]
		calls++
		var code int
		if _, err := fmt.Sscanf(v, "%d", &code); err == nil {
			w.WriteHeader(code)
			return
		}
		fmt.Fprintf(w, `{"id":"S1","status":%q,"totalCount":null,"statusCounts":null,"error":null,"createdAt":"c","readyAt":null,"expiresAt":"e"}`, v)
	}))
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "k", time.Second, false), &calls
}

func TestWaitSelectionStopsWhenBuildEnds(t *testing.T) {
	for _, final := range []string{api.SelectionReady, api.SelectionFailed} {
		cl, calls := selectionServer(t, "building", "503", "building", final)
		w, err := WaitSelection(context.Background(), cl, testRunCfg(5), "P1", "S1", 0)
		if err != nil || w.TimedOut || w.Selection.Status != final || *calls != 4 {
			t.Errorf("%s: %+v calls=%d err=%v", final, w, *calls, err)
		}
	}
}

func TestWaitSelectionTimeoutAndUnknownStatus(t *testing.T) {
	cl, _ := selectionServer(t, "building")
	w, err := WaitSelection(context.Background(), cl, testRunCfg(5), "P1", "S1", 20*time.Millisecond)
	if err != nil || !w.TimedOut || w.Selection.Status != api.SelectionBuilding || len(w.Selection.Raw) == 0 {
		t.Errorf("a timeout comes with the last status: %+v %v", w, err)
	}

	cl, _ = selectionServer(t, "exploded")
	if _, err := WaitSelection(context.Background(), cl, testRunCfg(5), "P1", "S1", 0); err == nil {
		t.Error("an unknown status must be an error")
	}

	cl, _ = selectionServer(t, "404")
	if _, err := WaitSelection(context.Background(), cl, testRunCfg(5), "P1", "S1", 0); err == nil {
		t.Error("404 must be an immediate error")
	}
}
