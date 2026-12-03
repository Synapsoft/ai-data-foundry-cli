package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// outputSegmentPattern is the stage id and output name format AIDF accepts.
// The first character cannot be `.` and there are no separators, so it can be used as a directory name without escaping the path.
var outputSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,159}$`)

// NodeOutputRef points to one output. It matches the server storage key `{runId}/{nodeId}/{outputName}`.
type NodeOutputRef struct {
	FlowID, RunID, NodeID, OutputName string
}

// Validate checks values that go into URL paths and local directory names.
func (r NodeOutputRef) Validate() error {
	return errors.Join(
		ValidateID("flow_id", r.FlowID),
		ValidateID("run_id", r.RunID),
		validateOutputSegment("node_id", r.NodeID),
		validateOutputSegment("output_name", r.OutputName),
	)
}

func validateOutputSegment(kind, v string) error {
	if v == "" {
		return fmt.Errorf("%s is required", kind)
	}
	if !outputSegmentPattern.MatchString(v) {
		return fmt.Errorf("invalid %s format (letters, digits, _, ., - up to 160 characters; first character a letter, digit, or _): %q", kind, v)
	}
	return nil
}

// SavedNodeOutput is an output saved to disk.
type SavedNodeOutput struct {
	Ref         NodeOutputRef
	Path        string
	ContentType string
	SizeBytes   int64
}

// SaveNodeOutput writes one output to dir/<nodeId>/<outputName>/<file name>, replacing any file at that path.
// The file name is a cleaned version of the server's name; if unusable, the output name (.json for value outputs) is used.
// It downloads to a temp file in the same directory and renames it, so no partial file is left on failure.
// The caller sets the transfer deadline via ctx.
func SaveNodeOutput(ctx context.Context, client *api.Client, cfg *config.Config, ref NodeOutputRef, dir string) (SavedNodeOutput, error) {
	outDir := filepath.Join(dir, ref.NodeID, ref.OutputName)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return SavedNodeOutput{}, fmt.Errorf("failed to create output directory: %w", err)
	}
	saved, err := saveInto(ctx, client, cfg.MaxResultBytes, ref, outDir)
	if err != nil {
		// Remove only the empty directory created this time. If it holds other files, Remove fails and it stays.
		_ = os.Remove(outDir)
		_ = os.Remove(filepath.Dir(outDir))
		return SavedNodeOutput{}, err
	}
	return saved, nil
}

func saveInto(ctx context.Context, client *api.Client, maxBytes int64, ref NodeOutputRef, outDir string) (SavedNodeOutput, error) {
	f, err := os.CreateTemp(outDir, ".aidf-*.tmp")
	if err != nil {
		return SavedNodeOutput{}, fmt.Errorf("failed to create output file: %w", err)
	}
	tmp := f.Name()
	file, derr := client.DownloadNodeOutputTo(ctx, ref.FlowID, ref.RunID, ref.NodeID, ref.OutputName, f, maxBytes)
	cerr := f.Close()
	if derr == nil && cerr != nil {
		derr = fmt.Errorf("failed to write output file: %w", cerr)
	}
	if derr != nil {
		_ = os.Remove(tmp)
		return SavedNodeOutput{}, derr
	}
	path := filepath.Join(outDir, localFileName(file.FileName, ref.OutputName, file.ContentType))
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return SavedNodeOutput{}, fmt.Errorf("failed to save output file: %w", err)
	}
	return SavedNodeOutput{Ref: ref, Path: path, ContentType: file.ContentType, SizeBytes: file.SizeBytes}, nil
}

// DownloadNodeOutput is for MCP. It downloads one output to outputDir/<uuid>/<nodeId>/<outputName>/.
// It uses the same uuid directory layout as parse_file and download_zip results, so AIDF_RESULT_TTL cleanup covers it.
// On failure, the uuid directory created this time is removed entirely. timeout is the deadline for the whole transfer.
func DownloadNodeOutput(ctx context.Context, client *api.Client, cfg *config.Config, ref NodeOutputRef, outputDir string, timeout time.Duration) (SavedNodeOutput, error) {
	CleanupExpired(outputDir, cfg.ResultTTL)

	dirName, err := NewResultDirName()
	if err != nil {
		return SavedNodeOutput{}, err
	}
	// Hold the lock so another call's TTL cleanup does not delete this directory mid-transfer (same rule as DownloadZip).
	unlock := resultLocks.lock(dirName)
	defer unlock()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dest := filepath.Join(outputDir, dirName)
	if err := makeResultDir(dest); err != nil {
		return SavedNodeOutput{}, err
	}
	saved, err := SaveNodeOutput(ctx, client, cfg, ref, dest)
	if err != nil {
		_ = os.RemoveAll(dest)
		return SavedNodeOutput{}, err
	}
	return saved, nil
}

// maxFileNameBytes caps local file name length. Most file systems accept up to 255 bytes.
const maxFileNameBytes = 200

// localFileName cleans the server's file name into one path segment. Anything before a path separator is dropped,
// and control characters and characters invalid on Windows become _. If nothing remains or it is `.` or `..`,
// the output name (+ .json for JSON) is used. The output name is an already validated safe segment.
func localFileName(name, outputName, contentType string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" || name == "." || name == ".." {
		if strings.HasPrefix(contentType, "application/json") {
			return outputName + ".json"
		}
		return outputName
	}
	return truncateName(name, maxFileNameBytes)
}

// truncateName truncates at a UTF-8 character boundary while keeping the extension.
func truncateName(name string, limit int) string {
	if len(name) <= limit {
		return name
	}
	ext := filepath.Ext(name)
	if len(ext) > limit/2 {
		ext = ""
	}
	base := name[:len(name)-len(ext)]
	cut := limit - len(ext)
	for cut > 0 && !utf8.RuneStart(base[cut]) {
		cut--
	}
	return base[:cut] + ext
}
