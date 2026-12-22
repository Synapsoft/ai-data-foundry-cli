# aidf mcp — MCP server

`aidf mcp` is a stdio server that exposes AIDF document parsing and workflow features as MCP tools. It runs from the same `aidf` executable. [Installing per client](install/README.md) · [CLI guide](cli.md)

## Registration

The MCP server reads the API key and settings from the same places as the CLI. Run `aidf login` first, then register the server as in the example below. Where the configuration file lives depends on the client: see [Installing per client](install/README.md).

```json
{
  "mcpServers": {
    "aidf": {
      "command": "/home/me/.local/bin/aidf",
      "args": ["mcp"]
    }
  }
}
```

- GUI clients do not inherit your shell's PATH, so use an **absolute path** for `command`.
- Without a key, the server writes nothing to stdout, prints an `aidf: ...` error saying there is no API key to stderr, and exits with code 3.
- To migrate a registration of the old `adf-mcp` binary (registered as `adf`, environment variables `ADF_*`), follow [step 7 of the install instructions](../packaging/install.md). `aidf` does not read `ADF_*` environment variables.

## Configuration

The key, server address, and default project are resolved in the same order as in the CLI: flag > environment variable > configuration file > default.

- API key: `AIDF_API_KEY` > OS keyring > `<UserConfigDir>/aidf/credentials` (0600 file). On systems without a keyring (such as headless Linux), `aidf login` saves to the file.
- Server address: `aidf mcp --base-url` > `AIDF_BASE_URL` > `aidf config set base_url` > production server.
- Default project: `aidf mcp --project` > `AIDF_DEFAULT_PROJECT_ID` > `aidf config set project`.

Storage locations are detailed in the [configuration precedence and API key storage](cli.md#configuration-precedence) section of the CLI guide.
Other tuning values are set only through environment variables; put them in the `env` of the MCP registration.

| Variable | Required | Default | Description |
|------|:---:|--------|------|
| `AIDF_BASE_URL` | No | `https://synapfoundry.ai` | AIDF host. Takes precedence over `base_url` in the configuration file. `/api/v1` is appended automatically |
| `AIDF_API_KEY` | No | Key saved by `aidf login` | Bearer API key (acts with its user's project permissions). Takes precedence over the saved key |
| `AIDF_DEFAULT_PROJECT_ID` | No | `project` in the configuration file | Default project publicId |
| `AIDF_OUTPUT_DIR` | No | OS temp/aidf-mcp | Where results are saved |
| `AIDF_RESULT_TTL` | No | `86400` | Result retention TTL (seconds) |
| `AIDF_POLL_TIMEOUT` | No | `180` | Maximum seconds of synchronous polling |
| `AIDF_ZIP_TIMEOUT` | No | `1800` | Maximum seconds for a `download_zip` transfer (30 minutes). Folder ZIPs are large, so this limit is separate from polling |
| `AIDF_POLL_INTERVAL` | No | `5` | Initial polling interval (seconds) |
| `AIDF_HTTP_TIMEOUT` | No | `30` | Timeout of a single HTTP request (seconds) |
| `AIDF_MAX_RESULT_BYTES` | No | `1073741824` | Cumulative size limit for result downloads and extraction (bytes, 1 GiB). `0`, negative, or invalid values fall back to the default |
| `AIDF_MAX_RETRIES` | No | `5` | Maximum retries for consecutive transient (5xx) errors while polling |
| `AIDF_INSECURE_SKIP_VERIFY` | No | `false` | (Development only) skip TLS verification |
| `AIDF_UPDATE_CHECK` | No | `true` | At startup, check the distribution mirror's `latest.json` for a newer version (once, asynchronously; failures are ignored). If there is one, tool responses carry an `update_notice` (once per session). `false` disables it |

## Tools

| Tool | Main arguments | Description |
|------|-----------|------|
| `list_projects` | — | Projects the API key's user owns (id=publicId, name). Projects joined as a member are not listed |
| `parse_file` | `path` (required, absolute path), `project_id`, `timeout_seconds`, `output_dir` | Upload → run → poll → retrieve results (returns paths, no inline content) |
| `check_result` | `document_uuid` (required), `output_dir` | Retrieve results of long-running or HITL jobs. After a polling timeout, retry with the uuid `parse_file` returned |
| `list_folders` | `project_id`, `parent_folder_id`, `all` | List folders (root level by default, up to 100) |
| `create_folder` | `project_id`, `name` (required), `parent_folder_id` | Create one folder (a new one is created even if the name already exists) |
| `create_folder_path` | `project_id`, `paths` (required), `parent_folder_id` | Create paths such as `"/a/b/c"` in one call and return a `folder_id` per path |
| `move_folder` | `project_id`, `folder_id` (required), `parent_folder_id` | Move a folder under another parent (the root if omitted) |
| `delete_folder` | `project_id`, `folder_id` (required), `recursive`, `confirm_subfolders`, `confirm_documents` | Deletes an empty folder by default (if it holds subfolders or documents, only the counts are reported). `recursive=true` alone only reports the counts. With those counts in `confirm_subfolders` and `confirm_documents`, it deletes every subfolder and document too, like the web; if the counts changed, nothing is deleted and the new counts are reported. The result has `deleted_folders` and `deleted_documents` |
| `move_document` | `project_id`, `project_document_id` (required), `folder_id` | Move one document to another folder |
| `set_document_category` | `project_id`, `project_document_id` (required), `category_key` | Change or clear one document's category |
| `list_categories` | `project_id`, `include_deleted` | Project categories (`id`, `key`, `name`, `description`, `deleted`). Look up the key to use as `category_key` in a classify stage spec here |
| `create_category` | `project_id`, `name` (required), `description` | Create a category and return the server-issued `key` with `created: true`. If the name already exists, nothing is created and an error carrying the existing key is returned. Requires the `flow.edit_run` permission |
| `list_documents` | `project_id`, `folder_id`, `include_subfolders`, `flow_status`, `query`, `cursor`, `limit` | Page through documents in a folder (optionally including subfolders): name, uuid, status, and latest run result. For matching local originals and checking progress. Documents never run have `flow_status=UPLOADED` |
| `run_documents` | `project_id`, `document_uuids` or `folder_id` (+`include_subfolders`, `include_failed`, `cursor`), `max_count` | Send already uploaded documents to the workflow, up to `max_count` (default 50, maximum 200) per call. The scope matches `list_documents` (`folder_id=0` is the root; with `include_subfolders=true` it is the whole project). Does not change the automatic run mode. Folder mode leaves out documents that previously failed or were stopped, and sends them again only with `include_failed=true`. When folder mode reaches the limit it returns `next_cursor`; pass it as the next call's `cursor` to continue. Returns skipped documents and the reasons |
| `download_zip` | `project_id`, `kind` (`originals`, `results`, `analysis`), `document_ids`, `folder_ids`, `output_dir`, `timeout_seconds` | Download the originals, completed results or analysis output of documents and folders (including subfolders) as one ZIP and return its path. `results` is the output of the workflow's final block, only for documents whose workflow has finished; documents awaiting review are left out (get their pre-review output with `analysis`). `analysis` is the ZIP the document analysis block produced, as is (auto-corrections applied, review edits not applied, page images and `.tex` included); documents still running or awaiting review are included once this run's analysis has finished. Documents without that output are left out; if all are left out, the call fails with an error saying there is nothing to download and saves no file. AIDF hands the ZIP over through a one-time download ticket that lasts about a minute; if the error says it expired, call again |
| `stop_all` | `project_id` | Turn off automatic runs and stop all waiting and in-progress documents |
| `resume_all` | `project_id` | Send all unprocessed documents and **turn on automatic runs**. To send only some in batches, use `run_documents` |
| `list_stages` | — | Catalog of stages usable in a spec (input and output slots, default input/output, options). The server returns only the blocks the key owner can use |
| `list_flows` | `project_id` | Flows in the project (id, name, whether active) |
| `get_active_flow` | `project_id` | The active flow. `active_flow_id` is `null` if there is none |
| `set_active_flow` | `project_id`, `flow_id` (required) | Change the active flow. Applies **to newly arriving documents**. Requires the `flow.edit_run` permission |
| `list_runs` | `project_id`, `cursor`, `limit` (1–100) | Documents currently running (`running`) or waiting (`queued`). Continue with `next_cursor` |
| `describe_flow` | `flow_id` (the active flow if omitted), `project_id` | Summary of the flow's declarative DAG spec (`revision`, `stages`). If it cannot be expressed as a spec, `manual: true` and `reasons` |
| `list_traces` | `flow_id` (required), `page`, `size` (1–100), `status` (`ok`, `error`, `unset`), `start_time`, `end_time` | The flow's run history. Non-admins see only their own runs |
| `get_trace` | `flow_id`, `trace_id` (required) | Per-stage detail of one run (`spans`) |
| `get_trace_nodes` | `flow_id`, `trace_id` (required), `node_id` | Preview of per-stage results (truncated values, `truncated`). `node_id` is the stage id in the spec |
| `apply_flow_spec` | `flow_id`, `revision`, `stages` (required), `dry_run` (default `true`) | Replace the flow with a whole spec. By default it only validates and reports what would change (`changes`) without saving. Spec errors come back as `valid: false` and `errors[{code, stage, key, detail}]`. Requires the `flow.edit_run` permission |
| `create_flow_from_spec` | `name`, `stages` (required), `project_id`, `description`, `dry_run`, `activate` | Create a new flow from a spec. The active flow changes only with `activate: true`. Calling it again creates another flow |
| `test_run` | `flow_id` (required), `path` or `document_uuid` (exactly one), `wait` (default `true`), `timeout_seconds` | Test-run a flow on one file or one existing document. Production document states, webhooks, and automatic runs are not affected. Test documents stay in the project's "테스트" (Test) folder. When it finishes it returns `status` and `run_id`. On timeout it returns `status: "timeout"` and `run_id`, not an error. Requires the `flow.edit_run` permission |
| `test_run_status` | `flow_id`, `run_id` (required), `wait`, `timeout_seconds` | Status of a test run. With `wait: true` it keeps waiting until the run ends |
| `stop_test_run` | `flow_id`, `run_id` (required) | Stop a waiting or running test run. Finished runs are left as they are |
| `list_node_outputs` | `flow_id`, `run_id` (required) | Raw per-stage outputs left by one run (`node_id`, `output_name`, `status`, `size_bytes`, `expires_at`). `status` is `pending`, `stored`, `too_large`, or `expired`. Only project admins can download raw outputs (`can_download`) |
| `download_node_output` | `flow_id`, `run_id`, `node_id`, `output_name` (required), `output_dir`, `timeout_seconds` | Download the untruncated raw output to `output_dir/<uuid>/<node_id>/<output_name>/` and return its `path`. Content is not inlined. Removed automatically after the TTL |

### Workflow spec

Flows are handled only as declarative DAG specs. The raw Langflow graph is never shown.

- `stages[].id` is the node id. Other stages are referenced as `stageId` or `stageId.outputName`.
- When only the default input is connected, use `from`; otherwise use `inputs: {slot: reference}`. List inputs take a list of references.
- A password field is `{"$masked": true}` when it has a value and `null` when empty.
- A flow that cannot be expressed as a spec returns only `manual: true` and `reasons`. This is not an error.

To change a flow through its spec, follow these steps. There is no operation that edits a single node.

1. Read it with `describe_flow` to get `revision` and `stages`.
2. Edit `stages`. Missing stages are removed, and ids not in the flow become new stages. A stage's type (`stage`) cannot change. Only the options you write are changed. `{"$masked": true}` means "keep the secret value", so leave it as is.
3. Call `apply_flow_spec` without `dry_run` to validate. If there are `errors`, fix them using `stage` (the stage id) and `key` (`from`, `inputs.<slot>`, `options.<option>`, and so on).
4. Have the user confirm `changes`, then call it again with `dry_run: false`. The `revision` and `stages` in the response are the starting point for the next edit.

- If the console editor or another apply saved the flow after you read it, the call is rejected with `REVISION_CONFLICT`. Read it again and redo the edit.
- `manual` flows are rejected with `FLOW_MANUAL`. They can only be edited in the AIDF console editor.

### Testing an edited flow

1. Pass `flow_id` and either `path` (a file on the computer running the MCP server) or `document_uuid` (an existing document in the same project) to `test_run`. The flow runs in its last saved state, whether or not it is active.
2. When it finishes, pass the `run_id` as the `trace_id` of `get_trace` and `get_trace_nodes` to see per-stage status and results. The `run_id` is the run history id.
3. If you get `status: "timeout"`, call `test_run_status` with the same `run_id` and `wait: true`. Calling `test_run` again starts another run.
4. If you need a stage's untruncated raw result, list them with `list_node_outputs` for the same `run_id` and download those with `status: "stored"` through `download_node_output`. `node_id` is the stage id in the spec, and `output_name` is the output name from `list_stages`.

The final states are `succeeded`, `review_pending`, `failed`, and `cancelled`. Failures also come back as a state, not an error, so look up the failed stage in the run history.

- Runs use documents in the "테스트" (Test) folder at the project root. When you pick an existing document, a copy runs and the original is unchanged. Test documents are not deleted automatically.
- Documents in folders with restricted visibility are rejected with `TEST_RUN_SOURCE_RESTRICTED`. Upload that file with `path` and test it that way.
- Credits are consumed as in production runs.
- Raw outputs can be downloaded for 7 days after they are stored (server setting). After that they are `expired` and rejected with `NODE_OUTPUT_EXPIRED`; run again. While still uploading, the response is `NODE_OUTPUT_PENDING`; call again shortly. Outputs larger than the storage limit (512 MiB per output) stay `too_large` and cannot be downloaded.

## Usage notes

Behavior confirmed in end-to-end tests against a real AIDF server.

- **Results are nested ZIPs, but the server unpacks the inner ones.** An AIDF export contains `text_results.zip` (docinfo.xml plus per-page `.xml`/`.md`/`.json`/`.tex`) and `image_results.zip` (page PNGs) as ZIPs inside it. `result_files` lists the extracted files under `text_results/…` and `image_results/…`, so read them directly (for example `text_results/*_0001.md`). You do not need to `unzip` anything.
- **Results are kept for 24 hours** (the default `AIDF_RESULT_TTL`). Result files are saved under `AIDF_OUTPUT_DIR/<document_uuid>/` (or the `output_dir` a tool call names) and deleted automatically after the TTL, so copy them if you need them longer.
- **Only directories aidf created are cleaned up.** Every result directory gets a `.aidf-result` marker file, and the TTL cleanup deletes a `<uuid>` subdirectory of the output directory only when it holds that marker. Other UUID-named directories are never touched, even if a tool call points `output_dir` at a folder full of them. Result directories made by aidf 0.4.4 or earlier have no marker, so they are no longer deleted automatically; remove them by hand. To keep a directory past the TTL, delete its marker.
- **Requests stay on `base_url`.** A redirect to another scheme, host, or port is not followed, so the API key is never sent anywhere else.
- **The project is resolved in the order explicit `project_id` → default project (see Configuration) → automatically, when the key's user owns exactly one project.** If the user owns only one project, it works with no configuration; with several, an error listing them is returned, so set a default with `aidf config set project <id>`. Projects the user joined as a member are never picked automatically, so pass `project_id` or set them as the default.
- **A single "upload → analyze" workflow per project is assumed.** The target project must already have an **active flow** that processes uploaded documents, configured in the console (creating and selecting flows is outside the scope of this server). Without one, an explicit error is returned instead of a silent failure. The result format is determined by the active flow. Flows that include HITL review return the `review_pending` state; retrieve the results with `check_result` after the review is done.
- **Run large document sets in batches with `run_documents`.** For analyses that a single worker processes one by one, such as captioning, each document's wait limit counts from when it enters the queue, so putting thousands of documents in at once makes the later ones fail on timeout. Call `run_documents(folder_id, max_count)`; if `limit_reached`, call again with the same arguments plus `cursor=next_cursor`, and it continues N documents at a time. The cursor picks documents after the last one the previous call sent (that is, documents uploaded earlier). Documents uploaded while you follow the cursor are left out of the loop, so call once more without `cursor` when you are done. Documents not in any folder are sent the same way with `folder_id=0` (the root), and the whole project with `folder_id=0, include_subfolders=true`. Documents that previously failed or were stopped (`FAILED`, `STOPPED`, `CREDIT_EXHAUSTED`) are left out by default (`skipped_counts.PREVIOUSLY_FAILED`), so the same documents are not picked every time. To run them again, pass `include_failed=true`, and in that case always pass `next_cursor`. Otherwise, the newest documents that fail immediately are picked on every call and the loop never moves on (this needs an AIDF server that supports the cursor; older servers do not return `next_cursor`). `sent_count` is the number of documents AIDF accepted for the run. Current AIDF servers respond once the documents are queued and start the workflow afterwards, so a document the workflow refuses to start still counts and becomes `FAILED` shortly after the call; older servers report such documents as `FAILED` in the `run_documents` message right away. See the cause of a failure in `flow_error_message` from `list_documents`, and track progress with `list_documents(flow_status=...)`. `list_documents` and `run_documents` need an AIDF server that supports selective document runs. Older servers reject `run_documents` requests with 400 (an error that points to the server version), and silently ignore `include_subfolders` and `flow_status=UPLOADED` in `list_documents`, returning results without subfolder or never-run documents (for example, zero results).
- **A workflow that produces no result makes `parse_file` and `check_result` fail with `409 NO_FINAL_RESULT`.** This happens when the workflow ends with a block such as data input or file format detection. Waiting or running again will not produce a result, so do not retry; end the workflow with a block that produces a result.
- **When the server cannot be reached, the tool error starts with `server_unreachable:`.** This happens on connection refused, DNS failure, or connection timeout. The message shows the address used and where it came from (the `--base-url` flag, `AIDF_BASE_URL`, `base_url` in the configuration file, or the default). The request never reached the server, so write tools did not take effect either. Do not repeat the same call; check that the server is running and the address is right. Change the MCP server's address with the registration's `args` (`--base-url`), its `env` (`AIDF_BASE_URL`), or `aidf config set base_url`, then restart the client.
- **The API key acts with all of its user's project permissions.** If you put `AIDF_API_KEY` in the `env` of an MCP registration, do not commit that configuration file to a repository. Prefer `aidf login` where possible.
