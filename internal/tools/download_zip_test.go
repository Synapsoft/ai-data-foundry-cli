package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// download_zip(kind=originals, folder_ids=[10]) returns the output_dir/<uuid>/originals.zip path
// and does not extract the file.
func TestDownloadZipToolSavesWithoutExtracting(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {body: "PK\x03\x04zip-bytes"},
	})
	cfg.MaxResultBytes = 1 << 20

	_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "originals",
		FolderIDs: []int64{10},
	})
	if err != nil {
		t.Fatalf("download_zip: %v", err)
	}
	if filepath.Base(out.ZipPath) != "originals.zip" {
		t.Errorf("file name mismatch: %q", out.ZipPath)
	}
	if filepath.Dir(filepath.Dir(out.ZipPath)) != cfg.OutputDir {
		t.Errorf("save location is not output_dir/<uuid>/: %q", out.ZipPath)
	}
	// The directory name must be a UUID to fall under TTL cleanup (uuidDirPattern).
	if !ops.IsResultDirName(filepath.Base(filepath.Dir(out.ZipPath))) {
		t.Errorf("result directory name is not a UUID: %q", out.ZipPath)
	}
	b, rerr := os.ReadFile(out.ZipPath)
	if rerr != nil {
		t.Fatalf("read saved ZIP: %v", rerr)
	}
	if string(b) != "PK\x03\x04zip-bytes" {
		t.Errorf("saved content mismatch: %q", b)
	}
	// Not extracted, so the directory must hold only the ZIP and the aidf marker (which makes TTL cleanup cover it).
	entries, _ := os.ReadDir(filepath.Dir(out.ZipPath))
	if len(entries) != 2 {
		t.Errorf("the ZIP was extracted (%d entries)", len(entries))
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(out.ZipPath), ops.ResultDirMarker)); err != nil {
		t.Errorf("the result directory has no aidf marker: %v", err)
	}

	c := f.seen(route("POST", "/api/v1/projects/Abc123/documents/originals-zip"))
	if c == nil {
		t.Fatal("the originals-zip route was not called")
	}
	var sent struct {
		DocumentIDs []int64 `json:"documentIds"`
		FolderIDs   []int64 `json:"folderIds"`
	}
	if err := json.Unmarshal([]byte(c.body), &sent); err != nil {
		t.Fatalf("parse body: %v (%s)", err, c.body)
	}
	if len(sent.FolderIDs) != 1 || sent.FolderIDs[0] != 10 || len(sent.DocumentIDs) != 0 {
		t.Errorf("body mismatch: %s", c.body)
	}
}

func TestDownloadZipToolResultsKind(t *testing.T) {
	f, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/results-zip"): {body: "PK\x03\x04zip"},
	})
	cfg.MaxResultBytes = 1 << 20

	_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:        "results",
		DocumentIDs: []int64{1, 2},
	})
	if err != nil {
		t.Fatalf("download_zip(results): %v", err)
	}
	if filepath.Base(out.ZipPath) != "results.zip" {
		t.Errorf("file name mismatch: %q", out.ZipPath)
	}
	if f.seen(route("POST", "/api/v1/projects/Abc123/documents/results-zip")) == nil {
		t.Error("the results-zip route was not called")
	}
}

func TestDownloadZipToolAnalysisKind(t *testing.T) {
	f, client, cfg := opsFake(t, ticketRoutes("analysis", opsRoute{body: "PK\x03\x04zip", contentType: "application/zip"}))
	cfg.MaxResultBytes = 1 << 20

	_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "analysis",
		FolderIDs: []int64{7},
	})
	if err != nil {
		t.Fatalf("download_zip(analysis): %v", err)
	}
	if filepath.Base(out.ZipPath) != "analysis.zip" || out.Kind != "analysis" {
		t.Errorf("result mismatch: path=%q kind=%q", out.ZipPath, out.Kind)
	}
	if f.seen(route("GET", "/api/v1/projects/Abc123/documents/analysis-zip/tk1")) == nil {
		t.Error("the analysis-zip ticket was not redeemed")
	}
}

// ticketRoutes answers POST {kind}-zip with a ticket (as AIDF does, JSON) and GET {kind}-zip/tk1 with get.
func ticketRoutes(kind string, get opsRoute) map[string]opsRoute {
	base := "/api/v1/projects/Abc123/documents/" + kind + "-zip"
	return map[string]opsRoute{
		route("POST", base):       {status: http.StatusCreated, body: `{"ticket":"tk1"}`, contentType: "application/json; charset=utf-8"},
		route("GET", base+"/tk1"): get,
	}
}

// Current AIDF: POST returns a ticket and the ZIP comes from GET {kind}-zip/{ticket}.
func TestDownloadZipToolRedeemsTicket(t *testing.T) {
	f, client, cfg := opsFake(t, ticketRoutes("results", opsRoute{body: "PK\x03\x04zip", contentType: "application/zip"}))
	cfg.MaxResultBytes = 1 << 20

	_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:        "results",
		DocumentIDs: []int64{1},
	})
	if err != nil {
		t.Fatalf("download_zip: %v", err)
	}
	if b, _ := os.ReadFile(out.ZipPath); string(b) != "PK\x03\x04zip" {
		t.Errorf("saved content mismatch: %q", b)
	}
	if f.seen(route("GET", "/api/v1/projects/Abc123/documents/results-zip/tk1")) == nil {
		t.Error("the ticket was not redeemed")
	}
}

// A ticket rejected on GET (expired or used) fails with guidance to run the download again.
func TestDownloadZipToolExpiredTicket(t *testing.T) {
	_, client, cfg := opsFake(t, ticketRoutes("originals", opsRoute{status: http.StatusNotFound, body: `{}`, contentType: "application/json"}))
	cfg.MaxResultBytes = 1 << 20

	_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "originals",
		FolderIDs: []int64{10},
	})
	if err == nil || !strings.Contains(err.Error(), "expired or was already used") {
		t.Fatalf("want an expired-ticket error, got %v", err)
	}
}

// A ZIP over the cap is aborted and leaves no partial file.
func TestDownloadZipToolOversizeLeavesNoPartialFile(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {body: strings.Repeat("x", 4096)},
	})
	cfg.MaxResultBytes = 16

	_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "originals",
		FolderIDs: []int64{10},
	})
	if err == nil {
		t.Fatal("expected an error over the cap, got nil")
	}
	entries, rerr := os.ReadDir(cfg.OutputDir)
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("read output_dir: %v", rerr)
	}
	if len(entries) != 0 {
		t.Errorf("a partial result directory was left: %+v", entries)
	}
}

func TestDownloadZipToolValidatesInput(t *testing.T) {
	_, client, cfg := opsFake(t, nil)
	h := downloadZipHandler(client, cfg)
	cases := map[string]DownloadZipInput{
		"missing kind":         {FolderIDs: []int64{1}},
		"kind typo":            {Kind: "original", FolderIDs: []int64{1}},
		"no selection":         {Kind: "originals"},
		"negative document id": {Kind: "originals", DocumentIDs: []int64{-1}},
		"zero folder id":       {Kind: "originals", FolderIDs: []int64{0}},
	}
	for name, in := range cases {
		if _, _, err := h(context.Background(), nil, in); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

// Even on save failures and error paths, AIDF is called only after validation passes.
func TestDownloadZipToolInvalidInputSendsNoRequest(t *testing.T) {
	f, client, cfg := opsFake(t, nil)
	if _, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{Kind: "originals"}); err == nil {
		t.Fatal("expected an error for an empty selection, got nil")
	}
	if f.opsCallCount() != 0 {
		t.Errorf("validation failed but AIDF was called (%d times)", f.opsCallCount())
	}
}

// A body stall (transfer stops after the 200 headers) must end in a finite error, not wait forever.
// api.Client sets no global http.Client.Timeout and the server root ctx has no deadline, so
// if the tool does not set this deadline the whole stdio session hangs.
func TestDownloadZipToolStalledBodyFailsWithinLimit(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {
			body:  "PK\x03\x04zip-bytes",
			delay: 3 * time.Second,
		},
	})
	cfg.MaxResultBytes = 1 << 20
	cfg.ZipTimeout = 100 * time.Millisecond

	start := time.Now()
	_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "originals",
		FolderIDs: []int64{10},
	})
	if err == nil {
		t.Fatal("expected an error on a body stall, got nil")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("no deadline was applied (waited %v)", elapsed)
	}
	if !strings.Contains(err.Error(), "time limit") {
		t.Errorf("no message about exceeding the time limit: %v", err)
	}
	// No partial file or directory from the cut transfer may remain.
	entries, rerr := os.ReadDir(cfg.OutputDir)
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("read output_dir: %v", rerr)
	}
	if len(entries) != 0 {
		t.Errorf("a partial result directory was left after the stall: %+v", entries)
	}
}

// The timeout_seconds input takes precedence over the configured default (AIDF_ZIP_TIMEOUT).
func TestDownloadZipToolTimeoutSecondsOverridesConfig(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {
			body:  "PK\x03\x04zip-bytes",
			delay: 3 * time.Second,
		},
	})
	cfg.MaxResultBytes = 1 << 20
	cfg.ZipTimeout = time.Hour // by configuration alone it would not be cut

	start := time.Now()
	_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:           "originals",
		FolderIDs:      []int64{10},
		TimeoutSeconds: 1,
	})
	if err == nil {
		t.Fatal("expected an error with timeout_seconds=1, got nil")
	}
	if elapsed := time.Since(start); elapsed > 2500*time.Millisecond {
		t.Errorf("timeout_seconds was ignored (waited %v)", elapsed)
	}
}

// A result directory being written must survive a concurrent TTL cleanup sweep.
// If download_zip did not take resultLocks, ops.CleanupExpired would delete the directory mid-transfer and
// the handler would keep writing to a deleted fd, reporting a zip_path that does not exist as success.
func TestDownloadZipToolActiveDirSurvivesConcurrentCleanup(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {
			body:  "PK\x03\x04zip-bytes",
			delay: 300 * time.Millisecond,
		},
	})
	cfg.MaxResultBytes = 1 << 20

	type result struct {
		out DownloadZipOutput
		err error
	}
	done := make(chan result, 1)
	go func() {
		_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
			Kind:      "originals",
			FolderIDs: []int64{10},
		})
		done <- result{out, err}
	}()

	// After the in-transfer directory appears, run the cleaner as if the TTL had already passed.
	waitForResultDir(t, cfg.OutputDir)
	ops.CleanupExpired(cfg.OutputDir, time.Nanosecond)

	r := <-done
	if r.err != nil {
		t.Fatalf("download_zip failed during concurrent cleanup: %v", r.err)
	}
	b, rerr := os.ReadFile(r.out.ZipPath)
	if rerr != nil {
		t.Fatalf("the in-transfer directory was deleted by the cleaner: %v", rerr)
	}
	if string(b) != "PK\x03\x04zip-bytes" {
		t.Errorf("saved content mismatch: %q", b)
	}
}

// waitForResultDir waits until a uuid result directory appears in outputDir.
func waitForResultDir(t *testing.T, outputDir string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(outputDir)
		for _, e := range entries {
			if e.IsDir() && ops.IsResultDirName(e.Name()) {
				return e.Name()
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the in-transfer result directory never appeared")
	return ""
}

// Even with 200, a body that is not a ZIP (soft-gate permission denial JSON, gateway HTML) must not be reported as success.
func TestDownloadZipToolRejectsNonZipBody(t *testing.T) {
	// A body starting with '{' is read as a download ticket answer, so a soft-gate denial is reported as a
	// permission error; anything else is taken as a ZIP and fails the signature check.
	cases := map[string]struct{ body, want string }{
		"soft-gate permission denial JSON": {`{"dataAccessDenied":true}`, "do not have access"},
		"gateway HTML":                     {"<html><body>502 Bad Gateway</body></html>", "non-ZIP response"},
		"empty body":                       {"", "non-ZIP response"},
		"too short body":                   {"PK", "non-ZIP response"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, client, cfg := opsFake(t, map[string]opsRoute{
				route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {body: tc.body},
			})
			cfg.MaxResultBytes = 1 << 20

			_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
				Kind:      "originals",
				FolderIDs: []int64{10},
			})
			if err == nil {
				t.Fatal("expected an error for a non-ZIP response, got nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q in the message: %v", tc.want, err)
			}
			entries, rerr := os.ReadDir(cfg.OutputDir)
			if rerr != nil && !os.IsNotExist(rerr) {
				t.Fatalf("read output_dir: %v", rerr)
			}
			if len(entries) != 0 {
				t.Errorf("a partial file from the non-ZIP response was left: %+v", entries)
			}
		})
	}
}

// An empty archive with no entries (only the EOCD signature) is accepted: the selection was just empty.
func TestDownloadZipToolAcceptsEmptyArchive(t *testing.T) {
	_, client, cfg := opsFake(t, map[string]opsRoute{
		route("POST", "/api/v1/projects/Abc123/documents/originals-zip"): {
			body: "PK\x05\x06" + strings.Repeat("\x00", 18),
		},
	})
	cfg.MaxResultBytes = 1 << 20

	_, out, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:      "originals",
		FolderIDs: []int64{10},
	})
	if err != nil {
		t.Fatalf("an empty ZIP must be handled normally: %v", err)
	}
	if _, serr := os.Stat(out.ZipPath); serr != nil {
		t.Errorf("the empty ZIP was not saved: %v", serr)
	}
}

// When every selected document is left out, AIDF answers the ticket download with 204. That is reported as "nothing to download",
// not as a non-ZIP response (permission denial), and no file or result directory is left behind.
// Choosing only documents awaiting review with kind=results is the common case.
func TestDownloadZipToolEmptySelectionReportsNothingToDownload(t *testing.T) {
	_, client, cfg := opsFake(t, ticketRoutes("results", opsRoute{status: http.StatusNoContent}))
	cfg.MaxResultBytes = 1 << 20

	_, _, err := downloadZipHandler(client, cfg)(context.Background(), nil, DownloadZipInput{
		Kind:        "results",
		DocumentIDs: []int64{1},
	})
	if !errors.Is(err, api.ErrEmptyZip) {
		t.Fatalf("expected ErrEmptyZip, got %v", err)
	}
	if strings.Contains(err.Error(), "non-ZIP response") || !strings.Contains(err.Error(), "analysis") {
		t.Errorf("should point documents awaiting review to analysis: %v", err)
	}
	entries, rerr := os.ReadDir(cfg.OutputDir)
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("read output_dir: %v", rerr)
	}
	if len(entries) != 0 {
		t.Errorf("no file or directory should be left on 204: %+v", entries)
	}
}
