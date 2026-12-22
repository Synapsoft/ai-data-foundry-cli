package tools

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ── list_documents ────────────────────────────────────────────────────────────

const (
	defaultDocumentPageSize = maxToolItems
	maxDocumentPageSize     = maxToolItems
)

// ListDocumentsInput is the list_documents tool input.
type ListDocumentsInput struct {
	ProjectID         string   `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	FolderID          int64    `json:"folder_id,omitempty" jsonschema:"Folder scope to list. 0 or omitted means the root (documents not in any folder); 0 or omitted together with include_subfolders=true or query means the whole project; a positive value means that folder"`
	IncludeSubfolders bool     `json:"include_subfolders,omitempty" jsonschema:"When true, includes documents in all subfolders of folder_id (the whole project when folder_id is 0 or omitted)"`
	FlowStatus        []string `json:"flow_status,omitempty" jsonschema:"Status filter: UPLOADED (not run yet) PROCESSING CONVERTED CREDIT_EXHAUSTED FAILED PENDING STOPPED REVIEW_PENDING"`
	Query             string   `json:"query,omitempty" jsonschema:"Search term for document names. With a query, all subfolders of folder_id are searched regardless of include_subfolders (the whole project when folder_id is omitted), so do not compare search results against a single folder's document list"`
	Cursor            string   `json:"cursor,omitempty" jsonschema:"next_cursor from the previous response. Omit for the first page. Send the other conditions the same as on the first page"`
	Limit             int      `json:"limit,omitempty" jsonschema:"Items per page (default and max 100)"`
}

// DocumentItem is one list_documents output item.
type DocumentItem struct {
	ProjectDocumentID int64   `json:"project_document_id" jsonschema:"project_documents.id. Use it for move_document and set_document_category"`
	DocumentID        int64   `json:"document_id" jsonschema:"documents.id. The same kind of id as dispatched_document_ids in run_documents results"`
	DocumentUUID      string  `json:"document_uuid" jsonschema:"Use it for run_documents document_uuids and for check_result"`
	Name              string  `json:"name"`
	FolderID          *int64  `json:"folder_id" jsonschema:"Containing folder id (null means root)"`
	FlowStatus        *string `json:"flow_status" jsonschema:"Processing status. null means the document has not run yet (matched by the flow_status=UPLOADED filter)"`
	LastRunAt         *string `json:"last_run_at"`
	FlowErrorMessage  *string `json:"flow_error_message"`
	IsOldVersion      bool    `json:"is_old_version" jsonschema:"true if the result was produced by an older version than the current active flow"`
	PageCount         int64   `json:"page_count"`
}

// ListDocumentsOutput is the list_documents result.
type ListDocumentsOutput struct {
	Common
	Items      []DocumentItem `json:"items"`
	NextCursor string         `json:"next_cursor,omitempty" jsonschema:"Value to pass as cursor to get the next page"`
	HasMore    bool           `json:"has_more" jsonschema:"true if there is a next page"`
	TotalCount *int64         `json:"total_count,omitempty" jsonschema:"Total number of matching documents (first page only)"`
	Message    string         `json:"message,omitempty"`
}

const moreDocumentsHint = "There is a next page. Keep fetching with the same conditions and cursor=next_cursor until has_more is false. Until then, do not conclude that a document missing from the list was not uploaded."

func listDocumentsHandler(client *api.Client, cfg *config.Config) opsHandler[ListDocumentsInput, ListDocumentsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in ListDocumentsInput) (*mcp.CallToolResult, ListDocumentsOutput, error) {
		folder, err := ops.OptionalFolderID("folder_id", in.FolderID)
		if err != nil {
			return nil, ListDocumentsOutput{}, err
		}
		statuses, err := ops.ParseFlowStatuses("flow_status", in.FlowStatus)
		if err != nil {
			return nil, ListDocumentsOutput{}, err
		}
		limit := in.Limit
		switch {
		case limit < 0:
			return nil, ListDocumentsOutput{}, fmt.Errorf("limit must be 0 or greater: %d", limit)
		case limit == 0:
			limit = defaultDocumentPageSize
		case limit > maxDocumentPageSize:
			limit = maxDocumentPageSize
		}
		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, ListDocumentsOutput{}, err
		}
		page, err := client.ListDocuments(ctx, pc.projectID, api.DocumentPageQuery{
			FolderID:          folder,
			IncludeSubfolders: in.IncludeSubfolders,
			FlowStatuses:      statuses,
			Search:            in.Query,
			Cursor:            in.Cursor,
			Limit:             limit,
		})
		if err != nil {
			return nil, ListDocumentsOutput{}, err
		}

		items := make([]DocumentItem, 0, len(page.Items))
		for _, d := range page.Items {
			items = append(items, DocumentItem{
				ProjectDocumentID: d.ProjectDocumentID,
				DocumentID:        d.DocumentID,
				DocumentUUID:      d.DocumentUUID,
				Name:              d.Name,
				FolderID:          d.FolderID,
				FlowStatus:        d.FlowStatus,
				LastRunAt:         d.LastRunAt,
				FlowErrorMessage:  d.FlowErrorMessage,
				IsOldVersion:      d.IsOldVersion,
				PageCount:         d.PageCount,
			})
		}
		out := ListDocumentsOutput{Items: items, HasMore: page.HasMore, TotalCount: page.TotalCount}
		if page.NextCursor != nil {
			out.NextCursor = *page.NextCursor
		}
		if out.HasMore {
			out.Message = moreDocumentsHint
		}
		return nil, out, nil
	}
}

// ── run_documents ─────────────────────────────────────────────────────────────

const (
	defaultRunCount = 50
	maxRunCount     = 200
)

// blockedReasonErrors are the messages given to the user when the whole run is blocked.
var blockedReasonErrors = map[string]string{
	api.BlockedNoActiveFlow:  "Nothing was run because the project has no active flow. Set the project's workflow (flow) in the AIDF console and run again.",
	api.BlockedFlowHasErrors: "Nothing was run because the project's active flow has unresolved errors (such as broken connections). Fix the flow in the AIDF console and run again.",
}

// skipReasonLabels are the labels for skip reason codes, in the order they are listed in the message.
var skipReasonLabels = []struct{ code, label string }{
	{"IN_PROGRESS", "already queued or processing"},
	{"ALREADY_LATEST", "latest result already exists"},
	{"NOT_IN_PROJECT", "not in the project"},
	{"LIMIT_REACHED", "beyond this call's limit"},
	{skipPreviouslyFailed, "previously failed or stopped"},
}

// skipPreviouslyFailed is the reason code for previously failed/stopped documents that folder mode excluded without include_failed.
const skipPreviouslyFailed = "PREVIOUSLY_FAILED"

// RunDocumentsInput is the run_documents tool input.
type RunDocumentsInput struct {
	ProjectID         string   `json:"project_id,omitempty" jsonschema:"Target project publicId (when omitted: the default, or the only project the key's user owns)"`
	DocumentUUIDs     []string `json:"document_uuids,omitempty" jsonschema:"document_uuid list of documents to run. Cannot be combined with folder_id"`
	FolderID          *int64   `json:"folder_id,omitempty" jsonschema:"Folder scope to run. 0 means the root (documents not in any folder); 0 with include_subfolders=true means the whole project; a positive value means that folder. When omitted it is not folder mode (use document_uuids). Cannot be combined with document_uuids"`
	IncludeSubfolders bool     `json:"include_subfolders,omitempty" jsonschema:"When true, includes documents in all subfolders of folder_id (the whole project when folder_id is 0). Only with folder_id"`
	IncludeFailed     bool     `json:"include_failed,omitempty" jsonschema:"In folder mode (folder_id set, including 0), also re-run documents that previously failed or stopped (FAILED, STOPPED, CREDIT_EXHAUSTED). Default false"`
	MaxCount          int      `json:"max_count,omitempty" jsonschema:"Maximum number of documents to send in this call (default 50, max 200)"`
	Cursor            string   `json:"cursor,omitempty" jsonschema:"Folder mode only. Passing the previous call's next_cursor as is selects from after the last document that call sent (documents uploaded earlier). Pass it when repeating because of limit_reached. Always pass it when repeating with include_failed=true (otherwise the newest documents that fail right away are picked again every time). When omitted, starts from the front of the scope"`
}

// SkippedDocument is a document that was not sent, with the reason.
type SkippedDocument struct {
	DocumentUUID string `json:"document_uuid,omitempty"`
	DocumentID   *int64 `json:"document_id,omitempty"`
	Reason       string `json:"reason" jsonschema:"IN_PROGRESS (already queued or processing) ALREADY_LATEST (latest result exists) NOT_IN_PROJECT (not in the project) LIMIT_REACHED (beyond the limit)"`
}

// RunDocumentsOutput is the run_documents result. Lists are capped at 100.
type RunDocumentsOutput struct {
	Common
	SentCount             int               `json:"sent_count" jsonschema:"Number of documents AIDF accepted for the run (moved to the queue). Newer AIDF starts the workflow after responding, so a document the workflow refuses still counts here and becomes FAILED shortly afterwards"`
	DispatchedDocumentIDs []int64           `json:"dispatched_document_ids,omitempty" jsonschema:"document_ids of the sent documents (up to 100)"`
	Truncated             bool              `json:"truncated,omitempty" jsonschema:"true if dispatched_document_ids was cut to 100"`
	Skipped               []SkippedDocument `json:"skipped,omitempty" jsonschema:"Documents not sent in document_uuids mode (up to 100). Folder mode gives only skipped_counts"`
	SkippedTotal          int               `json:"skipped_total,omitempty" jsonschema:"Total number of skipped (the full count even when cut)"`
	SkippedTruncated      bool              `json:"skipped_truncated,omitempty" jsonschema:"true if skipped was cut to 100"`
	SkippedCounts         map[string]int    `json:"skipped_counts" jsonschema:"Skipped document counts by reason. PREVIOUSLY_FAILED counts previously failed/stopped documents that folder mode excluded without include_failed. In folder mode ALREADY_LATEST counts only the range read in this call, so with limit_reached it can be smaller than for the whole scope"`
	LimitReached          bool              `json:"limit_reached" jsonschema:"true if max_count was reached and more documents may still need to run"`
	NextCursor            string            `json:"next_cursor,omitempty" jsonschema:"In folder mode with limit_reached, the value to pass as cursor on the next call. Call again with the same arguments plus cursor"`
	NotSentCount          int               `json:"not_sent_count,omitempty" jsonschema:"Number of document_uuids not sent this time because they exceeded max_count (the tail of the input order)"`
	Message               string            `json:"message"`
}

// parseDocumentUUIDs checks the UUID format and removes duplicates while keeping the input order.
// AIDF lowercases uuids and compares them case-sensitively, so they are lowercased here.
func parseDocumentUUIDs(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	var invalid []string
	for _, raw := range in {
		u := strings.ToLower(strings.TrimSpace(raw))
		// Same check as every other document_uuid (ops.ValidateDocumentUUID), matching AIDF's IsUUID('all').
		// If even one value is wrong, AIDF rejects the whole call with an unexplained 400, so we report which value here.
		if ops.ValidateDocumentUUID(u) != nil {
			invalid = append(invalid, fmt.Sprintf("%q", raw))
			continue
		}
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	if len(invalid) > 0 {
		shown := invalid
		if len(shown) > 5 {
			shown = shown[:5]
		}
		return nil, fmt.Errorf("document_uuids has %d value(s) that are not UUIDs: %s. Use the document_uuid from list_documents",
			len(invalid), strings.Join(shown, ", "))
	}
	return out, nil
}

// skipSummary spells out counts per reason, like "already queued or processing: 3, ...".
func skipSummary(counts map[string]int) string {
	var parts []string
	known := map[string]bool{}
	for _, r := range skipReasonLabels {
		known[r.code] = true
		if n := counts[r.code]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", r.label, n))
		}
	}
	var unknown []string
	for code, n := range counts {
		if !known[code] && n > 0 {
			unknown = append(unknown, fmt.Sprintf("%s: %d", code, n))
		}
	}
	sort.Strings(unknown)
	return strings.Join(append(parts, unknown...), ", ")
}

func runDocumentsHandler(client *api.Client, cfg *config.Config) opsHandler[RunDocumentsInput, RunDocumentsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in RunDocumentsInput) (*mcp.CallToolResult, RunDocumentsOutput, error) {
		if in.FolderID != nil && *in.FolderID < 0 {
			return nil, RunDocumentsOutput{}, fmt.Errorf("folder_id must be 0 (root) or greater: %d", *in.FolderID)
		}
		// 0 is the root, so it must be told apart from omitted. Only nil means not folder mode, so a call without arguments never runs the root.
		byFolder := in.FolderID != nil
		if byFolder == (len(in.DocumentUUIDs) > 0) {
			return nil, RunDocumentsOutput{}, errors.New("specify exactly one of document_uuids and folder_id")
		}
		if in.IncludeSubfolders && !byFolder {
			return nil, RunDocumentsOutput{}, errors.New("include_subfolders can only be used with folder_id")
		}
		if in.IncludeFailed && !byFolder {
			return nil, RunDocumentsOutput{}, errors.New("include_failed can only be used with folder_id. Documents given in document_uuids are sent even if they failed or stopped")
		}
		if in.Cursor != "" && !byFolder {
			return nil, RunDocumentsOutput{}, errors.New("cursor can only be used with folder_id. Pass the next_cursor from a folder-mode run_documents result")
		}
		maxCount := in.MaxCount
		if maxCount == 0 {
			maxCount = defaultRunCount
		}
		if maxCount < 0 || maxCount > maxRunCount {
			return nil, RunDocumentsOutput{}, fmt.Errorf("max_count must be between 1 and %d: %d", maxRunCount, in.MaxCount)
		}

		var target api.RunTarget
		notSent := 0
		if byFolder {
			target = api.ByFolder(*in.FolderID, in.IncludeSubfolders, in.IncludeFailed, maxCount).After(in.Cursor)
		} else {
			uuids, err := parseDocumentUUIDs(in.DocumentUUIDs)
			if err != nil {
				return nil, RunDocumentsOutput{}, err
			}
			if len(uuids) > maxCount {
				notSent = len(uuids) - maxCount
				uuids = uuids[:maxCount]
			}
			target = api.ByUUIDs(uuids, maxCount)
		}

		pc, err := prepareOps(ctx, client, cfg, in.ProjectID)
		if err != nil {
			return nil, RunDocumentsOutput{}, err
		}
		res, err := client.RunSelected(ctx, pc.projectID, target)
		if err != nil {
			// The input was already validated above, so a 400 usually means an older server that does not know
			// documentUuids, folderId, limit or includeFailed rejected the unknown fields. Folder mode always sends includeFailed.
			if api.IsBadRequest(err) && in.Cursor != "" {
				return nil, RunDocumentsOutput{}, fmt.Errorf("%w. Either cursor is not the previous call's next_cursor as is, or the connected AIDF is an older version that does not support the folder run cursor (next_cursor). If it is rejected even when passing next_cursor as is, check the AIDF server version", err)
			}
			if api.IsBadRequest(err) {
				return nil, RunDocumentsOutput{}, fmt.Errorf("%w. If the connected AIDF is an older version that does not support selective document runs (document_uuids, folder_id, max_count, include_failed), run_documents cannot be used. Check the AIDF server version", err)
			}
			return nil, RunDocumentsOutput{}, err
		}
		if res.BlockedReason != "" {
			if msg, ok := blockedReasonErrors[res.BlockedReason]; ok {
				return nil, RunDocumentsOutput{}, errors.New(msg)
			}
			return nil, RunDocumentsOutput{}, fmt.Errorf("AIDF blocked the run (%s). Check the project flow status in the AIDF console", res.BlockedReason)
		}
		// A 200 without skippedCounts comes from a server that does not know the new contract. Do not report 0 documents as success.
		if res.SkippedCounts == nil {
			return nil, RunDocumentsOutput{}, errors.New("the connected AIDF server is a version that does not support run_documents (no skippedCounts in the run-selected response). Update to an AIDF that supports selective document runs")
		}

		dispatched, _, truncated := capItems(res.DispatchedDocumentIDs)
		skipped := make([]SkippedDocument, 0, len(res.Skipped))
		for _, s := range res.Skipped {
			item := SkippedDocument{DocumentID: s.DocumentID, Reason: s.Reason}
			if s.DocumentUUID != nil {
				item.DocumentUUID = *s.DocumentUUID
			}
			skipped = append(skipped, item)
		}
		skippedShown, skippedTotal, skippedTruncated := capItems(skipped)

		msgs := []string{fmt.Sprintf("AIDF accepted %d document(s) for the workflow run.", res.SentCount)}
		if res.SentCount == 0 {
			msgs[0] = "No documents were accepted for the run."
			if len(res.DispatchedDocumentIDs) == 0 && len(res.SkippedCounts) == 0 {
				msgs = append(msgs, "No documents need to run.")
			}
		}
		msgs = append(msgs, rejectionNotes(len(res.DispatchedDocumentIDs), res.SentCount)...)
		if summary := skipSummary(res.SkippedCounts); summary != "" {
			msgs = append(msgs, "Skipped: "+summary+".")
		}
		if n := res.SkippedCounts[skipPreviouslyFailed]; n > 0 && !in.IncludeFailed {
			msgs = append(msgs, fmt.Sprintf("%d previously failed or stopped document(s) were excluded by default. To run them again, call with include_failed=true. If that repeats because of limit_reached, pass next_cursor as cursor; otherwise documents that fail right away are picked again on every call. See flow_error_message in list_documents for the failure cause.", n))
		}
		switch {
		case notSent > 0:
			msgs = append(msgs, fmt.Sprintf("The last %d document_uuids exceeded max_count (%d) and were not sent. Check progress with list_documents, then call again with the remaining UUIDs.", notSent, maxCount))
		case res.LimitReached && byFolder:
			if res.NextCursor != nil {
				msgs = append(msgs, "max_count was reached; more documents may remain. Calling again with the same arguments plus cursor=next_cursor continues after the documents sent this time (documents that failed right away are not picked again). Documents uploaded while you follow the cursor are left out of this loop, so call once more without cursor when done.")
			} else {
				// limitReached without nextCursor means an older server that does not know the cursor.
				msgs = append(msgs, "max_count was reached; more documents may remain. Check progress with list_documents, then repeat the same call to send the next documents (sent documents become queued and are not picked again).")
				if in.IncludeFailed {
					msgs = append(msgs, "The connected AIDF does not return a continuation cursor, so repeating with include_failed=true may pick documents that fail right away every time. Stop repeating if the same documents keep failing.")
				}
			}
			// AIDF counts ALREADY_LATEST while reading candidates and stops reading at the limit.
			if res.SkippedCounts["ALREADY_LATEST"] > 0 {
				msgs = append(msgs, "The 'latest result already exists' count covers only the range read in this call, so it can be smaller than for the whole scope (folder, root or project).")
			}
		case res.LimitReached:
			msgs = append(msgs, "Some documents were not sent because max_count was reached (LIMIT_REACHED in skipped). Check progress with list_documents, then call again with those UUIDs.")
		}

		return nil, RunDocumentsOutput{
			SentCount:             res.SentCount,
			DispatchedDocumentIDs: dispatched,
			Truncated:             truncated,
			Skipped:               skippedShown,
			SkippedTotal:          skippedTotal,
			SkippedTruncated:      skippedTruncated,
			SkippedCounts:         res.SkippedCounts,
			LimitReached:          res.LimitReached,
			NextCursor:            nextCursor(res, byFolder),
			NotSentCount:          notSent,
			Message:               strings.Join(msgs, " "),
		}, nil
	}
}

// rejectionNotes explains documents the workflow refused to start. dispatched are documents moved to PENDING.
// Older AIDF triggered the workflow before responding and counted only the runs it accepted in sentCount, so the
// difference is documents it already closed as FAILED (for example, Langflow not running). Newer AIDF responds once the
// documents are queued and triggers afterwards, so sentCount equals dispatched and refusals show up later as FAILED.
// The response shape is the same for both, so a gap proves an older server; without one, the refusal may still come.
func rejectionNotes(dispatched, sent int) []string {
	if rejected := dispatched - sent; rejected > 0 {
		return []string{fmt.Sprintf("%d document(s) were marked FAILED by AIDF because the workflow did not accept the run request. Check the Langflow connection and the flow status.", rejected)}
	}
	if sent == 0 {
		return nil
	}
	return []string{"Accepted documents start in the background; any the workflow refuses to start become FAILED shortly afterwards. Check with list_documents(flow_status=[\"FAILED\"]) and see flow_error_message for the cause."}
}

// registerDocumentTools registers the document list and selective run tools.
func registerDocumentTools(server *mcp.Server, client *api.Client, cfg *config.Config, notice func() string) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_documents",
		Description: "Lists project documents page by page. Use it to compare against local originals after a bulk upload, or to check run_documents progress. Use folder_id for a folder and include_subfolders=true to include subfolders. folder_id 0 or omitted means the root (documents not in any folder), and adding include_subfolders=true means the whole project. Filter documents not run yet with flow_status=[\"UPLOADED\"]. With query, subfolders are searched regardless of include_subfolders (the whole project when folder_id is omitted), so fetch without query when comparing a single folder. When comparing, keep fetching with cursor=next_cursor until has_more is false before deciding which documents are missing.",
	}, withUpdateNotice(listDocumentsHandler(client, cfg), notice,
		func(o *ListDocumentsOutput, n string) { o.UpdateNotice = n }))

	mcp.AddTool(server, &mcp.Tool{
		Name:        "run_documents",
		Description: "Sends already uploaded documents to the workflow, max_count (default 50) at a time. Use either document_uuids (specific documents) or folder_id (documents in that scope that need to run). Scope rules match list_documents: folder_id=0 is the root (documents not in any folder), folder_id=0 with include_subfolders=true is the whole project, and a positive value is that folder (with subfolders when include_subfolders=true). Unlike resume_all, it does not change the project's auto-run mode. By default, folder mode sends documents not run yet, documents with expired results, and old-version documents (already converted or waiting for review with an older flow); previously failed or stopped documents run again only with include_failed=true. For large folders or projects, confirm the document count with the user and run in batches, checking progress with list_documents after each call. When folder mode returns limit_reached, call again with the same arguments plus cursor=next_cursor.",
	}, withUpdateNotice(runDocumentsHandler(client, cfg), notice,
		func(o *RunDocumentsOutput, n string) { o.UpdateNotice = n }))
}

// nextCursor returns the cursor for the next call only when folder mode hit the limit.
func nextCursor(res *api.RunSelectedResult, byFolder bool) string {
	if !byFolder || !res.LimitReached || res.NextCursor == nil {
		return ""
	}
	return *res.NextCursor
}
