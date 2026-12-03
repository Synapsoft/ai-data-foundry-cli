package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// Real RFC-4122 UUIDs for test fixtures (result directory name = AIDF document_uuid).
const (
	uuidA = "550e8400-e29b-41d4-a716-446655440000"
	uuidC = "6ba7b811-9dad-11d1-80b4-00c04fd430c8"
)

// mkOldDir creates a name directory under parent and sets its mtime age into the past.
func mkOldDir(t *testing.T, parent, name string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(parent, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-age)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckResultTriggersCleanup(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := mkOldDir(t, out, uuidA, 48*time.Hour)
	// Only directories aidf created (with the marker) are cleaned up.
	if err := os.WriteFile(filepath.Join(stale, ops.ResultDirMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(stale, old, old)

	f := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "r.md", "ok")}
	client := f.start(t)
	cfg := fastCfg(out, 2*time.Second)
	cfg.ResultTTL = 24 * time.Hour // fastCfg does not set ResultTTL, so set it explicitly
	h := checkResultHandler(client, cfg)

	_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: uuidC})
	if err != nil {
		t.Fatalf("must proceed normally after cleanup: %v", err)
	}
	if res.Status != "succeeded" {
		t.Errorf("status=%q, want succeeded", res.Status)
	}
	if _, serr := os.Stat(stale); !os.IsNotExist(serr) {
		t.Errorf("expired directory was not cleaned up on handler entry")
	}
}
