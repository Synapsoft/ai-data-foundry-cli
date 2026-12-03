package ops

import "strings"

// StatusClass normalizes AIDF's various status strings into categories for branching.
type StatusClass int

const (
	StatusInProgress StatusClass = iota
	StatusSucceeded
	StatusReviewPending
	StatusFailed
	StatusUnknown
)

// String is the category name used in CLI output. It is part of the compatibility promise; do not change it.
func (c StatusClass) String() string {
	switch c {
	case StatusInProgress:
		return "in_progress"
	case StatusSucceeded:
		return "succeeded"
	case StatusReviewPending:
		return "review_pending"
	case StatusFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// ClassifyStatus normalizes a status string case-insensitively and picks its category.
// ⚠️ The vocabulary below is a best guess based on the documented values (succeeded/failed/review_pending, PENDING);
// confirm the actual /status values in the first end-to-end run.
// Values outside the known set become StatusUnknown so callers fail instead of waiting forever.
func ClassifyStatus(s string) StatusClass {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "succeeded", "success", "completed", "complete", "done":
		return StatusSucceeded
	case "review_pending", "pending_review", "review", "reviewing":
		return StatusReviewPending
	case "failed", "fail", "error", "errored", "cancelled", "canceled", "aborted", "credit_exhausted":
		return StatusFailed
	case "pending", "running", "processing", "in_progress", "in-progress", "queued", "started", "waiting":
		return StatusInProgress
	default:
		return StatusUnknown
	}
}

// statusProgressingOrDone reports whether the status is in progress, awaiting review, or done.
// Used to tell whether run-selected's sentCount==0 means "auto-triggered" or "no active flow".
func statusProgressingOrDone(s string) bool {
	switch ClassifyStatus(s) {
	case StatusInProgress, StatusSucceeded, StatusReviewPending:
		return true
	default:
		return false
	}
}
