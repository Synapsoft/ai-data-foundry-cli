package tools

import (
	"fmt"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

// ParseFileOutput is the result shape shared by parse_file and check_result.
// On completion result_files holds only absolute paths of the extracted files (no inline content).
type ParseFileOutput struct {
	DocumentUUID string   `json:"document_uuid"`
	Status       string   `json:"status"`
	ResultFiles  []string `json:"result_files,omitempty"`
	Message      string   `json:"message"`
	UpdateNotice string   `json:"update_notice,omitempty" jsonschema:"New aidf version notice (relay it to the user when present)"`
}

// parseOutputFrom turns an ops.Result into the parse_file/check_result output message.
func parseOutputFrom(r ops.Result, cfg *config.Config) ParseFileOutput {
	out := ParseFileOutput{DocumentUUID: r.DocumentUUID}
	switch r.Outcome {
	case ops.OutcomeSucceeded:
		out.Status = "succeeded"
		out.ResultFiles = r.Files
		out.Message = "Parsing complete. Read the paths in result_files with Read."
	case ops.OutcomeReviewPending:
		out.Status = "review_pending"
		out.Message = "Waiting for review in the console. After the review is done, collect the result with check_result."
	case ops.OutcomeTimedOut:
		out.Status = "timeout"
		out.Message = "Still processing. Collect the result later with check_result."
		if r.TransientFailures > 0 {
			out.Message = fmt.Sprintf("AIDF status checks failed transiently %d times in a row (exceeded AIDF_MAX_RETRIES=%d). Collect the result later with check_result.", r.TransientFailures, cfg.MaxRetries)
		}
	case ops.OutcomeNotExportable:
		out.Status = "processing"
		out.Message = "Finished, but the result cannot be exported yet. Try check_result again shortly."
	default: // ops.OutcomePending
		// Use a distinct message so an unknown status is not mistaken for "in progress".
		out.Status = r.Status
		out.Message = "Still processing or waiting for review. Try check_result again later."
		if ops.ClassifyStatus(r.Status) == ops.StatusUnknown {
			out.Message = fmt.Sprintf("Unknown status (status=%q). Check the status in the AIDF console.", r.Status)
		}
	}
	return out
}
