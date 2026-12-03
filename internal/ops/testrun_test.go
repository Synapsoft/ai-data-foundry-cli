package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// testRunServer returns seq in order for status queries (repeating the last value). Numeric items respond with that status code.
type testRunServer struct {
	mu    sync.Mutex
	seq   []string
	calls int
}

func (s *testRunServer) client(t *testing.T) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		v := s.seq[min(s.calls, len(s.seq)-1)]
		s.calls++
		var code int
		if _, err := fmt.Sscanf(v, "%d", &code); err == nil {
			w.WriteHeader(code)
			return
		}
		fmt.Fprintf(w, `{"runId":"7c1d","flowId":"3f0c","status":%q,"document":{"documentUuid":"a91b","projectDocumentId":812,"name":"a.pdf"},"lastRunAt":null}`, v)
	}))
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "k", time.Second, false)
}

func testRunCfg(maxRetries int) *config.Config {
	return &config.Config{PollTimeout: 2 * time.Second, PollInterval: time.Millisecond, MaxRetries: maxRetries}
}

func TestWaitTestRunReturnsEveryTerminalState(t *testing.T) {
	for _, final := range []string{TestRunSucceeded, TestRunReviewPending, TestRunFailed, TestRunCancelled} {
		s := &testRunServer{seq: []string{TestRunQueued, TestRunRunning, final}}
		w, err := WaitTestRun(context.Background(), s.client(t), testRunCfg(5), "3f0c", "7c1d", 0)
		if err != nil {
			t.Fatalf("%s: a terminal status is a result, not an error: %v", final, err)
		}
		if w.TimedOut || w.Run.Status != final || w.Run.Document.DocumentUUID != "a91b" || s.calls != 3 {
			t.Errorf("%s: %+v calls=%d", final, w, s.calls)
		}
	}
}

func TestWaitTestRunTimeoutKeepsRunID(t *testing.T) {
	s := &testRunServer{seq: []string{TestRunRunning}}
	w, err := WaitTestRun(context.Background(), s.client(t), testRunCfg(5), "3f0c", "7c1d", 20*time.Millisecond)
	if err != nil {
		t.Fatalf("a timeout is not an error: %v", err)
	}
	if !w.TimedOut || w.Run.RunID != "7c1d" || w.Run.Status != TestRunRunning || w.TransientFailures != 0 {
		t.Errorf("timeout result: %+v", w)
	}
}

func TestWaitTestRunTransient5xx(t *testing.T) {
	s := &testRunServer{seq: []string{"503", "502", TestRunSucceeded}}
	w, err := WaitTestRun(context.Background(), s.client(t), testRunCfg(5), "3f0c", "7c1d", 0)
	if err != nil || w.TimedOut || w.Run.Status != TestRunSucceeded {
		t.Fatalf("success after transient 5xx: %+v %v", w, err)
	}

	s = &testRunServer{seq: []string{"503"}}
	w, err = WaitTestRun(context.Background(), s.client(t), testRunCfg(1), "3f0c", "7c1d", 0)
	if err != nil {
		t.Fatalf("the consecutive 5xx cap is a result to keep waiting on, not an error: %v", err)
	}
	if !w.TimedOut || w.TransientFailures != 2 || w.Run.RunID != "7c1d" || w.Run.FlowID != "3f0c" {
		t.Errorf("consecutive 5xx result: %+v", w)
	}
}

func TestWaitTestRunStopsOnHardErrorAndUnknownStatus(t *testing.T) {
	s := &testRunServer{seq: []string{"404"}}
	if _, err := WaitTestRun(context.Background(), s.client(t), testRunCfg(5), "3f0c", "7c1d", 0); err == nil || s.calls != 1 {
		t.Errorf("404 is an immediate error: %v calls=%d", err, s.calls)
	}
	s = &testRunServer{seq: []string{"paused"}}
	if _, err := WaitTestRun(context.Background(), s.client(t), testRunCfg(5), "3f0c", "7c1d", 0); err == nil || !strings.Contains(err.Error(), "7c1d") {
		t.Errorf("an unknown status is an error carrying the run id: %v", err)
	}
}

func TestStartTestRunSourceValidation(t *testing.T) {
	s := &testRunServer{seq: []string{TestRunQueued}}
	c := s.client(t)
	for _, src := range []TestRunSource{{}, {Path: "a.pdf", DocumentUUID: "550e8400-e29b-41d4-a716-446655440000"}} {
		if _, err := StartTestRun(context.Background(), c, "3f0c", src); !errors.Is(err, ErrTestRunSource) {
			t.Errorf("%+v: %v", src, err)
		}
	}
	if _, err := StartTestRun(context.Background(), c, "3f0c", TestRunSource{DocumentUUID: "../x"}); err == nil {
		t.Error("a uuid that escapes the path must be rejected")
	}
	if s.calls != 0 {
		t.Errorf("invalid input is filtered before the request: %d", s.calls)
	}
}

// Starting is not resent even on 5xx: resending would create another test document in the server's test folder.
func TestStartTestRunIsNotRetried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, src := range []TestRunSource{{Path: path}, {DocumentUUID: "550e8400-e29b-41d4-a716-446655440000"}} {
		s := &testRunServer{seq: []string{"503"}}
		if _, err := StartTestRun(context.Background(), s.client(t), "3f0c", src); !api.IsRetryable(err) {
			t.Fatalf("%+v: expected a 503 error: %v", src, err)
		}
		if s.calls != 1 {
			t.Errorf("%+v: the start request is sent only once: %d", src, s.calls)
		}
	}
}
