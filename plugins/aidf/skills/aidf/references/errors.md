# Recovery decisions

Always read stdout before handling a nonzero exit. `--json` errors are emitted
on stderr as `{"error":{"code":"...","message":"...","exit_code":N}}`.
Progress may appear there too. Batch item `error` is a string; do not assume
every item includes the structured error fields from top-level stderr.

| Exit | Meaning | Default response |
|---|---|---|
| 0 | Command returned normally | Still inspect per-result status, especially test-status |
| 1 | Failure, permission, or unavailable result | Use the error code and partial results |
| 2 | Input/spec/project/active-flow problem | Check command help or the stage catalog, then correct the input. Exception: `folder delete --recursive` without the confirm flags also exits 2 (`usage`) after counting; nothing was deleted, so show `details.subfolders`/`details.documents` to the user and rerun with those counts only after they agree |
| 3 | Missing/invalid credentials | Stop calls; ask user to configure login outside chat |
| 4 | Human review needed (parse, wait, result, download, flow test) | Report UUID/run and review step; do not poll indefinitely |
| 5 | Timeout or output_pending | Continue by existing ID within a bounded budget |
| 6 | Conflict: any server 409 (conflict, revision_conflict, flow_manual, …), category_exists, folder_not_empty, lock_conflict, default_project_exists, no_final_result | Nothing was changed; read the code and see the rows below |
| 7 | server_unreachable: could not connect to AIDF | Stop calls; report the address and source; nothing reached the server |

| Error or observation | Recovery |
|---|---|
| no_active_flow | Inspect active/list; choose an existing flow or bootstrap once if authorized |
| spec_invalid | Fix details.errors stage/key using the catalog; dry-run again |
| revision_required | Use the describe revision, not an invented/current revision |
| revision_conflict | Read latest spec; preserve concurrent edits and reapply requested change |
| flow_manual | Explain details.reasons; console editing is required |
| active_flow_not_set / activate_failed | Creation may have succeeded; use error.flow_id, not another create |
| workflow_folder_missing | Admin configuration needed; an error.flow_id means a flow may already exist |
| workflow_unavailable / transport failure | Retry reads within budget; inspect creation/start effects before retrying writes |
| result/download not ready | status/wait the existing UUID, then retrieve |
| no_final_result (or 409 NO_FINAL_RESULT from parse_file/check_result) | The workflow ends with a block that produces no result; waiting or rerunning cannot help. Tell the user to end the workflow with a block that produces a result |
| bulk ZIP "nothing to download" (204) | No selected document had that output; check document status or the selection, or use `--analysis` for review-pending documents. Repeating the same call will not help |
| bulk ZIP "ticket expired or was already used" | Run the same download again; a new ticket is issued each time |
| test_run_failed / test_run_cancelled | Preserve run ID and inspect trace; do not automatically restart |
| test_run_source_restricted | Existing source is restricted; use a user-authorized local copy if available |
| output_pending | Retry the same output after waiting; preserve files already downloaded |
| output_expired / output_too_large | Repeated download cannot recover it; explain expiry/retention limit |
| output_not_found | Refresh outputs names; distinguish no capture from an unexecuted stage |
| category_exists | Use error.details.existing_key in the spec; do not create a renamed duplicate |
| confirm_count_mismatch | Nothing was started or deleted. `batch start`: the selection count changed; report details.current_count and confirm before starting with it. `folder delete`: the folder changed; report details.subfolders/details.documents and confirm before rerunning with them |
| selection_failed | Read the reason code; SOURCE_NOT_AVAILABLE means the source set expired. Build a new set; do not reuse the failed ID |
| category_not_found | Run category list; the key is wrong or the category was deleted |
| folder_not_found | Run `folder list --all`; the ID is wrong or belongs to another project |
| folder_not_empty | Nothing was deleted. details.subfolders/details.documents give the counts at all levels. Move documents out with `doc move`; only if the user wants everything gone, run `folder delete --recursive` and follow its confirm step |
| server_unreachable (exit 7; MCP error text starts with `server_unreachable:`) | Connection refused, DNS failure, or connect timeout. The request never reached the server, so writes did not apply. Do not retry in a loop. Tell the user the address and its source (`details.base_url`, `details.base_url_source`: flag/env/file/default) and ask them to check that the server is running and the address is right (`--base-url` > `AIDF_BASE_URL` > `aidf config set base_url`). Dry-run also needs the server |
| full_view_required / permission_denied | Explain missing permission; stop same-call retries |

If all remaining inputs repeatedly fail with the same cause, stop and diagnose
instead of using `--force` in a loop. On unresolved timeout or service errors,
return what completed plus the IDs and resume command. Do not invent a successful
status, automatically switch projects/servers, or repeat non-idempotent creation.
