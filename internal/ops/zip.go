package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// defaultZipTimeout is the last-resort value used when cfg.ZipTimeout is empty (zero-value Config).
// If a missing setting meant "no deadline", the infinite wait would come back,
// so 0 means this value, not unlimited. It matches the AIDF_ZIP_TIMEOUT default in config.Load.
const defaultZipTimeout = 30 * time.Minute

// ZipTimeout picks the ZIP transfer deadline from input, then config, then default. 0 or negative means "unset".
func ZipTimeout(cfg *config.Config, seconds int) time.Duration {
	if seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if cfg != nil && cfg.ZipTimeout > 0 {
		return cfg.ZipTimeout
	}
	return defaultZipTimeout
}

// ZipKind maps the input ZIP kind name to the client value and the saved file name.
func ZipKind(v string) (api.ZipKind, string, error) {
	switch v {
	case string(api.ZipOriginals):
		return api.ZipOriginals, "originals.zip", nil
	case string(api.ZipResults):
		return api.ZipResults, "results.zip", nil
	case string(api.ZipAnalysis):
		return api.ZipAnalysis, "analysis.zip", nil
	default:
		return "", "", fmt.Errorf("kind must be one of originals, results, analysis: %q", v)
	}
}

// ZipRequest is the input for a bulk ZIP download. The caller validates the selection (DocumentIDs, FolderIDs).
type ZipRequest struct {
	ProjectID   string
	Kind        api.ZipKind
	DocumentIDs []int64
	FolderIDs   []int64
	Timeout     time.Duration // deadline for the whole transfer. If <= 0, ZipTimeout(cfg, 0)

	// Used only by DownloadZip.
	FileName  string // file name to save under output_dir/<uuid>/
	OutputDir string // path normalized by ResolveOutputDir
}

// SaveZip atomically saves the originals, results or analysis ZIP of a set of documents and folders to path.
// On failure nothing is left at path; an existing file is replaced only on success.
// If the transfer hits the deadline, the returned error wraps context.DeadlineExceeded.
func SaveZip(ctx context.Context, client *api.Client, cfg *config.Config, req ZipRequest, path string) error {
	// Put a deadline on the whole transfer: api.Client sets no http.Client.Timeout so large transfers
	// are not tied to a short knob, and the MCP server root ctx is context.Background(), so no ancestor
	// sets a deadline. Without one, a body stall would consume the whole call.
	limit := req.Timeout
	if limit <= 0 {
		limit = ZipTimeout(cfg, 0)
	}
	zipCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// A 200 is not necessarily a ZIP: AIDF list endpoints return permission denial as a soft-gate 200
	// (`{"dataAccessDenied": true}`), and gateways can serve HTML error pages with 200.
	// Saving them as-is would report a JSON or HTML file named originals.zip as success, so check the signature.
	return writeAtomicChecked(path, func(w io.Writer) error {
		return client.DownloadZipTo(zipCtx, req.ProjectID, req.Kind, req.DocumentIDs, req.FolderIDs, w, cfg.MaxResultBytes)
	}, verifyZipSignature)
}

// DownloadZip saves the originals, results or analysis ZIP of a set of documents and folders to output_dir/<uuid>/ and returns the path.
// Folder ZIPs can be very large, so they are not extracted. The location output_dir/<uuid>/ matches
// parse_file results, so the existing TTL cleanup covers it.
func DownloadZip(ctx context.Context, client *api.Client, cfg *config.Config, req ZipRequest) (string, error) {
	// Clean up expired result directories (best-effort) before writing.
	CleanupExpired(req.OutputDir, cfg.ResultTTL)

	dirName, err := NewResultDirName()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(req.OutputDir, dirName)

	// Hold the uuid lock from directory creation until the transfer ends. CleanupExpired only tryLocks
	// the same lock before deleting, so this lock is the only guard against "deleting a directory being written" —
	// if a transfer outlasted AIDF_RESULT_TTL, a concurrent tool call's cleanup could delete the directory mid-transfer
	// and a nonexistent zip_path would be reported as success. dirName is a uuid created in this call,
	// so no one else contends for the key, and holding it through a long transfer blocks nobody.
	// The CleanupExpired sweep already finished outside (above) the lock — moving it inside would deadlock with itself.
	unlock := resultLocks.lock(dirName)
	defer unlock()

	if err := makeResultDir(dest); err != nil {
		return "", err
	}
	zipPath := filepath.Join(dest, req.FileName)
	// On failure, do not leave an empty uuid directory either. Only the directory just created is removed, so other results are untouched.
	if err := SaveZip(ctx, client, cfg, req, zipPath); err != nil {
		_ = os.RemoveAll(dest)
		return "", err
	}
	return zipPath, nil
}

// verifyZipSignature checks the first 4 bytes to confirm the saved file is a ZIP.
// PK\x03\x04 is a local file header, PK\x05\x06 is the EOCD of an empty archive with no entries
// (AIDF may return an empty ZIP for an empty selection, so accept it too).
func verifyZipSignature(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed to check saved ZIP: %w", err)
	}
	defer func() { _ = f.Close() }()

	var head [4]byte
	// io.ReadFull returns ErrUnexpectedEOF for fewer than 4 bytes — empty and truncated responses are caught here.
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return fmt.Errorf("AIDF returned a non-ZIP response (the body %s). It may be a permission denial or a server error; check the selection and project permissions", zipReadProblem(err))
	}
	if head != [4]byte{'P', 'K', 0x03, 0x04} && head != [4]byte{'P', 'K', 0x05, 0x06} {
		return fmt.Errorf("AIDF returned a non-ZIP response (no ZIP signature). It may be a permission denial (dataAccessDenied) or a server error page; check the selection and project permissions")
	}
	return nil
}

// zipReadProblem turns a read failure during the signature check into user-facing text.
func zipReadProblem(err error) string {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "is empty or too short"
	}
	return "could not be read: " + err.Error()
}
