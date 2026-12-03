package tools

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestConcurrentRetrieveSameUUIDSerialized checks that concurrent check_result calls for the same uuid
// all get the same intact result (no torn files).
// Note: fakeAIDF.handler serializes every request with f.mu, so export itself is not parallel.
// What this test verifies is the serialization of the dest write race after export (outside lock → inside lock).
func TestConcurrentRetrieveSameUUIDSerialized(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{
		statusSeq: []string{"succeeded"},
		exportZip: zipWith(t, "report.md", "동시성 본문"),
	}
	client := f.start(t)
	cfg := fastCfg(out, 2*time.Second)

	const n = 8
	var wg sync.WaitGroup
	paths := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h := checkResultHandler(client, cfg)
			_, res, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b813-9dad-11d1-80b4-00c04fd430c8"})
			errs[i] = err
			if len(res.ResultFiles) == 1 {
				paths[i] = res.ResultFiles[0]
			}
		}(i)
	}
	wg.Wait()

	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d error: %v", i, errs[i])
		}
		if paths[i] == "" {
			t.Fatalf("goroutine %d: result_files missing", i)
		}
		if paths[i] != paths[0] {
			t.Errorf("goroutine %d path mismatch: %q vs %q", i, paths[i], paths[0])
		}
	}
	b, err := os.ReadFile(paths[0])
	if err != nil || string(b) != "동시성 본문" {
		t.Errorf("final file content mismatch (suspected tearing): %q (%v)", string(b), err)
	}
}

// TestRetrieveReplacesStaleFiles checks that on re-collection old result files are not mixed with the new result.
func TestRetrieveReplacesStaleFiles(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	// First: collect a ZIP containing old.md.
	f1 := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "old.md", "옛 결과")}
	c1 := f1.start(t)
	h1 := checkResultHandler(c1, fastCfg(out, 2*time.Second))
	if _, _, err := h1(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b816-9dad-11d1-80b4-00c04fd430c8"}); err != nil {
		t.Fatalf("first collection: %v", err)
	}
	// Second: collect a ZIP containing only new.md for the same uuid → old.md must not remain.
	f2 := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "new.md", "새 결과")}
	c2 := f2.start(t)
	h2 := checkResultHandler(c2, fastCfg(out, 2*time.Second))
	if _, _, err := h2(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b816-9dad-11d1-80b4-00c04fd430c8"}); err != nil {
		t.Fatalf("second collection: %v", err)
	}
	dest := filepath.Join(out, "6ba7b816-9dad-11d1-80b4-00c04fd430c8")
	if _, err := os.Stat(filepath.Join(dest, "old.md")); !os.IsNotExist(err) {
		t.Errorf("old file old.md remains after re-collection (mixed results)")
	}
	if _, err := os.Stat(filepath.Join(dest, "new.md")); err != nil {
		t.Errorf("new file new.md missing after re-collection: %v", err)
	}
}

// TestRetrieveLeavesNoTempZip checks that no temporary ZIP used for export streaming remains in
// OS temp after collection (success or failure); a leak-prevention invariant of disk streaming.
func TestRetrieveLeavesNoTempZip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp) // os.TempDir → tmp (default location of os.CreateTemp)
	out := filepath.Join(t.TempDir(), "r")

	// Success path.
	f := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "report.md", "본문")}
	h := checkResultHandler(f.start(t), fastCfg(out, 2*time.Second))
	if _, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b814-9dad-11d1-80b4-00c04fd430c8"}); err != nil {
		t.Fatalf("collection failed: %v", err)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Errorf("temp files left after the success path: %v (%v)", entries, err)
	}

	// Failure path (over the extraction cap): the temp ZIP must be cleaned up even on failure.
	f2 := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "big.txt", string(make([]byte, 5000)))}
	cfg := fastCfg(out, 2*time.Second)
	cfg.MaxResultBytes = 1000
	h2 := checkResultHandler(f2.start(t), cfg)
	if _, _, err := h2(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b815-9dad-11d1-80b4-00c04fd430c8"}); err == nil {
		t.Fatal("expected an error over the cap, got nil")
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Errorf("temp files left after the failure path: %v (%v)", entries, err)
	}
}

// TestRetrievePartialCleanupOnOversize checks that over the cap (zip-bomb protection) no partial files
// remain in dest.
func TestRetrievePartialCleanupOnOversize(t *testing.T) {
	out := filepath.Join(t.TempDir(), "r")
	f := &fakeAIDF{statusSeq: []string{"succeeded"}, exportZip: zipWith(t, "big.txt", string(make([]byte, 5000)))}
	client := f.start(t)
	cfg := fastCfg(out, 2*time.Second)
	cfg.MaxResultBytes = 1000 // extracting 5000 bytes > cap → blocked
	h := checkResultHandler(client, cfg)
	if _, _, err := h(context.Background(), nil, CheckResultInput{DocumentUUID: "6ba7b817-9dad-11d1-80b4-00c04fd430c8"}); err == nil {
		t.Fatal("expected an error over the cap, got nil")
	}
	dest := filepath.Join(out, "6ba7b817-9dad-11d1-80b4-00c04fd430c8")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("dest directory was not cleaned up after exceeding the cap: %v", err)
	}
}
