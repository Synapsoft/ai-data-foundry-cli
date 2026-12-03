package ops

// Outcome is the result category of an attempt to retrieve a parse job. It holds only non-error results.
type Outcome string

const (
	OutcomeSucceeded     Outcome = "succeeded"
	OutcomeReviewPending Outcome = "review_pending"
	OutcomeTimedOut      Outcome = "timeout"
	OutcomeNotExportable Outcome = "not_exportable" // completed but not exportable yet (409)
	OutcomePending       Outcome = "pending"        // not finished in a single query (in progress, awaiting review, unknown status)
)

// Result is the result of PollAndRetrieve and Check.
type Result struct {
	DocumentUUID      string
	Outcome           Outcome
	Status            string   // raw status string from the server (used for Pending and others)
	Files             []string // absolute paths of extracted files when OutcomeSucceeded
	TransientFailures int      // if TimedOut was caused by consecutive transient failures (5xx), their count; otherwise 0
}
