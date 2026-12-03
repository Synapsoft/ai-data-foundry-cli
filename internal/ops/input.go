package ops

import (
	"fmt"
	"slices"
	"strings"
)

// The kind argument of the validators is the input name used in messages. MCP passes the tool field name (folder_id)
// and the CLI passes the flag or argument name (--folder), so users see the name they actually typed.

// OptionalFolderID converts a folder id input into a client argument.
// The input surface uses 0 for "root"; the client uses *int64 to match AIDF's null contract. Negative values are invalid.
func OptionalFolderID(kind string, v int64) (*int64, error) {
	switch {
	case v < 0:
		return nil, fmt.Errorf("%s must be 0 (root) or greater: %d", kind, v)
	case v == 0:
		return nil, nil
	default:
		return &v, nil
	}
}

// RequirePositiveID validates a required integer id input.
func RequirePositiveID(kind string, v int64) error {
	if v <= 0 {
		return fmt.Errorf("%s is required (positive integer)", kind)
	}
	return nil
}

// RequirePositiveIDs checks that a set of ids contains no zero or negative values.
// AIDF rejects such values with 400, so filter them before the request to save a round trip. Unlike a missing value
// (RequirePositiveID), the message must say which value is wrong, so it is separate.
func RequirePositiveIDs(kind string, ids []int64) error {
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("%s contains an invalid value (must be a positive integer): %d", kind, id)
		}
	}
	return nil
}

// DocumentFlowStatuses are the flowStatus filter values the AIDF document list accepts
// (the same list as the server's document-list flow status filters).
// AIDF rejects other values with a bare 400, so filter them early and say which value is wrong.
var DocumentFlowStatuses = []string{
	"UPLOADED", "PROCESSING", "CONVERTED", "CREDIT_EXHAUSTED",
	"FAILED", "PENDING", "STOPPED", "REVIEW_PENDING",
}

// ParseFlowStatuses upper-cases the status filters and checks that AIDF accepts them.
func ParseFlowStatuses(kind string, in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.ToUpper(strings.TrimSpace(s))
		if !slices.Contains(DocumentFlowStatuses, v) {
			return nil, fmt.Errorf("invalid value for %s: %q (allowed: %s)", kind, s, strings.Join(DocumentFlowStatuses, ", "))
		}
		out = append(out, v)
	}
	return out, nil
}

// MaxFolderPathDepth is the path depth limit of the create-paths route (same as AIDF).
const MaxFolderPathDepth = 20

// MaxFolderPaths is how many folder paths can be created at once. The response map has one entry per path,
// so it matches the MCP output cap, and the CLI uses the same value.
const MaxFolderPaths = 100

// SplitFolderPath splits a path string such as "/laws/history/appendix" into the parent→child
// folder name array that AIDF create-paths accepts. Leading and trailing `/` are ignored; empty segments, `.` and `..` are rejected
// (AIDF also rejects names with path meaning with 400).
func SplitFolderPath(path string) ([]string, error) {
	trimmed := strings.Trim(strings.TrimSpace(path), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("empty folder path: %q", path)
	}
	segments := strings.Split(trimmed, "/")
	if len(segments) > MaxFolderPathDepth {
		return nil, fmt.Errorf("folder path depth is limited to %d levels: %q", MaxFolderPathDepth, path)
	}
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		s := strings.TrimSpace(seg)
		if s == "" || s == "." || s == ".." {
			return nil, fmt.Errorf("folder path contains an invalid name: %q", path)
		}
		out = append(out, s)
	}
	return out, nil
}

// StopAllMessage describes the result of stopping everything. resumeCmd is the resume command name for each surface.
func StopAllMessage(stopped int, resumeCmd string) string {
	return fmt.Sprintf("Stopped %d document(s) and turned off automatic runs. To turn them back on, resume with %s.", stopped, resumeCmd)
}

// ResumeAllMessage describes the result of resuming everything.
// sentCount==0 is not an error: there may be no unprocessed documents, or no active flow, and
// unlike a run aimed at a single document, there is no status to query to tell the two apart.
// Instead, both causes are mentioned so the caller does not jump to
// a wrong conclusion.
func ResumeAllMessage(sent int) string {
	if sent == 0 {
		return "No documents were sent (automatic runs are on). There may be no unprocessed documents or no active flow in the project; check the flow settings in the AIDF console."
	}
	return fmt.Sprintf("Sent %d document(s) to the workflow and turned on automatic runs.", sent)
}
