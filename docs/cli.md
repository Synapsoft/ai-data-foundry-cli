# aidf CLI

`aidf` is a CLI for the AIDF public REST API. It runs from a terminal, scripts, or cron. To run it as an MCP server, use `aidf mcp`. See the [MCP guide](mcp.md).

## Installation

To install with an agent, ask:

```
Read https://synapfoundry.ai/static/mcp/install.md and install the aidf CLI
```

For a manual install, follow [the aidf section of the public install guide](https://synapfoundry.ai/static/mcp/install.md).
Read `version`, `baseUrl`, and `assets` from `latest.json`, then download the asset named below and
`<baseUrl>checksums.txt`. If the release is an older one without aidf assets, stop.
Each archive contains the `aidf` binary with `LICENSE` and `THIRD_PARTY_NOTICES` (license texts of the bundled Go modules).

| OS | Architecture | Download URL (`<ver>` is the manifest version) |
|---|---|---|
| macOS | Intel | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_darwin_amd64.tar.gz` |
| macOS | Apple Silicon | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_darwin_arm64.tar.gz` |
| Linux | x86_64 | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_linux_amd64.tar.gz` |
| Linux | aarch64/arm64 | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_linux_arm64.tar.gz` |
| Windows | x64 | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_windows_amd64.zip` |
| Windows | ARM64 | `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_windows_arm64.zip` |

**Before extracting**, pick the single line in `checksums.txt` whose file name matches exactly and
verify it with `sha256sum -c` on Linux or `shasum -a 256 -c` on macOS.
On Windows, compare the output of `Get-FileHash -Algorithm SHA256` with that line's hash.
Stop if the line is missing, duplicated, or the hash differs. The full commands are in the install guide.

On macOS/Linux, install to `~/.local/bin/aidf` and add
`export PATH="$HOME/.local/bin:$PATH"` to your shell profile.
On macOS, clear the unsigned-binary warning after checksum verification with
`xattr -d com.apple.quarantine ~/.local/bin/aidf`.
On Windows, extract to `%LOCALAPPDATA%\Programs\aidf` and add that directory to the user PATH.
Also update `$env:Path` in the current PowerShell or open a new terminal. Check that it runs with `aidf version`.

## Update

- `aidf update --check` checks the latest release on the public mirror. If the mirror's version is not newer than the current one, it does not check the release assets, reports "Already up to date.", and exits with code 0 (the same goes for `update` and `update --with-plugin`; `--with-plugin` leaves the plugin unchanged because there is no matching public plugin, says so on stderr, and `plugin_updated` in `--json` is `false`).
- `aidf update` replaces the current executable. If you installed the binary with a package manager, update it with that manager.
- `aidf update` also replaces the skill installed with `aidf skill install` with the new CLI's skill. It only replaces the default folders aidf created (`~/.claude/skills/aidf`, `~/.agents/skills/aidf`), and leaves them alone if the version is the same. A folder installed with `--dir` is replaced by running `aidf skill install --dir` again. The replaced folders are listed in `skills_updated` in `--json`.
- `aidf update --with-plugin` also updates the Codex plugin (from the marketplace) to the same release.
- On Windows, if the process was killed during replacement and `aidf.exe` is missing, rename `aidf.exe.old` in the same folder to `aidf.exe`.

After a regular command succeeds, aidf checks the latest release once a day and prints a notice to stderr if a new release exists. If the check fails, it retries after one hour. Turn off the automatic check with `--quiet` or `AIDF_UPDATE_CHECK=false`.

## Installing the skill

`aidf skill install` installs the aidf agent skill bundled in the binary into the user skill folder. The skill version always matches the CLI version.

| Flag | Install location |
|---|---|
| none | Every agent found (Claude Code if `~/.claude` or `CLAUDE_CONFIG_DIR` exists, Codex if `~/.codex` or `CODEX_HOME` exists) |
| `--claude` | `$CLAUDE_CONFIG_DIR/skills/aidf`, default `~/.claude/skills/aidf` |
| `--codex` | `~/.agents/skills/aidf` |
| `--dir <folder>` | `<folder>/aidf` |

- The installed CLI version is written to `.aidf-install` in the folder. A folder with the same name but without this file is not replaced and the command fails with an error. Only `--force` replaces it.
- `--refresh` rewrites only the default folders aidf created whose version differs. `aidf update` uses this behavior.
- It creates the new folder alongside and then swaps it in by renaming, so no files from the previous version are left behind.
- `--json` is `{"version": "...", "installed": [{"host": "claude", "path": "...", "previous_version": "..."}]}`.

If you also have the skill installed through the plugin (marketplace), the same skill shows up twice. Use only one.

## Quick start

```sh
aidf login                      # enter the key at the prompt (hidden)
echo "$KEY" | aidf login        # pipe it in (for scripts)
aidf config set project P1abc   # default project
aidf projects                   # projects you own
aidf flow active                # check the existing active flow
aidf flow use parse             # create one only in a new project without an active flow
aidf parse contract.pdf --dest out # full results under out/contract/ (with --output md, just out/contract.md)
```

## Commands

| Command | What it does |
|---|---|
| `aidf login` | Reads an API key, verifies it with `GET /projects/summary`, then saves it. Reads from stdin when stdin is not a terminal; otherwise prompts without echo. Does not save on 401. |
| `aidf logout` | Removes the key from both the keyring and the credentials file. If there was no key to remove, it says so on stderr (exit code 0). |
| `aidf projects` | Project list. Default is an `ID NAME` table. |
| `aidf config list` | Shows every value in the config file. |
| `aidf config get <key>` | One config value. |
| `aidf config set <key> <value>` | Saves a config value. An empty string removes it. |
| `aidf parse <file…>` | Upload → run → wait → fetch results in one step. See "parse" below. |
| `aidf submit <file…>` | Uploads and starts a run only. Does not wait. One `document_uuid` line per file on stdout. |
| `aidf wait <uuid…>` | Waits until done. Does not download results. One line of `<uuid>`, tab, `<outcome>` on stdout. The exit code tells the outcome. |
| `aidf status <uuid>` | Checks status once. One line of `<server status>`, tab, `<category>` on stdout. Categories are `in_progress`, `succeeded`, `review_pending`, `failed`, `unknown`. The server also reports a stop (`jobs pause`) or running out of credits as `failed`, so the failure reason code the server gave (`STOPPED` and so on) is shown on stderr as `Failure reason:` and included as `failure` in `--json`. |
| `aidf result <uuid>` | Fetches results into `--dest`. See "Result flattening" below. Prints created file paths on stdout. |
| `aidf upload <file>` | Uploads only (no run). Prints `document_uuid` on stdout. |
| `aidf download <uuid>` | Saves the result ZIP unextracted as `--dest/<uuid>.zip`. Prints the path on stdout. |
| `aidf download (--originals \| --results \| --analysis) [--document <id,…>] [--folder <id,…>]` | Downloads originals (`--originals`), completed results (`--results`) or analysis output (`--analysis`) of several documents and folders as one ZIP at `--dest/originals.zip`, `--dest/results.zip` or `--dest/analysis.zip`. Folders include subfolders. See "Documents and folders" below. Prints the path on stdout. |
| `aidf documents` | Project documents. Default is a `PROJECT_DOCUMENT_ID DOCUMENT_ID DOCUMENT_UUID NAME FOLDER STATUS` table. Default scope is the root (documents not in any folder); `--recursive` includes subfolders. If there is a next page, prints the `--cursor` value to stderr. |
| `aidf doc move <projectDocumentId>` | Moves a document to the `--folder` folder, or to the root if omitted. Prints `<projectDocumentId>`, tab, destination folder id (`root` for the root) on stdout. |
| `aidf doc category <projectDocumentId> (<categoryKey> \| --clear)` | Changes a document's category, or clears it with `--clear`. Prints `<key>`, tab, `<name>` on stdout (empty with `--clear`). |
| `aidf folder list` | Folder list. Default is directly under the root; `--parent` for a lower level, `--all` for everything. `ID NAME PARENT` table. |
| `aidf folder create <name>` | Creates one folder. Creates a new one even if the name exists. Prints the new folder id on stdout. |
| `aidf folder create-path <path…>` | Creates paths like `/bylaws/history/annex` in one call (100 per call, up to 20 levels deep). Creates new ones even if names exist. Prints `<path>`, tab, `<folder id>` lines on stdout. |
| `aidf folder move <folderId>` | Moves a folder under `--parent`, or to the root if omitted. Prints `<folderId>`, tab, parent folder id (`root` for the root) on stdout. |
| `aidf folder delete <folderId> [--recursive [--confirm-subfolders N --confirm-documents M]]` | Deletes an **empty** folder by default; if it holds subfolders or documents, nothing is deleted and it exits 6. `--recursive` alone shows the subfolder and document counts and exits 2. With those counts in `--confirm-subfolders` and `--confirm-documents`, it deletes the folder with every subfolder and document in it, like the web file screen; if the counts changed, nothing is deleted (`confirm_count_mismatch`, 2). stdout: the deleted folder id. |
| `aidf jobs stop-all --yes` | Turns off auto-run for the project and stops every queued or processing document. Without `--yes` no request is sent. Prints the number of stopped documents on stdout. |
| `aidf jobs resume-all --yes` | Turns on auto-run for the project and sends every unprocessed document to the workflow. Documents uploaded afterwards also run automatically. Without `--yes` no request is sent. Prints the number of documents sent on stdout. |
| `aidf flow presets` | Presets you can create a flow from. Default is a `NAME TITLE DESCRIPTION` table. |
| `aidf flow use <preset>` | If there is no active flow, creates one from the preset and makes it active. If there is one, creates nothing. See "flow use" below. Prints the flow id used for runs on stdout. |
| `aidf flow list` | Project flows. Default is an `ID NAME ACTIVE UPDATED` table with `*` on the active flow. |
| `aidf flow active` | The active flow. One line of `<id>`, tab, `<name>` on stdout. If none, stdout is empty and a notice goes to stderr (exit code 0). |
| `aidf flow activate <flowId>` | Changes the active flow. Applies to newly arriving documents; already processed documents are not rerun. Requires the `flow.edit_run` permission. Prints the active flow id on stdout. |
| `aidf flow describe [<flowId>]` | Prints the flow spec as YAML. Without flowId, the active flow. See "flow describe" below. |
| `aidf flow apply <spec file\|->` | Changes a flow from a spec file. See "flow apply" below. Prints the new revision on stdout (with `--dry-run`, a `CHANGE NODE` table of changes). |
| `aidf flow create --spec <spec file\|->` | Creates a new flow from a spec file. Changes the active flow only with `--activate`. Prints the new flow id on stdout (with `--dry-run`, a `CHANGE NODE` table). |
| `aidf flow stages` | Catalog of stages usable in a spec. Default is a `STAGE COMPONENT INPUTS OUTPUTS` table. The server returns only the blocks the key owner can use (all blocks for an ADF global admin; for everyone else, including project admins, the blocks regular users see in the workflow editor). An existing flow that contains stages not in this list still works with `flow describe`, `apply`, and `test`. |
| `aidf flow traces <flowId>` | The flow's run history (newest first). Default is an `ID STATUS START LATENCY_MS FILE` table, with the total count and page count on stderr. |
| `aidf flow trace <flowId> <traceId>` | Per-stage details of one run. Default is a `NAME STATUS LATENCY_MS` table. When a stage name is a translation key (`component.AnalyzeDocument.display_name`), the table shows only the component name (`AnalyzeDocument`) (same for `doc trace`; `--json` keeps the original). With `--nodes` or `--node`, a per-stage result table `NODE_ID NAME STATUS LATENCY_MS ERROR`. |
| `aidf flow test <flowId\|--active> (<file> \| --document <uuid>)` | Test-runs a flow on one file or one existing document and waits. The test document stays in the project's "테스트" (test) folder; it is not deleted automatically. The status of production documents, webhooks, and auto-run does not change. See "flow test" below. One line of `<runId>`, tab, `<status>` on stdout. |
| `aidf flow test-status <flowId> <runId>` | Checks a test run's status once (exit code 0). With `--wait`, waits until done and uses the same exit codes as `flow test`. Stdout is the same as `flow test`. |
| `aidf flow test-stop <flowId> <runId>` | Stops a queued or running test run. A finished run is left as is and its current status is printed. Stdout is the same as `flow test`. |
| `aidf flow outputs <flowId> <runId>` | List of raw per-stage outputs left by a run. Default is a `NODE_ID OUTPUT STATUS SIZE TYPE EXPIRES` table. For non-admins, stderr says raw outputs cannot be downloaded. See "flow output" below. |
| `aidf flow output <flowId> <runId> (<nodeId> <outputName> \| --all)` | Downloads the untruncated raw output to `<dest>/<nodeId>/<outputName>/<file name>`. Prints each saved path on stdout, one per line. |
| `aidf category list` | Project categories. Default is a `KEY NAME DESCRIPTION DELETED` table. See "category" below. |
| `aidf category create --name <name>` | Creates a category. Prints the server-issued key on stdout. If the name already exists, creates nothing and exits with code 6. |
| `aidf category update <key>` | Changes a category's name and description. The key stays the same. Prints the key on stdout. |
| `aidf category delete <key>` | Deletes a category. Does not delete it if a document or role uses it. Prints the key on stdout. |
| `aidf runs` | Documents currently running (`running`) or queued (`queued`). Default is a `DOCUMENT_UUID NAME STATUS FLOW LAST_RUN` table. If there is a next page, prints the `--cursor` value to stderr. |
| `aidf doc external-ids <projectDocumentId>` | **Replaces** a document's external IDs (key-value pairs such as a statute ID or serial number) as a whole. Keys not given are removed. Prints the saved external IDs as a `KEY VALUE` table (sorted by key) on stdout. See "doc external-ids" below. |
| `aidf selection create` | Creates a selection (a snapshot that fixes a set of documents at a point in time) from conditions. One line of `<selectionId>`, tab, `<status>` (if ready, a tab and the count) on stdout. See "selection" below. |
| `aidf selection combine <difference\|intersection> <leftId> <rightId>` | Creates a new selection from the difference (documents only in left) or intersection of two ready selections. Stdout is the same as `selection create`. |
| `aidf selection list` | Selections (newest first). Default is an `ID STATUS TOTAL CREATED EXPIRES` table. If there is a next page, prints the `--cursor` value to stderr. |
| `aidf selection get <selectionId>` | One selection. An `ID STATUS TOTAL CREATED EXPIRES` row, a blank line, then a `STATUS COUNT` table of counts by status at snapshot time. |
| `aidf selection items <selectionId>` | Documents in a selection. Default is a `DOCUMENT_UUID NAME PRESENT SNAPSHOT_STATUS STATUS FAILURE_CODE` table. The first page prints the total count to stderr. |
| `aidf selection recompute <selectionId>` | Recounts documents whose processing status changed or that disappeared since the snapshot. Does not change the items. One line of `<status>`, tab, `<changedCount>`, tab, `<missingCount>` on stdout. |
| `aidf batch start <rerun\|bundle\|move\|report>` | Starts a batch job on a selection (rerun, bundle of failed originals, folder move, status report). Does not wait. One line of `<jobId>`, tab, `<status>` on stdout. See "batch" below. |
| `aidf batch list` | Batch jobs (newest first). Default is an `ID KIND STATUS PROCESSED TOTAL CREATED` table. If there is a next page, prints the `--cursor` value to stderr. |
| `aidf batch get <jobId>` | One batch job. Default is a single `ID KIND STATUS PROCESSED TOTAL SENT FAILED SKIPPED` row. Exit code 0 regardless of status. |
| `aidf batch results <jobId>` | Result files. Default is a `NAME SIZE PART DOCUMENTS TYPE` table. |
| `aidf batch download <jobId> (<name…> \| --all)` | Downloads result files to `<dest>/<jobId>/<name>`. Prints each saved path on stdout, one per line. |
| `aidf batch cancel <jobId>` | Cancels a batch job. If running, it stops after the current chunk. One line of `<jobId>`, tab, `<status>` on stdout. |
| `aidf analyzer analyze <documentUuid>` | Analyzes an uploaded document directly with the analysis engine (docu-analyzer) and saves the result ZIP to `<dest>/<uuid>.analysis.zip`. Skips the workflow and uses credits. Prints the path on stdout. See "analyzer" below. |
| `aidf analyzer enable-review <documentUuid>` | Turns on review for a document. Prints the uuid on stdout. |
| `aidf analyzer status` | Analysis engine status. Prints the server JSON indented (one line with `--json`). |
| `aidf ontology create <file\|->` | Registers an ontology definition JSON (the value you put in the KG node's "ontology definition" box) as a draft, unchanged. Prints the draft uuid on stdout. Registering alone does not affect extraction. See "ontology" below. |
| `aidf ontology list` | The project's ontology drafts. Default is a `UUID NAME ITEMS CREATED` table. |
| `aidf ontology get <uuid>` | Review status of each schema item in a draft. Default is an `ITEM_ID KIND ITEM_KEY STATUS` table. `--json` also includes the full definition. |
| `aidf ontology confirmed` | The project's confirmed ontology. Default is a `KIND ITEM_KEY` table, with the number of confirmed schema items and confirmed alignment rules on stderr. |
| `aidf ontology approve <uuid> <itemId…>` | Promotes draft items to the confirmed ontology. Prints `<itemId>`, tab, `<status>` per item on stdout. |
| `aidf ontology reject <uuid> <itemId…>` | Rejects draft items. Stdout is the same as `approve`. |
| `aidf doc summary` | Project document summary. The first stdout line has the total count and the count completed on the current version, followed by "Recent uploads" (5) and "Recent results" (7) `PROJECT_DOCUMENT_ID DOCUMENT_ID UUID FLOW_STATUS NAME` tables. |
| `aidf doc detail <documentUuid>` | One document's status, last run, failed stage, external IDs, and folder path. `KEY VALUE` table (empty values as `-`). No run log. |
| `aidf doc trace <projectDocumentId>` | Per-stage record (trace) of the document's **last run**. `NAME TYPE STATUS LATENCY_MS ERROR` table (child stages indented), with run id, status, and flow version on stderr. This is not a status-change history. |
| `aidf doc rename <documentId> <name>` | Renames a document. `documentId` is the `document_id` (the `DOCUMENT_ID` column) and is project-independent. Prints `<documentId>`, tab, `<new name>` on stdout. |
| `aidf doc delete <projectDocumentId> --yes` | Removes a document from the project. The original document and file stay on the server, but this cannot be undone from the CLI. Without `--yes` no request is sent. Prints `<projectDocumentId>` on stdout. See "Documents and folders" below. |
| `aidf doc pages-download <projectDocumentId>` | Saves the latest version of each page (review applied, rejected pages excluded) as a ZIP at `<dest>/<projectDocumentId>.pages.zip`. This is not the original file (use `download --originals` for that). Prints the path on stdout. |
| `aidf doc upload-limits` | Maximum upload file size. Prints the byte count on stdout. |
| `aidf jobs pause <documentUuid> --yes` | Stops one document. It becomes `STOPPED` regardless of its current state, and its queued jobs are removed. Finished documents are overwritten to `STOPPED` too and must be rerun to recover, so without `--yes` no request is sent. Prints the uuid on stdout. |
| `aidf jobs get <jobId>` | Status of one worker job (upload storage or analysis). `ID FEATURE STATUS CREATED COMPLETED ERROR_CODE` table. This is not a workflow run or a `batch` job. This jobId does not appear in the output of other aidf commands (upload, run, `doc detail`, `jobs pause`), because the server's public responses do not include it. |
| `aidf jobs status` | Project auto-run status. `AUTO_RUN PROCESSING LAST_RUN_AT` table (`AUTO_RUN` is `on` or `off`). |
| `aidf folder tree` | Shows the folders you can see as a tree. `FOLDER ID DOCUMENTS DIRECT` table; the first row `/` is the whole project. `DOCUMENTS` includes subfolders; `DIRECT` is the number of documents directly in that folder. |
| `aidf folder rename <folderId> <name>` | Renames a folder. Prints `<folderId>`, tab, `<new name>` on stdout. |
| `aidf folder access` | Visibility of every folder in the project. `ID NAME PARENT CONFIGURED EFFECTIVE INHERITED GRANTS` table. Requires the `member.manage` permission. |
| `aidf folder inherited-visibility <folderId>` | The parent visibility this folder would follow if its own setting were removed. `SCOPE SOURCE_FOLDER_ID SOURCE_FOLDER GRANTED_USER_IDS` table. Requires `member.manage`. |
| `aidf folder visibility <folderId> --scope <all\|owner\|member> --yes` | Changes a folder's visibility. Requires `member.manage`. Because it changes a visibility policy, the request is sent only with `--yes` (granted members of subfolders may also be cleaned up). Prints `<folderId>`, tab, the saved scope (`none` if cleared with `all`) on stdout. See "Folder visibility" below. |
| `aidf review tasks` | Review tasks assigned to the API key user (across projects). Default is a `PROJECT PROJECT_DOCUMENT_ID NAME ASSIGNED REVIEW_REQUESTS REJECTED` table. See "review pages" below. |
| `aidf review pages <projectDocumentId>` | Per-page review status of a document. Default is a `PAGE STATUS LOCK_VERSION REVIEWER APPROVER MODIFIED AI_CONFIDENCE UPDATED` table, with the document name and whether the review/approval stages and AI confidence are on, on stderr. If a converted document has no pages yet, the server creates them at this point. |
| `aidf review stats <projectDocumentId>` | Page count per status for a document. Default is a `STATUS COUNT` table, with the total page count on stderr. |
| `aidf review page <projectDocumentId> <pageNum>` | Metadata of one page. Default is a `KEY VALUE` table (`STATUS`, `LOCK_VERSION`, `ROLE`, and so on). With `--xml-out`, writes the page XML to that file (`-` for stdout). |
| `aidf review confidence <projectDocumentId> [<pageNum>]` | AI confidence results. Without a page, a `PAGE_ID AI_CONFIDENCE` table; with a page, a `SEVERITY CATEGORY TAG CHILD_INDEX HINT` table of flagged blocks, plus status, confidence, and overall comment on stderr. |
| `aidf review rejudge <projectDocumentId> --yes` | Re-runs AI confidence only for pages without a result. Because it costs LLM usage, without `--yes` no request is sent. One line of `<enqueued>`, tab, `<target page count>` on stdout. |
| `aidf review history <projectDocumentId> <pageNum>` | Submit and reject history of a page. Default is a `CREATED ACTION ACTOR COMMENT` table. With `--latest submit\|reject`, only the latest of that kind. |
| `aidf review draft <projectDocumentId> <pageNum> --xml <file\|->` | Saves the page's edited XML as a draft (IN_PROGRESS). One line of `<pageNum>`, tab, `<new lockVersion>` on stdout. |
| `aidf review submit <projectDocumentId> <pageNum…>` | Submits pages for review. In a document with the approval stage off, pages go straight to DONE and a follow-up flow may run, so `--yes` is required for multiple pages. For one page, prints `<pageNum>`, tab, `<new lockVersion>`; for several, prints each submitted page number on its own line. |
| `aidf review approve <projectDocumentId> <pageNum…>` | Approves submitted pages (DONE). `--yes` is required for multiple pages. Prints each approved page number on stdout, one per line. |
| `aidf review reject <projectDocumentId> <pageNum…> --comment <reason>` | Rejects submitted pages (REJECTED). `--yes` is required for multiple pages. Prints each rejected page number on stdout, one per line. |
| `aidf review summary` | Review KPIs. Default is a `METRIC MINE PROJECT` table (documents, waiting documents, pages assigned as reviewer/approver, unassigned pages, rejected pages, completion rate). Based on the API key user. See "review status and assign" below. |
| `aidf review folders` | Subfolders that contain review documents. Default is a `FOLDER_ID NAME FILES` table, with the current folder path on stderr. |
| `aidf review files` | One page of review documents. Default is a `PROJECT_DOCUMENT_ID NAME PAGES IN_PROGRESS SUBMITTED REJECTED DONE PROGRESS MINE APPROVAL UPDATED` table. If there is a next page, the `--offset` value goes to stderr. |
| `aidf review assignees <projectDocumentId>` | Members who can be assigned to the document. Default is a `USER_ID NAME REVIEW_ROLE ADMIN ROLE` table. |
| `aidf review settings <projectDocumentId> --approval true\|false` | Turns the document's approval (second review) stage on or off (admin). Turning it off requires `--yes`. Prints `<projectDocumentId>`, tab, `<true\|false>` on stdout. |
| `aidf assign list <projectDocumentId>` | Reviewer and approver per page of a document. Default is a `PAGE_NUM STATE REVIEWER_ID APPROVER_ID UPDATED` table. |
| `aidf assign set <projectDocumentId> <pageNum…> --reviewer <userId> --approver <userId>` | Assigns a reviewer and approver to unassigned pages (admin). Default is a `PAGE_ID REVIEWER_ID APPROVER_ID` table. |
| `aidf assign update <projectDocumentId> <pageNum…> --reviewer <userId> --approver <userId>` | Changes the reviewer and approver of assigned pages (admin). Stdout is the same as `set`. |
| `aidf assign replace <projectDocumentId> <pageNum…> --reviewer <userId> --approver <userId> --yes` | Overwrites page assignments, creating them if missing (admin, requires `--yes`). Stdout is the same as `set`. |
| `aidf assign apply <projectDocumentId> <file\|->` | Overwrites per-page assignments listed in a file in one call (admin, requires `--yes`). Prints the number of saved pages on stdout. |
| `aidf ingestion sources` | The project's ingestion sources. Default is an `ID TYPE NAME STATUS SCHEDULE TARGET_FOLDER LAST_RUN NEXT_RUN LAST_ERROR` table. The server never returns credentials. See "ingestion" below. |
| `aidf ingestion create --type <type> --name <name> --credentials <file\|->` | Creates an external ingestion source (Google Drive, S3, MCP, IMAP mail, web page). The server tries to connect to the source before saving. Prints the new source id on stdout. |
| `aidf ingestion update <sourceId>` | Changes a source's name, credentials, browse settings, or target folder. Sends only what you give. Prints the source id on stdout. |
| `aidf ingestion delete <sourceId> --yes` | Deletes a source and stops scheduled ingestion. Job history and uploaded documents remain. Prints the source id on stdout. |
| `aidf ingestion browse <sourceId>` | The server connects to the external source and shows files and folders one level deep. Default is an `ID KIND NAME MIME_TYPE SIZE MODIFIED` table. If there is a next page, the command to continue goes to stderr. |
| `aidf ingestion schedule <sourceId> (--interval <interval>\|--off)` | Turns scheduled ingestion on or off. Prints the source id on stdout and the next run time on stderr. |
| `aidf ingestion run-now <sourceId> --yes` | Ingests the whole source now. Prints the ingestion job id on stdout. |
| `aidf ingestion collect <sourceId> --items <file\|-> --yes` | Ingests only the selected items (up to 50 per call). Accepts `ingestion browse --json` output as is. Requires `--yes` because it may use credits. Prints the ingestion job id on stdout. The current server may always reject it with 400 (see "ingestion" below). |
| `aidf ingestion jobs` | Ingestion job history (newest first). Default is a `JOB_ID SOURCE_ID SOURCE STATUS MODE TOTAL SUCCESS FAILED SKIPPED CREATED COMPLETED` table. |
| `aidf ingestion job <jobId>` | One ingestion job. Same table as `jobs`. |
| `aidf ingestion items <jobId>` | Items processed by an ingestion job (succeeded, failed, skipped). Default is an `ITEM_ID STATUS REASON NAME SOURCE_ITEM_ID DOCUMENT_UUID PROCESSED` table. |
| `aidf project get` | Project info. Default is a `KEY VALUE` table (`publicId`, `name`, `owner`, `isAdmin`, `downloadEnabled`, `activeFlowId`, and so on). |
| `aidf project create --name <name>` | Creates a project. Prints the new project id (publicId) on stdout. With `--default-flow`, also creates a "parse only" default flow and makes it active. See "project" below. |
| `aidf project update` | Changes the project's name, description, download permission, or auto-assign. Changes only the given values. Admins only. Prints the project id on stdout. |
| `aidf project default-status` | Whether the API key user has a default project. Prints `true` or `false` on stdout. |
| `aidf project create-default --name <name>` | Creates the default project. If one already exists, nothing changes and it exits 6 (`default_project_exists`). Prints the project id on stdout. |
| `aidf project members` | Project members. Default is a `USER_ID NAME STATUS ADMIN ROLE REVIEW_ROLE` table. `USER_ID` is the user id used for review assignment (`assign`). |
| `aidf project member-sources` | Number of ingestion sources registered per member. `USER_ID SOURCES` table. Requires the `member.manage` permission. |
| `aidf project roles` | Project roles. `ID NAME KIND PERMISSIONS CATEGORIES` table. |
| `aidf project permissions` | Permissions that can be granted to custom roles. `KEY GROUP NAME DESCRIPTION` table. Requires the `role.manage` permission. |
| `aidf project access` | The API key user's permissions in this project. A `KEY VALUE` table (owner/admin, role, visible categories), a blank line, then a `PERMISSION` list. |
| `aidf project invitations` | Invitations the API key user sent for this project. `ID EMAIL STATUS REVIEW_ROLE ROLE_ID UPDATED` table. |
| `aidf project accept-invite <token\|->` | Accepts an invitation and joins the API key user to the project. With `-`, reads the token from stdin. Prints the joined project id on stdout. |
| `aidf whoami` | API key user info. `KEY VALUE` table (`userId`, `name`, `role`, `status`, and so on). |
| `aidf credits balance` | Credit balance by source. `SOURCE AMOUNT` table (`WELCOME`, `SUBSCRIPTION`, `ADMIN`, `PURCHASED`, `TOTAL`). |
| `aidf credits history` | Credit earn and spend history (newest first). `ID CREATED ACTION SOURCE AMOUNT FEATURE DOCUMENT` table. If there is a next page, prints the `--cursor` value to stderr. |
| `aidf credits caps` | Caps on purchased credits. `SOURCE CAP` table. |
| `aidf kg runs` | Knowledge graph extraction runs (newest first). `RUN_ID DOCUMENT_UUID DOCUMENT VERSION STATUS NODES EDGES CHUNKS CREATED` table. If there is a next page, prints the `--offset` value to stderr. |
| `aidf kg run <runId>` | One extraction run. A `KEY VALUE` table, a blank line, then a `DISTRIBUTION KEY COUNT` table of predicate, entity type, and chunk type distributions. Full triples and chunks with `--json`. |
| `aidf webhook deliveries` | Webhook delivery history (newest first). `UUID EVENT STATUS ATTEMPTS HTTP TARGET WEBHOOK CREATED` table, with the total count and next `--offset` on stderr. Admins only. |
| `aidf webhook delivery <deliveryUuid>` | Details of one delivery. `KEY VALUE` table. The receiver's raw response (`lastResponseBody`) is printed in quotes. Admins only. |
| `aidf mcp` | Runs the MCP server over stdio. This is the command Claude Code, Claude Desktop, and Codex launch. Reads the key and settings from the same places as other commands (`aidf login`, `config.json`, environment variables). Without a key it writes nothing to stdout and exits with code 3. MCP results go in `<output_dir>/<uuid>/` directories marked with a `.aidf-result` file, and only marked directories are deleted after `AIDF_RESULT_TTL`; result directories made by aidf 0.4.4 or earlier have no marker and are no longer deleted automatically. Details in [mcp.md](mcp.md). |
| `aidf skill install` | Installs the aidf skill bundled in the binary into the Claude Code and Codex user skill folders. See "Installing the skill" below. |
| `aidf version` | Version. |
| `aidf help`, `aidf -h`, `aidf <command> -h` | Help. |

There are two config keys: `base_url` (an http(s) address) and `project` (a project id).

### Per-command flags

| Flag | Command | Default | Meaning |
|---|---|---|---|
| `--output all\|md\|json\|xml\|images\|zip` | `parse`, `result` | `all` | Output to extract. See "Result flattening" below |
| `--dest <dir>` | `parse`, `result`, `download` | `.` | Where to put results. Created if missing |
| `--originals`, `--results`, `--analysis` | `download` | off | Instead of a document uuid, downloads originals, completed results or analysis output of the scope chosen with `--document`/`--folder` as one ZIP. Only one of the three |
| `--document <id,…>` | `download` | none | `document_id` (`DOCUMENT_ID` in `aidf documents`). Comma-separated, repeatable |
| `--folder <id,…>` | `download` | none | Folder id. Includes subfolders. Comma-separated, repeatable |
| `--folder <id>` | `documents`, `doc move` | 0 (root) | Folder to list or move into. 0 is the root |
| `--recursive` | `documents` | off | Includes documents in subfolders. With `--folder 0`, the whole project |
| `--status <status,…>` | `documents` | none | Comma list of `UPLOADED` (not run yet), `PROCESSING`, `CONVERTED`, `CREDIT_EXHAUSTED`, `FAILED`, `PENDING`, `STOPPED`, `REVIEW_PENDING` |
| `--search <query>` | `documents` | none | Search by document name. When set, searches subfolders regardless of `--recursive` |
| `--limit <N>` | `documents` | 100 | Page size (1–100) |
| `--cursor <value>` | `documents` | none | Next page. Give the other conditions the same as for the first page |
| `--clear` | `doc category` | off | Clears the category instead of setting a key |
| `--parent <id>` | `folder list`, `folder create`, `folder create-path`, `folder move` | 0 (root) | Base parent folder |
| `--all` | `folder list` | off | Every folder in the project. Cannot be used with `--parent` |
| `--yes` | `jobs stop-all`, `jobs resume-all` | off | Confirms that you understand the whole project is affected. Input error without it |
| `--timeout <seconds>` | `parse`, `wait`, `flow test`, `flow test-status` | `AIDF_POLL_TIMEOUT` (180) | Maximum time to wait for one document (test run) |
| `--concurrency <N>` | `parse`, `submit` | 4 | Number of files processed concurrently |
| `--force` | `parse`, `submit` | off | Ignores the state file and uploads again |
| `--name <name>` | `flow use` | server default | New flow name |
| `--description <text>` | `flow use` | none | New flow description |
| `--activate` | `flow use` | off | Creates a new flow and makes it active even if an active flow exists |
| `--flow <id>` | `flow apply` | the file's `flow.id` | Flow to apply to. Input error if it differs from the file's `flow.id` |
| `--dry-run` | `flow apply`, `flow create` | off | Shows validation and changes only; saves nothing |
| `--revision <N>` | `flow apply` | the file's `revision` | Applies as if this revision was read |
| `--latest-revision` | `flow apply` | off | Reads and uses the current revision. Overwrites changes made in between |
| `--spec <file\|->` | `flow create` | none (required) | Spec file |
| `--name <name>`, `--description <text>` | `flow create` | the file's `name`, then `flow.name` | New flow name and description |
| `--activate` | `flow create` | off | Makes it the active flow after creating it |
| `--include-deleted` | `category list` | off | Also shows deleted categories |
| `--name <name>` | `category create`, `category update` | none (required for `create`) | Category name. Leading and trailing spaces are trimmed |
| `--description <text>` | `category create`, `category update` | none | Category description. In `update`, `--description ""` clears it |
| `--limit <N>` | `runs` | 50 | Page size (1–200) |
| `--cursor <value>` | `runs` | none | Next page. The value the previous run printed to stderr |
| `--limit <N>` | `batch list`, `selection list`, `selection items` | 50 | Page size (1–200) |
| `--cursor <value>` | `batch list`, `selection list`, `selection items` | none | Next page. The value the previous run printed to stderr |
| `--set <key=value>` | `doc external-ids` | none | External ID to keep. Repeat it. Only the given keys remain; the rest are removed |
| `--clear` | `doc external-ids` | off | Removes all external IDs |
| `--from <file\|->` | `doc external-ids` | none | External ID JSON object file (`-` for stdin). Values must be strings |
| `--folder <id>` | `selection create` | none (whole project) | Target folder |
| `--subfolders` | `selection create` | off | Includes subfolders of `--folder`. Input error without `--folder` |
| `--status <status>` | `selection create` | none | Processing status. Repeat or comma-separate (matches if any matches). `UPLOADED`, `PROCESSING`, `CONVERTED`, `CREDIT_EXHAUSTED`, `FAILED`, `PENDING`, `STOPPED`, `REVIEW_PENDING`. Lowercase is accepted |
| `--flow-version <id>` | `selection create` | none | Exact match on the flow version id that ran |
| `--since <time>`, `--until <time>` | `selection create` | none | Last run time at or after / before. ISO 8601 or a duration such as `24h` |
| `--external-id <k=v>` | `selection create` | none | External ID. `key=value` is an exact match; `key=prefix*` is a prefix match |
| `--from-selection <id>` | `selection create` | none | Narrows to documents in this selection |
| `--from-job <id>` | `selection create` | none | Narrows to the item documents of this batch job |
| `--outcome sent\|failed\|skipped` | `selection create` | none | Only `--from-job` items with this outcome. Input error without `--from-job` |
| `--wait` | `selection create`, `selection combine` | off | Waits until building finishes |
| `--timeout <seconds>` | `selection create`, `selection combine` | `AIDF_POLL_TIMEOUT` (180) | Maximum time to wait with `--wait` |
| `--selection <id>` | `batch start` | none (required except for `report`) | Target selection. For `report`, omit it for the whole project |
| `--confirm-count <N>` | `batch start` | none | The selection count you checked. If it differs from the current count, the job does not start (`confirm_count_mismatch`). Use only with `--selection` |
| `--allow-unknown-version` | `batch start rerun` | off | Runs even if the active flow version cannot be confirmed. Also reruns every same-flow document whose version cannot be compared |
| `--target-folder <id>`, `--target-path <path>` | `batch start move` | none (one is required) | Destination folder. A path joins folder names with `/` (`/forms/2024`; `/` is the root) |
| `--create-path` | `batch start move` | off | Creates `--target-path` if missing (project admins only) |
| `--dest <dir>` | `batch download` | `.` | Where to put result files. Writes to `<dest>/<jobId>/<name>` |
| `--all` | `batch download` | off | Downloads every file in the result list instead of named ones |
| `--format json\|md\|xml` | `analyzer analyze` | server default (`json`) | Result format. Repeat or comma-separate |
| `--parser da\|docling\|mineru` | `analyzer analyze` | server default (`da`) | Analysis parser |
| `--dest <dir>` | `analyzer analyze` | `.` | Where to put the result ZIP |
| `--timeout <seconds>` | `analyzer analyze` | `AIDF_ZIP_TIMEOUT` (1800) | Maximum time to wait for analysis and transfer |
| `--approval true\|false`, `--ai-confidence true\|false` | `analyzer enable-review` | none (keep current) | Whether to turn on the approval stage and AI confidence. Sends only what you give |
| `--name <name>` | `ontology create` | the definition's `name` | Draft name (human label) |
| `--source-document <uuid>` | `ontology create` | none | Document this draft came from. If the document does not exist, the server saves without the source |
| `--page <N>` | `flow traces` | 1 | Page |
| `--size <N>` | `flow traces` | 20 | Page size (1–100) |
| `--status ok\|error\|unset` | `flow traces` | none | Filter by status |
| `--since <time>`, `--until <time>` | `flow traces` | none | After / before this time. ISO 8601 or a duration such as `24h` (that long before now) |
| `--nodes` | `flow trace` | off | Shows a per-stage result preview |
| `--node <stage id>` | `flow trace` | none | Shows only that stage's result. Turns on `--nodes` too |
| `--active` | `flow test` | off | Tests the project's active flow instead of a flowId |
| `--document <uuid>` | `flow test` | none | Tests with an existing document in the same project instead of a file |
| `--wait`, `--no-wait` | `flow test` | `--wait` | Whether to wait until done. `--no-wait` only starts it. Input error if both are given |
| `--wait` | `flow test-status` | off | Keeps waiting until done |
| `--dest <dir>` | `flow output` | `.` | Where to put outputs. Created if missing |
| `--all` | `flow output` | off | Downloads every downloadable (`stored`) output instead of a `nodeId`/`outputName` |
| `--yes` | `doc delete` | off | Confirms removing the document from the project. Input error without it |
| `--yes` | `jobs pause` | off | Confirms that finished documents also become `STOPPED`. Input error without it |
| `--type all\|xml\|json\|md` | `doc pages-download` | `all` | Format to download |
| `--dest <dir>` | `doc pages-download` | `.` | Where to put the ZIP. Created if missing |
| `--timeout <seconds>` | `doc pages-download` | `AIDF_ZIP_TIMEOUT` (1800) | Maximum time to wait for the transfer |
| `--depth <N>` | `folder tree` | server default (3) | Depth to show (1–10). Counts always include all descendants regardless of depth |
| `--scope all\|owner\|member` | `folder visibility` | none (required) | Visibility. `all` clears this folder's setting and granted members so it follows the parent setting |
| `--grant <userId,…>` | `folder visibility` | none (empty list) | With `--scope member`, user ids who can see it. Comma-separated, repeatable. Replaces the granted members as a whole |
| `--recursive` | `folder delete` | off | Also deletes every subfolder and every document in them. Alone, it only reports the counts (exit 2) |
| `--confirm-subfolders <N>`, `--confirm-documents <M>` | `folder delete` | none | The counts `folder delete --recursive` reported and the user confirmed. Both, with `--recursive` only. If the folder now holds anything else, nothing is deleted (`confirm_count_mismatch`) |
| `--yes` | `folder visibility` | off | Confirms that who can see this folder and its subfolders changes. Without it no request is sent and it is an input error (2) |
| `--xml-out <file\|->` | `review page` | none | Writes the page XML to this file. With `-`, writes only the XML to stdout (cannot be used with `--json`) |
| `--latest submit\|reject` | `review history` | none | Shows only the latest history entry of that kind |
| `--yes` | `review rejudge` | off | Confirms a rejudge that costs LLM usage. Input error without it |
| `--yes` | `review submit`, `review approve`, `review reject` | off | Confirms changing several pages at once. Input error without it when there are several pages |
| `--xml <file\|->` | `review draft`, `review submit` | none (required for `draft`) | Page XML to save or submit. If omitted in `submit`, submits the last saved draft. Single page only |
| `--lock-version <N>` | `review draft`, `review submit`, `review approve`, `review reject` | reads the current value | The lockVersion you got when reading the page. If it differs, nothing is applied and the exit code is 6. Single page only |
| `--comment <text>` | `review draft`, `review submit`, `review approve`, `review reject` | none (required for `reject`) | Comment or rejection reason. Cannot be used with bulk `approve` |
| `--folder <id>` | `review summary`, `review folders`, `review files` | 0 (root / whole project) | Folder to view. Counts include subfolders |
| `--tab all\|mine\|my-approvals` | `review folders`, `review files` | `all` | Document scope. `mine` is my tasks; `my-approvals` is my pending approvals |
| `--search <query>` | `review files` | none | Partial match on document name (200 characters max, counted in UTF-16 like the server: a Hangul syllable is 1, an emoji is 2). When set, searches subfolders |
| `--scope subtree\|direct` | `review files` | `subtree` | With `direct`, only documents directly in `--folder` |
| `--order-by <key>`, `--order asc\|desc` | `review files` | `updated-at`, `desc` | Keys are `document-name`, `category-name`, `total-pages`, `progress`, `my-assigned-pages`, `updated-at`, `ai-confidence` |
| `--limit <N>`, `--offset <N>` | `review files` | 50, 0 | Page size (1–200) and number of documents to skip |
| `--approval true\|false` | `review settings` | none (required) | Whether to turn on the approval (second review) stage |
| `--yes` | `review settings` (with `--approval false`), `assign replace`, `assign apply` | off | Confirms reverting page states or overwriting assignments |
| `--role reviewer\|approver` | `assign list` | none (all) | Only pages where the API key user has that role |
| `--reviewer <userId>`, `--approver <userId>` | `assign set`, `assign update`, `assign replace` (both required) | none | Reviewer (first) and approver (second) user ids (`USER_ID` in `aidf project members`) |
| `--type google-drive\|s3\|mcp\|email-imap\|web-scraping` | `ingestion create` | none (required) | Ingestion source type |
| `--name <name>` | `ingestion create`, `ingestion update` | none (required for `create`) | Source name (100 characters max) |
| `--credentials <file\|->` | `ingestion create`, `ingestion update` | none (required for `create` except `web-scraping`) | Credentials JSON object. Replaced as a whole in `update` |
| `--root-config <file\|->` | `ingestion create`, `ingestion update` | none | Browse root settings JSON object. Replaced as a whole in `update` |
| `--folder <id>` | `ingestion create`, `ingestion update`, `ingestion schedule`, `ingestion collect` | none | Folder to upload ingested documents into. Omitted in `create`: an automatic folder; omitted in `update`/`schedule`: unchanged; in `collect`: this job only |
| `--clear-folder` | `ingestion update` | off | Clears the target folder and goes back to the automatic folder. Cannot be used with `--folder` |
| `--parent <id>` | `ingestion browse` | the source's root | `ID` of the folder to view |
| `--cursor <value>` | `ingestion browse` | none | Next page. The value printed to stderr |
| `--interval 6h\|12h\|1d\|7d`, `--off` | `ingestion schedule` | none (one is required) | Scheduled ingestion interval, or off |
| `--items <file\|->` | `ingestion collect` | none (required) | Items to ingest. `ingestion browse --json` output or an item array, up to 50 |
| `--source <id>` | `ingestion jobs` | none | Only jobs of this source |
| `--limit <N>`, `--offset <N>` | `ingestion jobs` | 50, 0 | Number to show and number to skip |
| `--yes` | `ingestion delete`, `ingestion run-now`, `ingestion collect` | off | Confirmation. Without it no request is sent and it is an input error (2) |
| `--name <name>` | `project create`, `project create-default`, `project update` | none (required for `create` and `create-default`) | Project name. Leading and trailing spaces are trimmed. Empty names are rejected |
| `--description <text>` | `project create`, `project create-default`, `project update` | none | Project description. In `update`, `--description ""` clears it. Omitted in `create-default`: the server's default description |
| `--download true\|false` | `project create`, `project update` | none (server default `false` for `create`) | Whether members may download. Sent only when given |
| `--auto-assign true\|false` | `project create`, `project update` | none (server default `false` for `create`) | Whether to auto-assign reviewers when files are added. Sent only when given |
| `--default-flow` | `project create` | off | Creates a "parse only" default flow and makes it the active flow |
| `--from <date>`, `--to <date>` | `credits history` | none | From / to this date. `YYYY-MM-DD` |
| `--flow earned\|spent` | `credits history` | none (both) | Earned only or spent only |
| `--limit <N>` | `credits history` | 10 | Page size (1–50) |
| `--cursor <value>` | `credits history` | none | Next page. The value the previous run printed to stderr. Give the other conditions the same as for the first page |
| `--limit <N>` | `kg runs` | 50 | Page size (1–100) |
| `--limit <N>` | `webhook deliveries` | 20 | Page size (1–100) |
| `--offset <N>` | `kg runs`, `webhook deliveries` | 0 | Number to skip. The value the previous run printed to stderr |
| `--webhook <uuid>` | `webhook deliveries` | none (whole project) | Only the history of this subscription |
| `--status <status>` | `webhook deliveries` | none | `PENDING`, `IN_FLIGHT`, `RETRYING`, `SUCCEEDED`, `FAILED`, `DEAD`. Lowercase is accepted |
| `--event <event>` | `webhook deliveries` | none | `flow.completed`, `flow.failed`, `ingestion.completed`, `ingestion.failed` |

## flow use

Without `--activate`, it first checks the active flow with `GET /external/projects/{id}/active-flow`. If one exists, it creates nothing, prints that id on stdout, and exits (exit code 0; `created: false` with `--json`). Only when there is none does it call `POST /external/projects/{id}/flows:from-preset` once. Like other commands, the project is resolved in the order `--project` > environment variable > config file > the only project. The API key user needs the `flow.edit_run` permission on that project.

- On success, the project always has an active flow. You can run `aidf parse` right away.
- Running the same command repeatedly creates the flow only the first time. From the second time on, it prints the existing active flow id and mentions `--activate` on stderr.
- With `--activate`, it skips the active-flow check, creates a new flow, and makes it active. In this case each run creates another flow.
- If an active flow is set elsewhere between the check and the creation, the server only creates the new flow (`active: false`) and the existing active flow is reported on stderr.
- Failures are not retried. In particular, `active_flow_not_set` happens after the flow was already created, so running again creates one more flow. Check the flow id in the error in the console.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 404 `PRESET_NOT_FOUND` | `preset_not_found` | 2 | Check the name with `aidf flow presets`. No flow was created. |
| 409 `WORKFLOW_FOLDER_MISSING` (no flowId) | `workflow_folder_missing` | 6 | No workflow folder is linked to the project. Contact an admin. No flow was created. |
| 409 `WORKFLOW_FOLDER_MISSING` (with flowId) | `workflow_folder_missing` | 6 | The flow was created outside the project folder. Retrying does not fix it. Contact an admin. `flow_id` holds its id. |
| 503 `ACTIVE_FLOW_NOT_SET` | `active_flow_not_set` | 1 | The flow was created but could not be made active. Check it in the console. Do not run again. `flow_id` holds its id. |
| 503 `WORKFLOW_UNAVAILABLE` | `workflow_unavailable` | 1 | Cannot reach the workflow engine. Run again later. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | The user is a project member but lacks the `flow.edit_run` permission. Check the permission. |
| 404 (no code) | `api_error` | 1 | The project does not exist, or the API key user is not a member of that project. The server returns the same response for both. |
| 400 | `invalid_input` | 2 | Check the request values. |

Other 404s without an `errorCode` are generic errors (`api_error`, 1); 409s are conflicts (`conflict`, 6).

## category

In a classify stage spec, `category_key` takes only a server-issued category key (`cat_xxxxxxxx`). Later stages receive `<classify stage id>.category_<key>_result` (see `DocuClassify-N6JEd.category_cat_tq9pb3i1_result` in the "flow describe" example below). A category written only in the spec and missing from the project is removed when the workflow engine syncs the node with the project categories. So before writing a spec, check keys with `aidf category list`, and create missing categories first with `aidf category create`.

The endpoint is `/api/v1/projects/{id}/categories`. The project is resolved in the same order as other commands. Any project member can list; creating, changing, and deleting require the API key user to have the `flow.edit_run` permission on that project.

- `category create` first looks for the same name in the list (exact characters after trimming leading and trailing spaces). If it exists, it creates nothing and exits with code 6 (`category_exists`). The existing key is in the message and in `details.existing_key` of the `--json` error; use that key.
- If the server returns 400 because the same name was created elsewhere between the check and the creation, it lists again and, if the name is there, exits with `category_exists` the same way. Otherwise the 400 stands (`invalid_input`, 2).
- Creation is never retried.
- `category update` and `category delete` take a key, find its numeric id in the list, then call `PATCH` or `DELETE /categories/{categoryId}`. If no live category has that key, no request is sent and it exits with `category_not_found` (2).
- `category update` sends only the given flags. Input error if neither is given.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| Same name already exists | `category_exists` | 6 | Use the key in `details.existing_key`. Nothing was created. |
| Key not in the list | `category_not_found` | 2 | Check the key with `aidf category list`. |
| 400 | `invalid_input` | 2 | The name is empty or collides with another category's name (`update`). |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Check the `flow.edit_run` permission required for writing. |
| 404 | `api_error` | 1 | The project or category does not exist, or the API key user is not a member of that project. |
| 409 (`delete`) | `conflict` | 6 | A document or role uses this category. Change the documents' category or remove it from the role, then delete again. |

## Documents and folders

A document has three ids, and each command takes a different one. All three appear in `aidf documents`.

| id | `documents` column | Used by |
|---|---|---|
| `project_document_id` | `PROJECT_DOCUMENT_ID` | `doc move`, `doc category`, `doc trace`, `doc delete`, `doc pages-download` |
| `document_id` | `DOCUMENT_ID` | `download --document`, `document_id` in `upload --json`, `doc rename` |
| `document_uuid` | `DOCUMENT_UUID` | `status`, `wait`, `result`, `download <uuid>`, `doc detail`, `jobs pause` |

- The scope of `documents` is the same as MCP `list_documents`. If `--folder` is omitted or 0, only the root (documents not in any folder) is listed. Use `--recursive` for the whole project. `--search` also searches subfolders without `--recursive`, so when checking a single folder, list without `--search`.
- If there is a next page, the `--cursor` value is printed to stderr. To conclude that a document is "missing" from the list, keep paging until `has_more` is `false`.
- A `STATUS` of `-` means the document has not been run yet; filter those with `--status UPLOADED`.
- `doc category` does not check separately whether the key exists in the project; it relies on the server response. An unknown key causes a server error. Check keys with `aidf category list`.
- `download --originals|--results|--analysis` calls `POST /projects/{id}/documents/originals-zip`, `results-zip` or `analysis-zip`, which checks permission and the selection and returns a download ticket, then streams the ZIP from `GET …/{kind}-zip/{ticket}` right away. A ticket lasts about a minute and works once; if it expired or was already used, the command ends with `api_error` (1) and asks you to run the download again. Older AIDF servers that return the ZIP from the `POST` itself are still supported. Up to 50,000 ids per kind.
- `--results` is the completed output of the workflow's final block, only for documents whose workflow has finished. Documents awaiting review have no completed output yet and are left out; get their pre-review output with `--analysis`. `--analysis` is the ZIP the document analysis block produced, as is: auto-corrections are applied, review edits are not, and page images and `.tex` files are included. Documents still running or awaiting review can be downloaded once this run's analysis has finished. Both are a ZIP of per-document ZIPs that keeps the folder paths, and documents without that output (for `--analysis`, also documents whose analysis in this run has not finished) are left out. If every selected document is left out, the server answers the ticket download with 204 and no body; no file is created and the command exits with `api_error` (1) saying there is nothing to download. For per-page results with review edits applied, use `doc pages-download`. If the body received is not a ZIP (a permission-denied response, a server error page), nothing is saved and it fails. A file with the same name is overwritten. The transfer timeout is `AIDF_ZIP_TIMEOUT` (default 30 minutes); exceeding it is `timeout` (5).
- `folder create` and `folder create-path` create new folders even if one with the same name exists. Check with `aidf folder list` before creating.
- `folder delete` checks first, because the server's folder delete (the same route the web file screen uses) removes every subfolder and the documents in them. If the id is not in the project's full folder list it ends with `folder_not_found`(2). It then counts every subfolder at all levels and the documents in the folder and those subfolders. Without `--recursive`, a non-empty folder ends with `folder_not_empty`(6) and nothing is deleted; the message suggests `doc move`, `doc delete --yes` or `--recursive`. With `--recursive` alone, it ends with `usage`(2), shows the counts and the exact `--confirm-subfolders`/`--confirm-documents` flags to rerun with. With those flags, it counts again and deletes only if the counts are the same; otherwise it ends with `confirm_count_mismatch`(2) and the new counts. Every refusal puts the current counts in `details.subfolders` and `details.documents`.
- Deleted documents leave the project's lists, runs, review and downloads, as with `doc delete`. The original files stay on the server, but the CLI cannot restore them. Workflow runs already in progress are not stopped, so pause them first with `aidf jobs pause` if needed.
- The confirmed counts stop a delete when the folder changed after the user saw them. A document added by someone else in the moment between the last count and the delete is still deleted, and is not in the counts; only the server could close that window.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| Folder not in the project | `folder_not_found` | 2 | Check the id with `aidf folder list --all`. |
| Has subfolders or documents | `folder_not_empty` | 6 | Nothing was deleted. Move the documents with `doc move`, delete them with `doc delete --yes`, or delete everything with `folder delete <folderId> --recursive`, which reports the counts to confirm first. |
| `--recursive` without the confirm flags | `usage` | 2 | Nothing was deleted. Show the counts to the user and, once they agree, run again with the `--confirm-subfolders`/`--confirm-documents` values from the message. |
| The folder changed after the counts were confirmed | `confirm_count_mismatch` | 2 | Nothing was deleted. `details.subfolders`/`details.documents` are the new counts; confirm them with the user before running again with them. |
| 400 | `invalid_input` | 2 | The id, name, or path is invalid. |
| 403 | `permission_denied` | 1 | Check that the API key user is a project admin. |
| 404 | `api_error` | 1 | The document or folder does not exist. |
| 204 (`download --originals\|--results\|--analysis`) | `api_error` | 1 | No selected document had that kind of output, so no file was created. For `--results`, documents awaiting review are left out; get their pre-review output with `--analysis`. |

- `doc summary` is `GET /projects/{id}/documents/summary`. Without data access permission the server returns 200 `{dataAccessDenied:true}`; this is turned into `permission_denied` (1) so it does not look like an empty summary. For projects with many documents, the server reuses the same value for 60 seconds.
- For `doc detail`, a missing document, a document in another project, and missing folder/category permission all return the same 404. The three cannot be told apart.
- `doc trace` fetches the workflow engine's trace using the document's last run id (`langflowRunId`). Earlier runs and status-change times are not included. A document that never ran returns 404 `TRACE_NOT_AVAILABLE`; if the trace is not yet loaded into the log server (`TRACE_NOT_READY`) or the log server is unreachable (`TRACE_UPSTREAM_UNAVAILABLE`), it returns 502. Retry a 502 a bit later. Each code has its own message. To scan run history per flow, use `flow traces`.
- `doc rename` is `PATCH /documents/{documentId}/rename`. It is not a project path, so `--project` does not apply. The server trims leading and trailing spaces and returns 400 above 255 characters. Requires data access permission and the `ingestion.edit` permission.
- `doc delete` is `DELETE /projects/{id}/documents/{id}`. The server path parameter is named `documentId`, but it actually looks up `project_document_id`. The server only records a removal time on the project document row (soft delete). The document disappears from lists, runs, review, and downloads, but the original document and file remain on the server. There is no way to undo it from the CLI or the public API. Running workflow executions are not stopped (only the AI confidence job is cancelled), so stop them first with `jobs pause` if needed. Deleting an already removed document returns 404. Only project admins can delete.
- `doc delete` sends the request only with `--yes`. Without it no request is sent and it exits with an input error (2). Agents add `--yes` only after the user confirms.
- `doc pages-download` is `GET /projects/{id}/documents/{projectDocumentId}/download?type=`. It returns the latest version of each page with review edits applied (rejected pages excluded); it is neither the original file nor the workflow result (`download <uuid>`). With `--type all` and every page untouched, the server returns the original analysis result ZIP as is. If there are no pages yet, the server returns 204; no file is created and it exits with `api_error` (1). It downloads to a temporary file and then renames it, so nothing is left on failure; a file with the same name is overwritten. The size limit is `AIDF_MAX_RESULT_BYTES`, and the timeout is `--timeout` (default `AIDF_ZIP_TIMEOUT`); exceeding it is `timeout` (5).
- `doc upload-limits` prints the value used by upload validation (`UPLOAD_MAX_FILE_SIZE_MB`, default 100 MB) in bytes. It is project-independent.
- `folder tree` is `GET /projects/{id}/folders/tree`. Folders you cannot see are left out, and documents you have no permission for are not counted. `--depth` only trims the nodes shown; counts include all descendants. If omitted, the server default is 3 levels.
- Only project admins can run `folder rename`. The server trims leading and trailing spaces. If the folder is not in the project, it returns 404 and reports "folder not in project".

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 200 `dataAccessDenied` (`doc summary`) | `permission_denied` | 1 | Check data access permission (`aidf project access`). |
| 204 (`doc pages-download`) | `api_error` | 1 | No pages yet. Download again after processing finishes. No file was created. |
| 404 `TRACE_NOT_AVAILABLE` (`doc trace`) | `api_error` | 1 | The document has never run. Run it, then check again. |
| 404 (`doc trace`, other) | `api_error` | 1 | Check that `projectDocumentId` belongs to that project and that you can access the document's folder and category. |
| 502 `TRACE_NOT_READY`, `TRACE_UPSTREAM_UNAVAILABLE` (`doc trace`) | `api_error` | 1 | The trace is not loaded yet or the log server is unreachable. Check again later. This is not a workflow engine session problem. |
| 404 (`folder rename`) | `api_error` | 1 | The folder is not in the project. Check the id with `aidf folder tree`. |
| 404 (`doc delete`) | `api_error` | 1 | The `project_document_id` does not exist or the document was already removed. Make sure you did not pass a `document_id`. |

## jobs stop-all, jobs resume-all

These affect the whole project, so the request is sent only with `--yes`. Without it nothing is sent to the server and it exits with an input error (2). Agents add `--yes` only after the user confirms.

- `jobs stop-all` is `POST /jobs/stop-all`. It turns off auto-run for the project and stops every queued or processing document. Use `jobs resume-all` to turn it back on.
- `jobs resume-all` is `POST /jobs/resume-all`. It turns on auto-run and sends unprocessed documents to the workflow. Documents uploaded afterwards also run automatically. To run selected documents, use MCP `run_documents` instead.
- Sending 0 documents is not an error (exit code 0). There may be no unprocessed documents or no active flow, so both possible causes are reported on stderr.
- Both require the `flow.edit_run` permission.

## flow describe

Shows a flow as a declarative DAG spec. The raw Langflow graph is not shown. The default output is YAML, with stages in server order. `--json` is the server response (`GET /external/flows/{id}/spec`) as is.

```yaml
spec_version: 1
flow:
  id: 3f0c…
  name: Classification flow
  folder_id: 9a1e…
revision: 7
manual: false
stages:
  - {id: DataInputTrigger-PMshS, stage: data_input}
  - {id: ReviewCompleteTrigger-s1mFe, stage: review, from: DocuClassify-N6JEd.category_cat_tq9pb3i1_result}
  - id: VectorLoader-v
    stage: vector_load
    inputs: {chunks: Chunker-c.search_chunks, embedding: TitanEmbeddings-e}
    options: {host: db.internal, password: {$masked: true}}
```

- `stages[].id` is the node id. A reference is `stageId` or `stageId.outputName`.
- If only the default input is connected, it is `from`; otherwise `inputs: {slot: reference}`. A list input is a list of references.
- A password field is `{$masked: true}` if it has a value and `null` if empty.
- `revision` goes up by 1 every time the flow changes.
- A flow that cannot be expressed as a spec shows only `manual: true` and `reasons`. This is not an error (exit code 0). The number of reasons is reported on stderr.
- If flowId is omitted and there is no active flow, it is `no_active_flow` (2).

Errors of the workflow read commands:

| Server response | Error `code` | Exit code | Meaning |
|---|---|---|---|
| 400 | `invalid_input` | 2 | Invalid query value (`--limit`, `--cursor`, `--page`, `--size`, `--status`, time) |
| 400 `ACTIVE_FLOW_NOT_EXECUTABLE` | `active_flow_not_executable` | 2 | `flow activate` picked a flow that cannot run |
| 400 `ACTIVE_FLOW_REQUIRED` | `active_flow_required` | 2 | Tried to clear the active flow of a project that has flows |
| 401 | `auth` | 3 | Check the API key |
| 403 | `permission_denied` | 1 | A project member without the permission (`flow.edit_run` for `flow activate`, data access permission for run status) |
| 404 | `api_error` | 1 | Missing project or flow, not a project member, or a flow you cannot see (the server returns the same response for these three), a run of another flow, someone else's run (non-admin), missing stage |
| 502 | `api_error` | 1 | Could not create a workflow engine session. Try again later |
| 503 `WORKFLOW_UNAVAILABLE` | `workflow_unavailable` | 1 | Cannot reach the workflow engine. Try again later |

For non-admins, run history shows only their own runs, stage results are summaries only, and raw error text is omitted. A notice goes to stderr in that case.

## flow apply

A flow can only be changed by sending the whole spec. There is no command to edit a single node. It calls `POST /external/flows/{id}:apply-spec` once. The API key user needs the `flow.edit_run` permission on the flow's project.

```sh
aidf flow describe 3f0c… > flow.yaml   # read (includes revision)
$EDITOR flow.yaml                       # edit stages
aidf flow apply flow.yaml --dry-run     # validate and see the changes
aidf flow apply flow.yaml               # save; prints the new revision on stdout
```

- The spec file is YAML or JSON. `-` is stdin. It accepts `flow describe` output (YAML or `--json`) as is. `spec_version`, `flow.name`, and `folder_id` are not sent.
- The flow is `--flow`, or the file's `flow.id` if not given. Input error if neither is present or they differ. To create a new flow from a spec, use `flow create`.
- Missing stages are removed, and ids not in the flow become new stages. A stage's kind (`stage`) cannot change. Only the options you write are changed. `{$masked: true}` means "keep the secret as is", so leave it.
- A stage may only have `id`, `stage`, `from`, `inputs`, and `options`. Other keys are rejected as an input error before sending (so typos are not silently dropped).
- A file with `manual: true` is not sent; it exits with `flow_manual` (6), the same code as when the server rejects it with 409 `FLOW_MANUAL`.
- Unquoted YAML values such as dates or `yes` are sent as literal strings, and numbers are sent exactly as written.

**revision.** The file's `revision` is used. If the console editor or another apply saved the flow after you read the spec, the server rejects it with `revision_conflict`. Then `describe` again and re-apply your edits.

- If the file has no `revision`, nothing is sent and it exits with `revision_required` (2). It does not silently read the current revision to fill it in, because that would defeat the conflict check and overwrite changes made elsewhere.
- `--revision <N>` uses that value. `--latest-revision` reads and uses the current revision. That is an explicit choice to allow overwriting, so it is reported on stderr. The two cannot be used together.

**Output.** On save, stdout gets one line with the new revision, and stderr gets the number of changes and the node ids of new stages (`new stage chunker → Chunker-a1B2c`). If nothing changed, nothing is saved and the same revision is printed. With `--dry-run`, stdout gets a `CHANGE NODE` table (`added`, `removed`, `modified`). Node ids are assigned on save, so new stages appear with their spec ids. `--json` is the server response as is.

**Spec errors.** If validation fails (422 on save, or `valid: false` with `--dry-run`), it exits with `spec_invalid` (2) and saves nothing. Stderr gets one `stageId.location: code (description)` line per error. Whole-spec errors show the location without a stage id.

```text
aidf: not saved because of 2 spec errors
  KGPipeline-k.inputs.chunks: type_mismatch (output type of 'ch' is not …)
  ch.options.code: unknown_option (option does not exist on stage 'chunk'.)
```

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 422 `SPEC_INVALID`, dry-run `valid: false` | `spec_invalid` | 2 | Fix the `stage` and `key` in `details.errors` |
| 409 `REVISION_CONFLICT` | `revision_conflict` | 6 | `describe` again, re-apply your edits, then apply. `details.current_revision` has the current revision |
| 409 `FLOW_MANUAL` | `flow_manual` | 6 | The flow cannot be expressed as a spec. It can only be edited in the AIDF console editor. `details.reasons` has the reasons |
| 428 `REVISION_REQUIRED`, no revision in the file | `revision_required` | 2 | Use the file from `describe`, or give `--revision` or `--latest-revision` |
| 400 | `invalid_input` | 2 | Check the request shape |
| 401 | `auth` | 3 | Check the API key |
| 403 | `permission_denied` | 1 | A project member without `flow.edit_run` |
| 404 | `api_error` | 1 | The flow or project does not exist, or the API key user is not a member of that project |
| 503 `WORKFLOW_UNAVAILABLE` | `workflow_unavailable` | 1 | Try again later |

No rejection is retried automatically.

## flow create

Calls `POST /external/projects/{id}/flows:from-spec` once. Every stage id in the spec is a new stage, and the node ids assigned by the server are reported on stderr. `{$masked: true}` cannot be used in new stages.

- The name is `--name`, otherwise the file's `name`, then `flow.name`. You can model a new flow on another flow's `describe` output (secrets must be written again).
- The active flow is not changed. With `--activate`, it sends the same request as `flow activate` after creating. If that step fails, it is `activate_failed` (1) and `flow_id` holds the created flow id. Do not create again; set it with `aidf flow activate <id>`.
- Each run creates a new flow. Failures are not retried.
- The error table is the same as `flow apply`. In addition, 409 `WORKFLOW_FOLDER_MISSING` is `workflow_folder_missing` (6), and a missing project is `api_error` (1).

## flow test

Runs an edited flow without affecting the status of production documents, webhooks, or auto-run. The test document stays in the project's "테스트" (test) folder, so delete it with `aidf doc delete <projectDocumentId> --yes` when you are done (the command is shown on stderr at start). It calls `POST /external/flows/{id}/test-runs` once and by default polls `GET …/test-runs/{runId}` until done. The API key user needs the `flow.edit_run` permission on that project.

```bash
aidf flow test 3f0c… contract.pdf              # test by uploading a file
aidf flow test --active --document 550e…      # test the active flow with an existing document
aidf flow trace 3f0c… 7c1d… --nodes          # per-stage results after it finishes (the runId is the traceId)
aidf flow outputs 3f0c… 7c1d…                # list of untruncated raw outputs
```

- The input is one file or one `--document`. Giving both or neither is an input error (2). Like `upload`, only regular files of 100 MB or less are accepted, uploaded by streaming.
- The flow runs in its last saved state, whether active or not. `--active` is just a way to pick the flow id.
- The run uses a document in the project's root "Test" folder. With `--document`, a copy pointing to the original runs and the original is not changed. Test documents are not deleted automatically. Credits are used as in production runs.
- On start, the run id and test document are reported on stderr. The start is never retried; retrying would create another test document.
- Waiting follows the same rules as `wait` (exponential backoff, cap on consecutive 5xx). When done, it writes `<runId>\t<status>` to stdout and suggests `aidf flow trace <flowId> <runId> --nodes` and `aidf flow outputs <flowId> <runId>` on stderr. The run id line is written to stdout even on failure or timeout.
- When time runs out, the status is `timeout`; keep waiting with `aidf flow test-status <flowId> <runId> --wait`.

| Status | Meaning | Exit code | Error `code` |
|---|---|---|---|
| `succeeded` | Done | 0 | |
| `review_pending` | Waiting for a person at the review stage; this run is over. The run that continues after review gets a new run id | 4 | `review_pending` |
| `failed` | Failed (including running out of credits). See the failed stage in the run history | 1 | `test_run_failed` |
| `cancelled` | Stopped | 1 | `test_run_cancelled` |
| `timeout` | Did not finish within `--timeout` (not a server status) | 5 | `timeout` |
| `queued`, `running` | Result of `--no-wait` or `test-status` (without waiting) | 0 | |

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 | `invalid_input` | 2 | Give only one of a file or `--document`; check that the document has an original file |
| 401 | `auth` | 3 | Check the API key |
| 403 `TEST_RUN_SOURCE_RESTRICTED` | `test_run_source_restricted` | 1 | The document is in a folder with restricted visibility. Nothing was created. Upload that file directly to test |
| 403 | `permission_denied` | 1 | A project member without the `flow.edit_run` permission |
| 404 | `api_error` | 1 | A missing flow or one you cannot see, not a member of the flow's project, a missing document, a document you cannot see, or a missing test run (including when that test document was rerun by another run) |
| 413, 415 | `api_error` | 1 | Check that it is 100 MB or less and a supported format |
| 502, 503 `WORKFLOW_UNAVAILABLE` | `api_error`, `workflow_unavailable` | 1 | Workflow engine problem. Start again later |

## flow output

Results in the run history (`flow trace --nodes`) are truncated previews. AIDF stores the full raw output of each node separately when the run ends, and this command downloads it. `runId` is the run id from `flow test` or an id from `flow traces`. `nodeId` is the spec stage id (`flow describe`), and `outputName` is the catalog output name (`flow stages`).

```bash
aidf flow outputs 3f0c… 7c1d…                                # list
aidf flow output 3f0c… 7c1d… AnalyzeDocument-m0cN3 zip_file  # download one
aidf flow output 3f0c… 7c1d… --all --dest out/               # download everything available
```

- Status in the list is `pending` (uploading), `stored` (downloadable), `too_large` (over the storage limit, not kept), or `expired` (deleted after the retention period). Retention is 7 days after storage (server setting `NODE_OUTPUT_RETENTION_DAYS`), and `EXPIRES` is that time.
- Only project admins can download raw outputs. Non-admins see only the list for their own runs.
- The file name is the one the server gives (the original file name for file outputs, `<outputName>.json` for value outputs). Path separators and invalid characters are cleaned up. An existing file at the same path is replaced. It downloads to a temporary file and then renames it, so no partial file is left on failure. Downloaded files are never deleted.
- Each output must download within `AIDF_ZIP_TIMEOUT` (1800 seconds) and is rejected if larger than `AIDF_MAX_RESULT_BYTES` (1 GiB).
- `--all` downloads only `stored` outputs and reports the rest on stderr as `skipped:`. If any is `pending`, it finishes downloading the rest and then exits with `output_pending` (5). Run the same command again a bit later. If it fails midway, it writes the paths downloaded so far to stdout and exits with that error.
- Downloads do not follow any redirect; a 3xx response is an error. The API key goes only to `base_url` (see "API key storage").

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 409 `NODE_OUTPUT_PENDING` | `output_pending` | 5 | Still uploading. Download again later |
| 409 `NODE_OUTPUT_TOO_LARGE` | `output_too_large` | 6 | Over the limit and not stored. Cannot be downloaded |
| 410 `NODE_OUTPUT_EXPIRED` | `output_expired` | 1 | The retention period has passed. Run again with `flow test` |
| 403 `NODE_OUTPUT_FULL_VIEW_REQUIRED` | `full_view_required` | 1 | Download with a project admin's API key. `--all` exits with the same code after listing, before downloading |
| 404 `NODE_OUTPUT_NOT_FOUND` | `output_not_found` | 2 | That run has no output with that name. Check the name with `flow outputs` |
| 404 | `api_error` | 1 | Missing flow or run, not a member of the flow's project, a run of another flow, someone else's run (when not an admin), or still running |
| 400 | `invalid_input` | 2 | Check the id and name format |
| 401 | `auth` | 3 | Check the API key |

## doc external-ids

Changes the external IDs on a document (key-value pairs such as a statute ID, `flSeq`, or a source URL) with `PATCH /api/v1/projects/{id}/documents/{projectDocumentId}/external-ids`. `projectDocumentId` is the `id` in the document list (project_documents.id). The API key user needs the `data.access.all` permission on that project.

- This is a **full replacement**. Keys not in the request are removed. To change one key, give all current values together. `--clear` removes them all.
- Use exactly one of `--set`, `--clear`, or `--from`. `--set` can be given several times; giving the same key twice is an input error.
- A `--from` file is a JSON object whose values must be strings. This keeps identifiers with leading zeros such as `009339` from being mangled into numbers (`{"lawId":"009339"}`).
- The server trims leading and trailing spaces from keys and values before saving. Keys up to 64 characters, values up to 512, at most 32 per document; empty keys or values and control characters are rejected.
- To select documents by external ID, use `aidf selection create --external-id key=value`.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 | `invalid_input` | 2 | Check key and value lengths, the count, and empty values. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Check the `data.access.all` permission. |
| 404 | `api_error` | 1 | The document id is not in that project. |

## selection

A selection is a snapshot that fixes the documents matching some conditions at a point in time. A batch job (`batch start`) runs on one selection. The endpoint is `/api/v1/projects/{id}/selections`, and the API key user needs the `data.access.all` permission on that project. Documents you cannot see in the document list are not included.

- All conditions are combined with AND. Only the given flags are sent. With no conditions, it is the whole project.
- `selection create` and `selection combine` return a building handle right away. The build runs in a server queue. With `--wait`, it waits until done (same rules as other waits: starting at `AIDF_POLL_INTERVAL` and increasing, consecutive 5xx up to `AIDF_MAX_RETRIES`). The result is exit code 0 when ready, `selection_failed` (1, with the server reason code in the message) when failed, and `timeout` (5) on timeout. In every case the handle is printed to stdout first.
- The count (`totalCount`) and counts by status (`statusCounts`) exist only when ready. Documents not run yet have status `NONE`. `selection get --json` also has folder, flow version, and failure code breakdowns, 10 samples, the raw conditions, and the last recompute result.
- `selection items` returns 409 unless ready. A document with `PRESENT` `false` was deleted, removed from the project, or is no longer visible since then; its name and current status are empty.
- `selection recompute` returns `running` right away when there are more than 100,000 items, and the result appears in `recompute` of `aidf selection get`.
- Selections are deleted 90 days after creation.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| `--wait` result failed | `selection_failed` | 1 | Check the reason code in the message. `SOURCE_NOT_AVAILABLE` means the source selection expired. Create it again. |
| `--wait` timeout | `timeout` | 5 | Keep checking with `aidf selection get <id>`. Do not create it again. |
| 400 | `invalid_input` | 2 | Check the date and external ID formats or the cursor. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Check the `data.access.all` permission. |
| 404 | `api_error` | 1 | The project, folder, selection, or batch job does not exist. The handle belongs to another project or the retention period has passed. |
| 409 | `conflict` | 6 | The source or target selection is not ready yet. |

## batch

A batch job is a bulk operation that runs asynchronously on the server against one selection (a fixed set of documents). The endpoint is `/api/v1/projects/{id}/batch-jobs`, and the project is resolved in the same order as other commands. There are four kinds.

| Kind | What it does | Permission | Result files |
|---|---|---|---|
| `rerun` | Reruns the selection's documents with the current version of the active flow. Skips documents already succeeded or in review on that version, or currently running | `flow.edit_run` | None |
| `bundle` | Bundles the selection's original files into split ZIPs (`part-0001.zip` …) and manifests (`manifest.csv`, `manifest.json`) | `data.access.all` | ZIP parts, manifests |
| `move` | Moves the selection's documents into one folder | `data.access.all` | `moves.csv` (previous and new folder per document) |
| `report` | Builds daily upload/success/failure counts, breakdowns by status, folder, flow version, and failure code, and a failure list. Without `--selection`, the whole project | `data.access.all` | CSVs such as `daily.csv` and `report.md` |

- `batch start` returns a queued handle right away. Check progress with `aidf batch get <jobId>`. `status` is `queued`, `running`, `completed`, `partially_failed`, `failed`, or `cancelled`.
- Each kind takes different flags. Giving a flag of another kind sends no request and exits with an input error (2). The server also rejects fields of another kind with 400.
- For a large selection, check the count with `aidf selection get` and send it with `--confirm-count`. If the selection count changed in between, the job does not start.
- Starting is never retried. Sending the same request again creates another job. If the response is uncertain, check `batch list` first.
- `batch get` reports on stderr the reason code and text if the job ended in failure, and for a rerun, how many of the sent documents are still queued or processing and whether all are finished (`settled`). To regroup only the failed documents, wait until `settled` is `true`, then create a selection with `aidf selection create --from-job <jobId> --outcome failed`.
- `batch cancel` makes a queued job `cancelled` right away; a running job stops after the current chunk (1,000 documents). Documents already sent are processed as usual. A bundle closes and uploads the current part, then stops.
- `batch download` checks names against `^[A-Za-z0-9._-]+$` (excluding `.` and `..`). Each file is downloaded to a temporary file in the same directory and then renamed, so no half-written file is left if it fails midway. A file with the same name is overwritten. Each file is limited by `AIDF_ZIP_TIMEOUT`, and size by `AIDF_MAX_RESULT_BYTES`. If it fails midway, it prints the paths already downloaded, then exits with the error.
- Jobs and result files are deleted 90 days after the job ends.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 `CONFIRM_COUNT_MISMATCH` | `confirm_count_mismatch` | 2 | `details.current_count` is the current count. Check that it is right, fix `--confirm-count`, and run again. The job was not started. |
| 400 | `invalid_input` | 2 | Check the request values. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Rerun needs `flow.edit_run`; the others need `data.access.all`. Move also needs access to the target folder. |
| 404 | `api_error` | 1 | The project, selection, job, move target folder, or result file does not exist. The handle belongs to another project or the retention period has passed. |
| 409 (`start`) | `conflict` | 6 | The selection is not `ready` yet. Check its status with `aidf selection get`. |
| 409 (`cancel`) | `conflict` | 6 | The job has already finished. |

## analyzer

Calls `/api/v1/docu-analyzer/*`. This uses the analysis engine directly, without a workflow. Usually use `aidf parse` instead.

- `analyzer analyze` analyzes with `POST /docu-analyzer/analyze-by-uuid` and saves the response ZIP unextracted. The response does not arrive until analysis finishes, so it waits up to `--timeout` (default `AIDF_ZIP_TIMEOUT`). The size limit is `AIDF_MAX_RESULT_BYTES`. It downloads to a temporary file and then renames it, so nothing is left on failure.
- Analysis uses credits, so it is not retried even on failure. Even on a timeout (5), analysis may have continued on the server, so check credit usage before running again.
- The project is sent only when it is in `--project`, `AIDF_DEFAULT_PROJECT_ID`, or the config file. Otherwise the server finds the document's project. Unlike other commands, it does not query the project list to pick one.
- Captioning and cell extraction (admin only) and cache-off (for load testing) options are not included.
- `analyzer enable-review` is `POST /docu-analyzer/enable-review`, which the review block calls. It sends only the given options and does not send review-block-only fields (`sourceBlockId` and so on).

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 402 `INSUFFICIENT_CREDIT` | `api_error` | 1 | Top up credits. Nothing was analyzed. |
| 415 | `api_error` | 1 | The chosen parser does not support this file format. Choose another parser. |
| 400 | `invalid_input` | 2 | Check the `--format` and `--parser` values. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Check that you are a member of the document's project. |
| 404 | `api_error` | 1 | The document does not exist, or `--project` differs from the document's project. |
| Timeout | `timeout` | 5 | Increase `--timeout`. Running again may use credits again. |

## ontology

Manages user ontologies used for knowledge graph extraction through `/api/v1/projects/{id}/user-ontologies`. The project is resolved in the same order as other commands, and any member of that project can use it.

- `ontology create` sends the file content unwrapped, as is. If it is not a JSON object, no request is sent and it is an input error (2). If the same project already has a draft with the same content, it creates nothing and prints that uuid (with a notice on stderr).
- After registration, schema items are pending (`pending`). Look up `ITEM_ID` with `ontology get` and promote items with `ontology approve` for them to affect extraction. Alignment items (`type_isa`, `pred_equiv`) are approved in the console's project alignment queue, not here.
- Promotion applies from later extractions. Already extracted results need a rerun to reflect it.
- `approve` and `reject` use the single-item path with one id and the bulk path with several. In bulk, if any id is not an item of that draft, nothing is applied (404).
- `ontology confirmed` is a derived view assembled from confirmed items. `overlay` in `--json` is the full confirmed definition.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 (`create`) | `invalid_input` | 2 | Check that the definition has `name` and has no keys outside the contract or values of the wrong shape. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | The API key user is a project member but lacks the required permission. Check with `aidf project access`. |
| 404 | `api_error` | 1 | The project or draft does not exist, the API key user is not a member of that project, or an id is not an item of that draft. Check `ITEM_ID` with `aidf ontology get`. |

## jobs pause, jobs get, jobs status

- `jobs pause` sends `{"documentId":"<uuid>"}` to `POST /jobs/pause`. The field is named `documentId`, but the value is the `document_uuid`. The server sets the document to `STOPPED` regardless of its status, removes that document's queued jobs, and sends a cancel to the workflow engine if it is running. **Finished (`CONVERTED`) documents also become `STOPPED`.** Do not use it on finished documents. To run again, use `batch start rerun` or `jobs resume-all`.
- Because the only way back is a rerun, `jobs pause` sends the request only with `--yes`. Without it no request is sent and it is an input error (2). Agents add `--yes` only after the user confirms.
- `jobs pause` needs `flow.edit_run`; `jobs get` needs `ingestion.view`. The server returns the same 404 for a missing uuid or jobId and for a document or job in a project the API key user is not a member of (job numbers are sequential integers, so this does not reveal whether a job exists in another project). 403 comes only when the user is a member but lacks the permission.
- The job in `jobs get` is a worker task such as upload storage or analysis (the `jobs` table). It is different from workflow runs (`runs`, `flow traces`) and batch jobs (`batch get`). Errors carry only `errorData.code`.
- `jobs status` is `GET /jobs/workflow-status/{id}`. `isRunning` is whether auto-run is on (turned on with `jobs resume-all` and off with `jobs stop-all`), and the processing count is cached by the server for 10 seconds. Any project member can view it.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 403 (`jobs pause`) | `permission_denied` | 1 | Check that you have `flow.edit_run` on that project. |
| 403 (`jobs get`) | `permission_denied` | 1 | Check that you have `ingestion.view` on that project. |
| 404 | `api_error` | 1 | Check that the document uuid, jobId, and project are right, and that the API key user is a member of that project. |

## Folder visibility

`folder access`, `folder inherited-visibility`, and `folder visibility` control who can see documents in each folder. All three need the `member.manage` permission (adding members and setting permissions). The server checks this permission in the route guard, and `folder visibility` checks it again in the service. Without it the server returns 403, and the CLI exits with `permission_denied` (1), adding "requires the member.manage permission (check with aidf project access)".

- There are three scopes. With `all`, every member with data access permission can see it; with `owner`, only the project owner and admin roles; with `member`, the owner and admin roles plus granted members. It also applies to subfolders, and the narrowest scope among ancestors and descendants is the actual scope (`EFFECTIVE`).
- `--scope all` does not save "visible to everyone". It **removes** this folder's setting and granted members so the folder follows its parent's setting. If the parent is `owner`, it stays narrow. Before removing, check the scope it would follow with `folder inherited-visibility`. The response's `configuredScope` is `null`, so stdout shows `none`.
- `--grant` is only used with `--scope member`. With another scope, no request is sent and it is an input error (2). The given list **replaces** the granted members as a whole. If omitted, an empty list is sent and the granted members are removed (only owner and admin roles can see it).
- Granted members must be project members (404 otherwise), and if the parent folder is `member`, they can only be chosen from its granted members (400 otherwise). Changing to `member` also cleans up granted members of subfolders who can no longer see this folder, and the number of cleaned folders is reported on stderr.
- When the scope narrows, the server also removes review assignees who lost eligibility.
- Because `folder visibility` changes a visibility policy, it always requires `--yes` regardless of scope. Without it no request is sent and it is an input error (2), and the message warns that granted members of subfolders may also be cleaned up. Agents add `--yes` only after the user confirms.
- `folder access` prints one line per folder in the project. A `CONFIGURED` of `-` means this folder has no setting. An `INHERITED` of `true` means a parent setting made it narrower than its own setting.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 403 | `permission_denied` | 1 | Check with `aidf project access` that the API key user has the `member.manage` permission. |
| 400 | `invalid_input` | 2 | The `--scope` value is wrong, or `--grant` includes someone outside the parent folder's granted members. The message has that id. |
| 404 (`folder visibility`) | `api_error` | 1 | The folder is not in the project, or `--grant` includes someone who is not a project member. Check with `aidf folder tree` and `aidf project members`. |
| 404 (`folder inherited-visibility`) | `api_error` | 1 | The folder is not in the project. |
| 404 (`folder access`) | `api_error` | 1 | The project cannot be found. |

## review pages

Handles page-level review through `/api/v1/projects/{id}/documents/{projectDocumentId}/pages` (only `review tasks` uses `/api/v1/users/me/pending-tasks`). `projectDocumentId` is `PROJECT_DOCUMENT_ID` from `aidf documents`, and the page number is `PAGE` from `review pages`. If either is not a positive integer (up to 2147483647), no request is sent and it is an input error (2). The same page number given twice is sent once.

- Reading requires the API key user to have `data.access.all` or `data.access.category` on that project and access to the document's folder and category.
- `review pages` is a read but has a side effect. If a converted (`CONVERTED`) document has no page rows, the server creates them at this point.
- The XML from `review page` is the last submission or draft that was not rejected, or the analysis original if there is none. It downloads the `xml_path` the server gives (`/api/v1/files/{id}/download`) as is, and does not follow it if it has a different shape. `--xml-out -` and `--json` both write to stdout and cannot be used together.
- Without a page, `review confidence` lists pages by **id** (`PAGE_ID`), **not by number**. To see numbers with confidence, use `AI_CONFIDENCE` in `review pages`. For documents with judging turned off, the per-page query shows status `disabled`.
- `review rejudge` re-judges only pages without a result (judging failed). Pages already judged or not eligible are not rerun, and nothing new is started while judging is in progress. Requires the `flow.edit_run` permission.
- Writes (`draft`, `submit`, `approve`, `reject`) require review to be on for the document (`review on` on the stderr of `review pages`) and the API key user to be assigned to that page: a reviewer for `draft` and `submit`, an approver for `approve` and `reject`. Check assignments with `aidf assign list`.
- With one page, the single-page path checks `lockVersion` (optimistic locking). If `--lock-version` is omitted, it reads the current value with `GET pages/{pageNum}` and uses it, with a notice on stderr. This can overwrite changes someone made after you read the page. To behave like the UI, pass the `LOCK_VERSION` you read with `review page`. On success, `draft` and `submit` print the new lockVersion.
- With several pages, the bulk path is used. The server uses the current lockVersion and processes everything in one transaction; if any page fails, nothing is applied. `--lock-version` and `--xml` cannot be used in bulk. `submit`, `approve`, and `reject` send no request without `--yes`. This is because a bulk `submit` on a document with the approval stage off goes straight to DONE and a follow-up flow may run. Bulk approval does not store comments on the server, so giving `--comment` is an input error.
- A bulk `submit` skips pages already DONE. Skipped numbers are reported on stderr.
- If `--xml` is omitted in `submit`, the last saved draft is submitted. `reject` requires a `--comment` reason.
- In a document with the approval stage on, `submit` changes pages to SUBMITTED; with it off, straight to DONE. When every page of a document is DONE, the server continues with review completion (caching the final ZIP and running the review-complete follow-up flow in the project's workflow folder).

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 `INVALID_STATE_TRANSITION` | `invalid_input` | 2 | The action is not allowed in the current state. Check `STATUS` with `review page`. Only SUBMITTED pages can be approved or rejected. |
| 400 `APPROVER_REQUIRED` | `invalid_input` | 2 | The document has the approval stage on but no approver. Assign one with `aidf assign`. |
| 400 (other, writes) | `invalid_input` | 2 | For example, a page with no submission or draft history. Check its status with `review page`. |
| 400 (`rejudge`) | `invalid_input` | 2 | AI confidence judging is off for the document. Turn it on with `aidf analyzer enable-review --ai-confidence true`. |
| 401 | `auth` | 3 | Check the API key. |
| 403 (reads) | `permission_denied` | 1 | Check project data access permission and access to the document's folder and category. |
| 403 (writes) | `permission_denied` | 1 | Check that review is on for the document and that the API key user is assigned as that page's reviewer or approver, with `aidf assign list`. |
| 403 (`rejudge`) | `permission_denied` | 1 | Requires the `flow.edit_run` permission. |
| 404 | `api_error` | 1 | The document or page does not exist or cannot be accessed. Check `projectDocumentId` and the page number. |
| 409 | `lock_conflict` | 6 | The page changed elsewhere after you read it. Nothing was applied. Read it again with `review page`, check, and run again. |
| 502 | `api_error` | 1 | Temporary AIDF error. Try again later. |

## review status and assign

Handles the review landing page status (`/api/v1/projects/{id}/review/*`) and page assignments (`/api/v1/projects/{id}/documents/{projectDocumentId}/assignments`). The project is resolved in the same order as other commands. `projectDocumentId` is `PROJECT_DOCUMENT_ID` from `aidf review files` (the `id` in the document list). If `projectDocumentId` or a page number (including `pageNum` in an `assign apply` file) is not a positive integer (up to 2147483647), no request is sent and it is an input error (2).

- Status responses are based on the API key user. Admins (including the owner) see the whole project; members see only documents assigned to them. The `PROJECT` column of `review summary` (server `total*`, `pendingFiles`, `*Unassigned*`) is filled only for admins and is 0 for members. Your own completion rate is `-` (server `null`) if you have no assigned pages. Completion rate is per page; document counts are per document. The server caches the summary briefly (TTL), so it may not change immediately.
- There are three tabs: `all` (the whole project for admins, your assigned documents for members), `mine` (documents where you are the reviewer and have in-progress or rejected pages), and `my-approvals` (documents where you are the approver and have submitted pages). It is sent as the server value `myApprovals`. `--order-by` also takes kebab-case and is converted to the server value (`progress` → `progressPercent`).
- `--folder` covers that folder and its subfolders. `review files --scope direct` shows only documents directly in the folder, but with `--search` it searches subfolders too. A folder you cannot see returns 404 whether or not it exists.
- `review files` fetches one page at a time (`--limit` default 50, 1–200). If there is a next page, the total count and the next `--offset` value go to stderr.
- `review assignees` lists only ACTIVE members who can access the document's folder and category. Use `USER_ID` for `--reviewer` and `--approver` in `assign`. `REVIEW_ROLE` is the project review role (`REVIEWER`, `APPROVER`, `BOTH`, or `-` if none), and `ROLE` is the RBAC role name.
- `review settings --approval false` reverts every submitted (`SUBMITTED`) and rejected (`REJECTED`) page of the document to in progress (`IN_PROGRESS`), so it requires `--yes`. Turning it on only changes the flag. Assignments stay as they are either way. Review itself (`review_enabled`) is not turned on here (use `aidf analyzer enable-review`).
- For assignment writes (`set`, `update`, `replace`, `apply`), the server checks three things: that the API key user is a project admin (owner or admin), that review is on for the document, and that the assignee is a project member with access to the document's folder and category. Check permissions with `aidf project access` and assignees with `aidf review assignees` beforehand.
- User ids are strings. Use `USER_ID` from `aidf project members` or `aidf review assignees` as is. The reviewer and approver must be different people (if the same, no request is sent and it is an input error).
- With one page, the single-page path is used; with several, the bulk path. In bulk, if any page does not exist, nothing is changed. Giving the same page twice is an input error.
- `assign set` writes only to unassigned pages. If any page is already assigned, it returns 409 and does nothing. Use `update` (changes only assigned pages) or `replace` (overwrites if present, creates if missing) instead. `replace` overwrites current assignments, so it requires `--yes`.
- `assign update` takes both `--reviewer` and `--approver`. The current server treats a missing role as "not a member" and returns 404 when only one is sent (a server defect), so the CLI requires both. If any page has no assignment, it returns 404.
- An `assign apply` file is a JSON array shaped like `[{"pageNum":1,"reviewerId":"u1","approverId":"u2"}]`. The CLI wraps it as `{"assignments":[…]}`. Only these three keys are accepted; omitting `approverId` or setting it to `null` clears that page's approver. Only the pages in the file are overwritten (created if missing); **assignments of pages not in the file are kept**. Because it overwrites, it requires `--yes`.
- Write responses have no page numbers, so the human-readable table shows the internal `PAGE_ID`. Use `aidf assign list` to see page numbers.
- When you assign, the person whose role actually changed gets an assignment email (only if they turned on email notifications) and an in-app notification. A re-save with no change sends no notification.
- `assign list --role reviewer|approver` lists only pages where **the API key user** has that role, not every assignment for that role. To see all assignments of a document, omit `--role`.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 | `invalid_input` | 2 | The reviewer and approver are the same, or a query value is invalid. For `assign apply`, the body's `errorCode` is `SAME_REVIEWER_APPROVER`. |
| 401 | `auth` | 3 | Check the API key. |
| 403 (`review settings`, `assign` writes) | `permission_denied` | 1 | Requires project admin permission. Check with `aidf project access`. If you are an admin, check that review is on for the document and that the assignee can access the document's folder and category (`aidf review assignees`). |
| 404 | `api_error` | 1 | The project, folder, document, or page does not exist, or the API key user is not a project member. For assignment writes, the assignee is not a member (`aidf project members`), or with `update`, some page has no assignment. |
| 409 (`assign set`) | `conflict` | 6 | Some pages are already assigned, so nothing was assigned. Use `assign update` or `assign replace`. |
| 502 | `api_error` | 1 | Temporary AIDF error. Try again later. |

## ingestion

Manages ingestion sources that import documents from external storage, and ingestion jobs, through `/api/v1/projects/{id}/ingestion/*`. Reads (`sources`, `browse`, `jobs`, `job`, `items`) require a project member with the `ingestion.view` permission. Writes (`create`, `update`, `delete`, `schedule`, `run-now`, `collect`) require the API key user to be a project admin and also have the `ingestion.edit` permission.

- `--type` is `google-drive`, `s3`, `mcp`, `email-imap`, or `web-scraping`. Case and `_`/`-` are ignored, and it is converted to the server value (`GOOGLE_DRIVE` and so on).
- `--credentials` and `--root-config` are JSON object files. `-` is stdin; both cannot be stdin. The keys needed per type are below. If a required key is missing, no request is sent and it is an input error (2).

  | Type | `--credentials` | `--root-config` |
  |---|---|---|
  | `google-drive` | `serviceAccountJson` (service account JSON, as a string or object) | `folderId` (if omitted, items shared with the service account), `recursive` |
  | `s3` | `accessKeyId`, `secretAccessKey`, `sessionToken` (optional) | `bucket` (required), `prefix`, `region` (default `us-east-1`), `endpoint` |
  | `mcp` | `endpoint` (MCP server address), `token` (optional) | `uriPrefix`. The server fills `mode` and `toolMapping` after connecting |
  | `email-imap` | `user`, `password` | `host` (required), `port` (993), `secure` (true), `folder` (`INBOX`), `allowedExtensions`, `senderDomainAllowlist`, `enforceAuthResults` |
  | `web-scraping` | none (`{}` if omitted) | `pageUrl` (required), `allowedExtensions`. Must be on the server's allowed domain list |

- Credentials never appear on stdout, stderr, or in error messages. The server does not return them either and stores them encrypted. The server's error body is not copied into messages, so connector error text is not shown either.
- For `create` and `update` (when changing credentials or settings), the server tries to connect to the external source before saving. If the connection fails, nothing is saved and it returns 400. To see the reason, try saving the same values in the console.
- If `--folder` is omitted, documents are uploaded to a folder named after the source (`auto` in `TARGET_FOLDER`, `auto:<folder id>` once fixed). `update --clear-folder` clears the setting and goes back to the automatic folder.
- `update` sends only the given values. Input error (2) if none. `--credentials` and `--root-config` replace existing values as a whole (no merge). Changing mail ingestion filters makes the next run re-check past mail with the new filters.
- Note: if you change only the `--root-config` of a source registered by another member, the server verifies the connection with the registrant's credentials and saves.
- For a source whose registering member left the project, `browse`, `run-now`, `collect`, and `schedule --interval` return 409. Re-entering credentials with `update --credentials` makes the admin who entered them the new registrant.
- With `browse`, the server connects to the external source on the spot. Give a folder `ID` in `--parent` to look inside it. If there is a next page, stderr shows the command with `--cursor` added.
- `schedule --interval` takes `6h`, `12h`, `1d`, or `7d`. `--off` clears the interval and turns it off (manual ingestion only). If `--folder` is omitted, the target folder stays as is.
- With `run-now` and `collect`, the server fetches files from the external source and uploads them as documents. If project auto-run is on, uploaded documents are processed right away and use credits. `run-now` scans the whole source, skipping items already ingested. If the same source has an unfinished job, it creates nothing and prints that job id (with a notice on stderr).
- `collect --items` takes `ingestion browse --json` output (an object) or an item array. Each item needs `id` and `name`, and only the `id`, `name`, `mimeType`, and `size` the server accepts are sent. Folder items, an empty list, or more than 50 items send no request and are an input error (2). `--folder` applies to this job only and does not change the source settings. It may use credits, so no request is sent without `--yes`.
- Note (server defect): the current server rejects `collect` requests with 400 regardless of item shape. The item DTO (`IngestionItemDto`) has no validation decorators, so `forbidNonWhitelisted` treats even `id` and `name` as "fields that should not exist". Until it is fixed, use `run-now`. This hint is also appended to the 400 message of `collect`.
- `jobs` defaults to 50. If the number received equals `--limit`, the next `--offset` goes to stderr.
- `items` lists successes, failures, and skips. `REASON` is a code such as `ALREADY_INGESTED` (already ingested) or `UNSUPPORTED_FORMAT`. Jobs that ran before this feature may have an empty list.
- Source and job ids are positive integers.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 (`create`, `update`) | `invalid_input` | 2 | Check credentials, address, permissions, required keys, and `--folder`. The connection check to the external source may have failed. The reason the server gave is at the end of the message (`Server reason:`) and in `details.server_code` and `details.server_message` in `--json` (credential values you sent are masked as `***`). Nothing was saved. |
| 400 (`collect`) | `invalid_input` | 2 | Check the item shape and `--folder`. The current server may always return 400 because of the item validation defect; use `aidf ingestion run-now`. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Reads need `ingestion.view`; writes need project admin plus `ingestion.edit`. A source or job id from another project, or a job id that does not exist, also returns 403. |
| 404 | `api_error` | 1 | The source was deleted or the id does not exist. Check with `aidf ingestion sources`. |
| 409 `INGESTION_SOURCE_OWNER_LEFT` | `conflict` | 6 | The registering member left the project. Re-enter credentials with `aidf ingestion update <sourceId> --credentials`. |

## project

Manages the project itself and its members, roles, and invitations through `/api/v1/projects`. `create`, `default-status`, `create-default`, and `accept-invite` do not resolve a project; the rest resolve it in the same order as other commands. The project list is still `aidf projects`.

- Deleting a project, transferring ownership, inviting members, removing members, changing roles, and creating roles are not open to API keys (console login only). The server blocks them so a leaked key cannot pull in accounts or widen permissions.
- `--download` and `--auto-assign` in `project create` are sent only when given. If omitted, the server saves both as off (`false`). If you already have a project with the same name, nothing is created.
- With `--default-flow`, a "parse only" default flow is created and made the active flow. Even if this step fails, the project is created, and stderr suggests `aidf --project <id> flow use parse` (exit code 0).
- `project update` changes only the given values. If none, no request is sent and it is an input error (2). `--description ""` clears the description. Empty names are rejected.
- `project create-default` is the path the console onboarding calls. If a default project already exists, the server does not create a new one and overwrites its name and description (the server's default description if `--description` is omitted). So the CLI first looks for a default project among the projects you own, and if there is one, it sends no request and exits with `default_project_exists` (6). `details.project_id` in the `--json` error holds that project's id. To rename it, use `aidf --project <id> project update --name <name>`.
- `project default-status` is `true` even if you only have a received invitation.
- `project invitations` shows only invitations the API key user sent. While listing, the server changes expired pending invitations to `EXPIRED` and saves them (a read that changes state).
- Treat the `project accept-invite` token like a password. Passing it as an argument leaves it in shell history and the process list, so passing it on stdin with `-` is better. You can also give the whole link from the invitation email; the `token` value is extracted. The token never appears in output or errors. The invited email must match the API key user.
- If `allowedCategoryKeys` in `project access` is empty, it means all categories for admins and no category permission for others. `projectId` in `--json` is an internal server integer; do not use it in other commands.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 `PROJECT_NAME_DUPLICATE` (`create`, `update`) | `invalid_input` | 2 | You already have a project with the same name. Use another name. |
| 400 `INVITATION_EXPIRED` (`accept-invite`) | `invalid_input` | 2 | The invitation expired. Ask to be invited again. |
| 400 (`accept-invite`) | `invalid_input` | 2 | The invitation was already accepted or cancelled, or it was not sent to the API key user. |
| 400 | `invalid_input` | 2 | Check the name and description lengths. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | `update` needs admin, `member-sources` needs `member.manage`, and `permissions` needs `role.manage`. Otherwise, the API key user is a member but lacks the required permission (check with `aidf project access`). |
| 404 | `api_error` | 1 | The project does not exist or you are not a member. For `accept-invite`, the token is wrong. |

## whoami, credits

Calls `/api/v1/users/me` and `/api/v1/credits/*`. These are based on the API key user, so no project is resolved.

- Credit amounts are printed as the decimal strings the server gives. `TOTAL` in `credits balance` is the exact sum of the four sources.
- `credits history` is newest first. `--from` and `--to` are checked as `YYYY-MM-DD` (the server does not check the format). `--flow earned` shows only earnings; `spent` only spending. `AMOUNT` is negative for spending.
- For the next page, pass the `--cursor` printed to stderr with the other conditions unchanged. The server silently returns the first page for a broken cursor.
- `PURCHASED` in `credits caps` is the total top-up amount, including purchased credits used since the last top-up.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 401 | `auth` | 3 | Check the API key. |
| Empty response (`whoami`) | `error` | 1 | The API key user was deleted. Get a new key. |

## kg

Shows knowledge graph extraction run history through `/api/v1/projects/{id}/kg-runs`. The project is resolved in the same order as other commands, and any project member can use it.

- `kg runs` uses offset pagination. No total count is given. If there are more, the next `--offset` goes to stderr.
- The human-readable output of `kg run` is only a summary and distributions, sorted by count. Use `--json` for full triples and chunks. The original payload passed to the server is not available anywhere.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 400 | `invalid_input` | 2 | Check `--limit` and `--offset`. |
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | The API key user is a project member but lacks the required permission. Check with `aidf project access`. |
| 404 | `api_error` | 1 | The project or run does not exist, or the API key user is not a member of that project. Check `RUN_ID` with `aidf kg runs`. |

## webhook

Shows webhook delivery history through `/api/v1/projects/{id}/webhooks/…/deliveries`. Project admins only. Registering, editing, deleting, and test-sending subscriptions are not open to API keys (console only).

- With `--webhook`, only that subscription's history; without it, the whole project.
- The server silently ignores unknown `--status` and `--event` values and returns everything, so the CLI checks them before the request. `--status` is case-insensitive.
- The total count and the next `--offset` go to stderr.
- `TARGET` is the document uuid for document events and the ingestion job uuid for ingestion events.
- `lastResponseBody` in `webhook delivery` is the beginning of the receiver's response, so it is wrapped in quotes to show line breaks and control characters as is. Use `--json` for the raw text.

| Server response | Error `code` | Exit code | What to do |
|---|---|---|---|
| 401 | `auth` | 3 | Check the API key. |
| 403 | `permission_denied` | 1 | Check that the API key user is a project admin. |
| 404 | `api_error` | 1 | The project, subscription, or delivery does not exist or belongs to another project. |

## Input files

`parse` and `submit` take files, directories, and globs as arguments.

- For a directory, only regular files directly inside are used. Subdirectories and files starting with `.` are skipped.
- A glob (`in/*.pdf`) is expanded by aidf when the shell did not expand it (quotes, Windows). No match is an input error.
- If the only argument is `-`, or there are no arguments and stdin is not a terminal, paths are read from stdin, one per line. Empty lines are skipped.
- A path that appears several times is processed once.
- A missing file is reported as a failure for that file only, and the rest continue.

## parse

For each file:

1. Look up the state file by the file's SHA-256. If it was already submitted to the same project, skip the upload and continue from step 3 with that `document_uuid`. With `--force`, no lookup is done.
2. Upload and run only that document (`jobs/run-selected`). On success, record it in the state file.
3. Wait until done. On review pending or timeout, stop there and record that outcome in the state file.
4. Extract the results (see "Result flattening" below). The default `all` and `json`, `xml`, `images` go under `<dest>/<original name>/`; `md` creates a single `<dest>/<original name>.md` file and `zip` a single `<dest>/<original name>.zip` file. The original name is the file name without its extension. If names collide among the files passed at once (`a/r.pdf`, `b/r.pdf`), `<name>-<first 8 chars of SHA-256>` is used.

If it was interrupted or ended in review pending or timeout, run the same command again. Already submitted files are not uploaded again; it resumes from waiting. To resend a failed document, give `--force`. If AIDF does not know a document recorded in the state file (it was deleted), that file fails with a hint to use `--force`.

In text mode, stdout gets only the created file paths, one per line. Failures, review pending, and timeouts are reported on stderr, one line per file.

### Batch exit codes

Commands that process multiple inputs (`parse`, `submit`, `wait`) keep going when one input fails, and when done pick the exit code in this order:

1. If any input hit an authentication failure (3), server connection failure (7), or no active flow (2), that code. The remaining inputs would fail the same way, so inputs not yet started are skipped (not uploaded).
2. If anything failed, 1
3. Otherwise, if anything timed out, 5
4. Otherwise, if anything is review pending, 4
5. If everything succeeded, 0

No active flow means `run-selected` returned `blockedReason: NO_ACTIVE_FLOW`, or nothing was sent (`sentCount: 0`) while the document status is not in progress. The hint is `set a default flow first with aidf flow use parse`. See "flow use" above.

## Result flattening

An AIDF export is a ZIP. On the production server it contains nested ZIPs: `text_results.zip` (docinfo.xml and per-page `.md`, `.xml`, `.json`, `.tex`) and `image_results.zip` (page PNGs). The server does not guarantee entry names, so aidf selects by extension, not by name.

The default `all` discards nothing. `md`, `json`, `xml`, and `images` keep only the selected files and discard the rest. If you need another output, run the same `parse` again with a different `--output`. The same file is not uploaded again, so only the results are extracted again. `zip` skips the steps below and keeps the export ZIP as is.

1. Extract the export ZIP into a temporary directory.
2. Among the extracted files, extract `.zip` files one more level. `x/text_results.zip` is extracted into `x/text_results/` and the `.zip` is removed. ZIPs inside it are not extracted and stay as files.
3. The byte limit (`AIDF_MAX_RESULT_BYTES`, default 1 GiB) and the entry count limit are counted over the outer and inner archives combined. `..` and absolute-path entries are rejected in inner ZIPs too.
4. Only the files matching `--output` are placed in `--dest`.

| `--output` | Files selected | How they are placed |
|---|---|---|
| `md` | `.md` | Concatenated in natural path order (`sort -V`; `page2` before `page10`) into a single `<name>.md`. If the previous file does not end with a newline, one is inserted. Error if there is no `.md`. |
| `json` | `.json` | Placed directly under `--dest`. If file names collide (case-insensitive), all of them keep their relative paths from the ZIP. |
| `xml` | `.xml` | Same as `json`. |
| `images` | `.png` `.jpg` `.jpeg` `.gif` `.bmp` `.tif` `.tiff` `.webp` | Same as `json`. Empty list if none (not an error). |
| `all` (default) | Everything | Keeps the tree extracted through step 2 with relative paths as is (`text_results/…`, `image_results/…`). |
| `zip` | Not extracted | Keeps the export ZIP as a single `<name>.zip`. Inner ZIPs are not extracted either. Error if the body received is not a ZIP. |

The `md` and `zip` file names of `aidf result` are `<uuid>.md` and `<uuid>.zip` (`result --output zip` creates the same file as `download`). A file with the same name is overwritten. Every write goes to a temporary file in the same directory and is then renamed, so no half-written file is left if interrupted.

If results are not ready yet (export 409), `result` and `download` exit with code 1 and suggest `aidf wait`. If the document is waiting for review, they exit with `review_pending` (4), the same as `wait` and `parse`. `parse` waits.

If the workflow ends with a block that produces no result, such as data input or file format detection, export answers 409 `NO_FINAL_RESULT`. Waiting or running again does not change this, so `result` and `download` exit with `no_final_result` (6) and `parse` reports that file as failed without waiting. End the workflow with a block that produces a result.

## State file

A SQLite DB that remembers files submitted by `parse` and `submit`.

- Location: `<UserConfigDir>/aidf/state/state.db`. With `AIDF_STATE_DIR`, `<that directory>/state.db`.
- Key: (SHA-256 of the file content, project id). The same file is uploaded separately to different projects. The file name is not part of the key.
- Value: `document_uuid`, `outcome` (`submitted`, `succeeded`, `review_pending`, `timeout`, `failed`), `updated_at` (UTC, RFC 3339).
- Recorded only after submission (upload + run) succeeds. A file that was uploaded but failed to run is uploaded again on the next run.
- Safe to use from multiple goroutines in one process and from overlapping cron runs (WAL, 30-second lock wait).
- Safe to delete. After deleting it, the next run uploads every file again.
- The table layout is not part of the compatibility promise. Do not read it directly; use the commands.

## Global flags

| Flag | Meaning |
|---|---|
| `--json` | Writes results to stdout and errors to stderr as JSON. |
| `--quiet` | Turns off informational messages on stderr. Errors still appear. |
| `--base-url <url>` | AIDF address. Takes precedence over the config file and environment variables. |
| `--project <id>` | Project id. Takes precedence over the config file and environment variables. |

Global flags can go before the command (`aidf --json projects`), after it (`aidf projects --json`), or between positional arguments (`aidf config get project --json`). To pass a value starting with `-` as an argument, put `--` before it. Everything after `--` is a positional argument.

## Output rules

- Only data goes to stdout. Notices and errors go to stderr.
- On failure, nothing is written to stdout. However, batch commands (`parse`, `submit`, `wait`) write results for the inputs they processed even if some failed, and report the failures through the exit code and stderr errors. `flow test` and `flow test-status --wait` also write the run id line to stdout once the test run has started, even on failure, review pending, or timeout.

## Configuration precedence

Flag > environment variable > config file > default.

| Item | Flag | Environment variable | Config file key | Default |
|---|---|---|---|---|
| AIDF address | `--base-url` | `AIDF_BASE_URL` | `base_url` | `https://synapfoundry.ai` |
| Project | `--project` | `AIDF_DEFAULT_PROJECT_ID` | `project` | none |

The config file is `<UserConfigDir>/aidf/config.json`: `~/.config/aidf/config.json` on Linux, `~/Library/Application Support/aidf/config.json` on macOS, `%AppData%\aidf\config.json` on Windows.

```json
{ "base_url": "", "project": "" }
```

All environment variable names start with `AIDF_`. `aidf mcp` uses this table and the key store below as is, so it works with the key from `aidf login` without putting the key in the MCP registration. Other tuning values (`HTTP_TIMEOUT`, `POLL_TIMEOUT`, and so on) are set only through environment variables.


## API key storage

Lookup order for the key:

1. Environment variable `AIDF_API_KEY`
2. OS keyring (service name `aidf`): macOS Keychain, Windows Credential Manager, Linux Secret Service
3. File `<UserConfigDir>/aidf/credentials` (JSON, mode 0600)

`aidf login` saves to the keyring first, and to the file if the keyring is unavailable (headless Linux and so on). Where it was saved is reported on stderr. The key value never appears in any output.

If the environment variable is set, it is used before any saved key. `login` and `logout` report this on stderr in that case.

The key is sent only to `base_url`. A request follows a redirect only when the new address has the same scheme, host, and port as `base_url`; a redirect anywhere else (another port, `https://` to `http://`, another host) is not followed and the command fails with an error that names both addresses. Raw output downloads (`flow output`) follow no redirects at all.

## Exit codes

| Code | Meaning | Examples |
|---|---|---|
| 0 | Success | |
| 1 | General error | Network error after connecting, AIDF 403 or 5xx, document processing failure, selection build failure (`selection_failed`), results not yet available, failed activation in `flow use`, test run failed or stopped, test run on a document in a restricted folder |
| 2 | Input error | Unknown command or flag, wrong number of arguments, invalid config value, AIDF 400, project cannot be resolved, no active flow, unknown preset, activating a flow that cannot run, spec errors, no revision in the spec, the confirmation count of a batch job or `folder delete --recursive` differs from the current count (`confirm_count_mismatch`) |
| 3 | Authentication | No API key, AIDF 401 |
| 4 | Review pending | Documents waiting for console review in `parse`, `wait`, `result`, or `download`, `review_pending` in `flow test` |
| 5 | Timeout / not yet | Did not finish within `--timeout`, `flow output` result still uploading (`output_pending`). Running again later resolves it |
| 6 | Conflict | Every server 409 is 6 (except `output_pending`, which resolves on retry and is 5). `category create` when a category with the same name exists (`category_exists`); use the existing key. `folder delete` when the folder is not empty (`folder_not_empty`). `review draft`, `submit`, `approve`, `reject` when the page changed after you read it (`lock_conflict`). `project create-default` when a default project already exists (`default_project_exists`). `result` or `download` when the workflow produces no result (`no_final_result`). Any other 409 (`conflict`), such as a revision conflict or manual flow when applying a spec, pages already assigned, a batch job that already finished, or deleting a category in use |
| 7 | Server unreachable | Connection refused, DNS failure, connection timeout (`server_unreachable`). The request never reached the server, so write commands were not applied either. See "Server unreachable" below |

Exit codes of batch commands follow the order in "Batch exit codes" above.

### Server unreachable

If aidf cannot connect to the AIDF server, it is `server_unreachable`, exit code 7. A slow response after connecting is `timeout` (5), and a disconnect after connecting is `error` (1). `flow apply --dry-run` and `flow create --dry-run` are also validated by the server, so they give the same error when the server is down.

The message shows the address used and where it came from (the `--base-url` flag, the `AIDF_BASE_URL` environment variable, the `base_url` config file key, or the default). Check that the server is running and the address is right, and change the address with `--base-url` > `AIDF_BASE_URL` > `aidf config set base_url`. The original network error text is only in `details.cause` of `--json`.

```
$ aidf projects --base-url http://127.0.0.1:9
aidf: cannot connect to the AIDF server (http://127.0.0.1:9, --base-url flag). Check that the server is running and the address is right. The address is set by --base-url > AIDF_BASE_URL > aidf config set base_url
```

## `--json` output shapes

`aidf version --json`

```json
{"version":"1.4.0","schema_version":1}
```

`aidf projects --json`

```json
{"projects":[{"id":"P1abc","name":"Contracts"}]}
```

`aidf config list --json`

```json
{"base_url":"https://api.example.com","project":"P1abc"}
```

`aidf config get --json project`

```json
{"project":"P1abc"}
```

`aidf login --json`. `store` is `keyring` or `file`.

```json
{"store":"keyring"}
```

`aidf parse --json` (`submit` and `wait` have the same shape)

```json
{"results":[
  {"path":"in/contract.pdf","document_uuid":"1f0c…","outcome":"succeeded","files":["/home/me/out/contract/image_results/contract_0001.png","/home/me/out/contract/text_results/contract_0001.md","…"]},
  {"path":"in/quote.pdf","document_uuid":"77aa…","outcome":"review_pending","reused":true,"status":"review_pending"},
  {"path":"in/missing.pdf","outcome":"failed","error":"cannot access file: …"}
]}
```

- `results` is in input order.
- `outcome` is one of `succeeded`, `review_pending`, `timeout`, `failed`, `submitted` (`submit` only).
- `reused` is `true` if the upload was skipped using the state file record.
- `status` is the status string from the server; `files` is the absolute paths of created files (`parse` only).
- Fields without a value are omitted. `false` and empty lists are omitted too.

`aidf status --json`

```json
{"document_uuid":"1f0c…","status":"processing","class":"in_progress"}
```

`aidf result --output md --json`

```json
{"document_uuid":"1f0c…","files":["/home/me/out/1f0c….md"]}
```

`aidf upload --json`

```json
{"path":"a.pdf","document_uuid":"1f0c…","document_id":42}
```

`aidf download --json`

```json
{"document_uuid":"1f0c…","path":"/home/me/out/1f0c….zip"}
```

`aidf download --originals --document 42,43 --folder 7 --json`. With `--results` or `--analysis`, `kind` is `results` or `analysis`.

```json
{"kind":"originals","path":"/home/me/out/originals.zip","document_ids":[42,43],"folder_ids":[7]}
```

`aidf documents --json`. `folder_id` is `null` for the root, and `flow_status` is `null` if not run yet. `total_count` is only on the first page.

```json
{"items":[{"project_document_id":11,"document_id":42,"document_uuid":"550e…","name":"contract.pdf","folder_id":7,"flow_status":"CONVERTED","last_run_at":"2026-11-16T01:00:00.000Z","flow_error_message":null,"is_old_version":false,"page_count":3}],"next_cursor":null,"has_more":false,"total_count":1}
```

`aidf doc move 11 --folder 7 --json`. When moved to the root, `folder_id` is `null`.

```json
{"project_document_id":11,"folder_id":7}
```

`aidf doc category 11 cat_tq9pb3i1 --json`. With `--clear`, `category_key` and `category_name` are `null`.

```json
{"project_document_id":11,"category_key":"cat_tq9pb3i1","category_name":"Contract"}
```

`aidf folder list --json`. `folder create` and `folder move --json` print one folder in the same shape.

```json
{"folders":[{"id":7,"name":"Contracts","parent_folder_id":null,"created_at":"2026-11-16T01:00:00.000Z"}]}
```

`aidf folder create-path /bylaws/history --json`. Keys are path strings decided by the server.

```json
{"folder_ids_by_path":{"bylaws":8,"bylaws/history":9}}
```

`aidf folder delete 7 --json`. `deleted_folders` counts the folder itself plus its subfolders.

```json
{"folder_id":7,"deleted":true,"deleted_folders":1,"deleted_documents":0}
```

`aidf folder delete 7 --recursive --confirm-subfolders 2 --confirm-documents 12 --json`

```json
{"folder_id":7,"deleted":true,"deleted_folders":3,"deleted_documents":12}
```

`aidf jobs stop-all --yes --json`

```json
{"stopped_count":3}
```

`aidf jobs resume-all --yes --json`

```json
{"sent_count":2,"dispatched_document_ids":[42,43]}
```

`aidf flow presets --json`

```json
{"presets":[{"name":"parse","title":"Default flow","description":"…","needs_categories":false}]}
```

`aidf flow use parse --json`. `active_flow_id` is the project's active flow after the request. If `active` is `false`, it is an existing flow, not a new one.

```json
{"flow_id":"9b1e…","name":"Default flow","preset":"parse","active":true,"active_flow_id":"9b1e…"}
```

`aidf flow list --json`

```json
{"flows":[{"id":"3f0c…","name":"Classification flow","description":null,"updated_at":"2026-11-16T01:00:00Z","is_active":true}]}
```

`aidf flow active --json`. With no active flow, both are `null`; if the active id is not in the list, only `flow` is `null`.

```json
{"active_flow_id":"3f0c…","flow":{"id":"3f0c…","name":"Classification flow","description":null,"updated_at":"…","is_active":true}}
```

`aidf flow activate <flowId> --json`

```json
{"active_flow_id":"3f0c…"}
```

`aidf category list --json`. An empty description is an empty string.

```json
{"categories":[{"id":3,"key":"cat_tq9pb3i1","name":"Contract","description":"","deleted":false}]}
```

`aidf category create --name Contract --json`. `category update` and `category delete --json` print the category after the change without `created` (`deleted: true` for `delete`).

```json
{"id":3,"key":"cat_tq9pb3i1","name":"Contract","description":"","deleted":false,"created":true}
```

`aidf runs --json`. `flow_id` is present only while running and is `null` while queued. `total_count` is only on the first page.

```json
{"active_flow_id":"3f0c…","items":[{"document_uuid":"550e…","project_document_id":11,"name":"contract.pdf","status":"running","flow_id":"3f0c…","last_run_at":"2026-11-16T01:00:00.000Z"}],"next_cursor":null,"has_more":false,"total_count":1}
```

`aidf flow test --json` (`flow test-status` and `flow test-stop` have the same shape). `document` is the document in the "Test" folder that the run uses (with `--document` it is a copy, so its uuid differs from the original). When time runs out, `status` is `timeout` and `last_status` has the last server status seen.

```json
{"run_id":"7c1d…","flow_id":"3f0c…","status":"succeeded","document":{"document_uuid":"a91b…","project_document_id":812,"name":"contract.pdf"},"last_run_at":"2026-11-16T01:00:00.000Z"}
```

`aidf flow output --json`. Without `--all`, `skipped` is an empty list.

```json
{"flow_id":"3f0c…","run_id":"7c1d…","files":[{"node_id":"AnalyzeDocument-m0cN3","output_name":"zip_file","path":"/abs/out/AnalyzeDocument-m0cN3/zip_file/contract.zip","size_bytes":1048576,"content_type":"application/zip"}],"skipped":[{"node_id":"Chunker-c","output_name":"chunks","status":"too_large"}]}
```

`aidf batch download --json`. `path` is absolute.

```json
{"job_id":"7a3f…","files":[{"name":"part-0001.zip","path":"/abs/out/7a3f…/part-0001.zip","size_bytes":943718400}]}
```

`aidf doc external-ids --json` prints the server response as is, on one line.

```json
{"id":11,"externalIds":{"lawId":"009339","flSeq":"166005725"}}
```

`aidf analyzer analyze --json`

```json
{"document_uuid":"550e…","path":"/abs/out/550e….analysis.zip","size_bytes":52311}
```

`aidf analyzer enable-review --json` prints `{"document_uuid":"…"}`, and `aidf analyzer status --json` prints the server response as is, on one line (the shape is defined by the analysis engine).

`aidf ontology create --json`, `aidf ontology list --json`, `aidf ontology get --json`, `aidf ontology confirmed --json`, `aidf ontology approve --json`, and `aidf ontology reject --json` print the server response as is, on one line (camelCase).

```json
{"uuid":"8d2e…","reused":false,"contentHash":"…","schemaItemCount":12,"alignment":{"inserted":3,"revived":0,"skipped":0}}
{"itemIds":[11,12],"status":"confirmed","note":"…"}
```

`aidf selection create --json`, `aidf selection combine --json`, `aidf selection list --json`, `aidf selection get --json`, `aidf selection items --json`, and `aidf selection recompute --json` also print the server response as is, on one line (camelCase). With `--wait`, it is the last response seen after waiting.

```json
{"id":"5b1d…","status":"ready","criteria":{"flowStatuses":["FAILED"]},"totalCount":32000,"statusCounts":{"FAILED":32000},"error":null,"createdAt":"…","readyAt":"…","expiresAt":"…","summary":{"folders":[],"flowVersions":[],"failureCodes":[]},"sample":[],"recompute":null}
```

`aidf batch start --json`, `aidf batch get --json`, `aidf batch cancel --json`, `aidf batch list --json`, and `aidf batch results --json` print the server response as is, on one line (camelCase). The server DTO is the contract, and this CLI does not rename fields.

```json
{"id":"7a3f…","kind":"rerun","status":"running","selectionId":"5b1d…","params":{"allowUnknownVersion":false},"totalCount":32000,"processedCount":4000,"outcomeCounts":{"sent":3982,"failed":0,"skipped":18},"skipBreakdown":{"running":15,"latest_success":3},"cancelRequested":false,"inFlightCount":120,"settled":false,"error":null,"createdAt":"…","startedAt":"…","completedAt":null}
```

`aidf flow outputs --json`, `aidf flow describe --json`, `aidf flow apply --json`, `aidf flow create --json`, `aidf flow stages --json`, `aidf flow traces --json`, and `aidf flow trace --json` (including `--nodes`) print the server response as is, on one line. The shapes of the spec document and Langflow run history are defined by the server's workflow API contract, so this CLI does not rename fields. The spec and catalog are snake_case; run history is camelCase.

`aidf doc summary --json`, `aidf doc detail --json`, `aidf doc trace --json`, `aidf doc rename --json`, `aidf doc delete --json`, `aidf doc upload-limits --json`, `aidf jobs pause --json`, `aidf jobs get --json`, `aidf jobs status --json`, `aidf folder tree --json`, `aidf folder rename --json`, `aidf folder access --json`, `aidf folder inherited-visibility --json`, and `aidf folder visibility --json` print the server response as is, on one line (camelCase). `doc delete` is `{"success":true,"projectDocumentId":…,"projectPublicId":"…"}`, `jobs pause` is `{"documentId":<document_id>,"success":true,"message":"…"}` (here `documentId` is the integer `document_id`), and `folder visibility` is `{"folderId":…,"configuredScope":"owner"|"member"|null,"prunedFolderCount":…}`. `doc trace --json` is the full workflow engine trace, including per-stage inputs, outputs, and raw errors. `aidf doc pages-download --json` is `{"project_document_id":…,"type":"all","path":"…","size_bytes":…}`, built by the CLI.

`aidf review tasks --json`, `review pages --json`, `review stats --json`, `review page --json`, `review confidence --json`, `review rejudge --json`, `review history --json`, `review draft --json`, `review submit --json`, `review approve --json`, and `review reject --json` print the server response as is, on one line (camelCase). As an exception, `review page` follows the server shape `{"result":{...}}` with snake_case inner keys (`lock_version`, `xml_path`). `review history --latest` is `null` if there is no history. Single-page `draft` and `submit` return `{"success":true,"lockVersion":N}`, single-page `approve` and `reject` return `{"success":true}`, and bulk calls return `{"results":[{"pageNum":1,"success":true}]}`. The server returns `count` in `review stats` as a string.

`aidf review summary --json`, `aidf review folders --json`, `aidf review files --json`, `aidf review assignees --json`, `aidf review settings --json`, `aidf assign list --json`, `aidf assign set --json`, `aidf assign update --json`, `aidf assign replace --json`, and `aidf assign apply --json` print the server response as is, on one line (camelCase). `review files` is `{"items":[…],"total":N}`, and each row also has the assignee list (`assignees`) and AI confidence (`aiConfidence`, only for documents with it on). `assign set` and `update` return one object for one page and an array for several; `replace` always returns an array. Rows in write responses have no `pageNum`, only `pageId`. `assign apply` is `{"success":true,"saved":N,"message":"…"}`.

```json
{"pageId":101,"reviewerId":"u1","approverId":"u2","assignedAt":"2026-11-19T01:00:00.000Z","updatedAt":"2026-11-19T01:00:00.000Z"}
```

`aidf ingestion sources --json`, `create --json`, `update --json`, `schedule --json`, `browse --json`, `run-now --json`, `collect --json`, `jobs --json`, `job --json`, and `items --json` print the server response as is, on one line (camelCase). Source responses contain no credentials. `run-now` and `collect` are `{"jobId":9,"uuid":"…","status":"PENDING","alreadyRunning":false}`. `aidf ingestion delete --json` is `{"source_id":7,"deleted":true}`.

```json
{"id":7,"type":"S3","name":"Backup","rootConfig":{"bucket":"b"},"scheduleInterval":"1D","scheduleEnabled":true,"targetFolderId":null,"resolvedTargetFolderId":12,"lastRunAt":null,"nextRunAt":"2026-11-21T00:00:00.000Z","status":"ACTIVE","lastErrorCode":null,"lastErrorAt":null,"createdAt":"2026-11-20T00:00:00.000Z"}
```

`aidf project get --json`, `project create --json`, `project update --json`, and `project create-default --json` print a project object (`publicId`, `name`, `activeFlowId`, and so on); `project default-status --json` prints `{"exists":true}`; `project members --json`, `project roles --json`, `project permissions --json`, and `project invitations --json` print arrays; `project member-sources --json` prints `{"counts":{"<userId>":N}}`; `project access --json` prints a permission summary; `project accept-invite --json` prints `{"success":true,"projectPublicId":"…"}`; `whoami --json` prints a user object; `credits balance --json` prints `{"balance":{"welcomeCredit":"…",…}}`; `credits history --json` prints `{"items":[…],"hasMore":…,"nextCursor":…}`; `credits caps --json` prints `{"purchasedCap":"…"}`; `kg runs --json` prints `{"items":[…],"hasMore":…}`; `kg run --json` prints run details including full triples and chunks; `webhook deliveries --json` prints `{"items":[…],"totalCount":N}`; and `webhook delivery --json` prints a delivery object. All print the server response as is, on one line (camelCase).

Errors (stderr). `code` is one of `usage`, `auth`, `permission_denied`, `invalid_input`, `api_error`, `timeout`, `no_active_flow`, `failed`, `review_pending`, `preset_not_found`, `workflow_folder_missing`, `active_flow_not_set`, `workflow_unavailable`, `active_flow_not_executable`, `active_flow_required`, `spec_invalid`, `revision_conflict`, `flow_manual`, `revision_required`, `activate_failed`, `test_run_failed`, `test_run_cancelled`, `test_run_source_restricted`, `output_pending`, `output_too_large`, `output_expired`, `full_view_required`, `output_not_found`, `category_exists`, `category_not_found`, `folder_not_found`, `folder_not_empty`, `lock_conflict`, `confirm_count_mismatch`, `selection_failed`, `server_unreachable`, `error`. Batch commands put a result summary in `message` (`3 inputs: 1 failed, 1 timed out`). If something failed after a flow was created, `flow_id` holds its id. Spec apply rejections put structured content in `details`: only the relevant ones of `errors` (`spec_invalid`: `code`, `stage`, `key`, `detail`; for whole-spec errors `stage` is `null`), `current_revision` (`revision_conflict`), `reasons` (`flow_manual`), `existing_key` (`category_exists`), `current_count` (`confirm_count_mismatch` from `batch start`: the selection's current count), and `subfolders` and `documents` (`folder_not_empty`, `confirm_count_mismatch` from `folder delete`, and `usage` from `folder delete --recursive` without the confirm flags: what the folder holds now at all levels). A server connection failure puts `base_url` (the address used), `base_url_source` (`flag`, `env`, `file`, `default`), and `cause` (the original network error text) in `details`.

```json
{"error":{"code":"auth","message":"No API key. ...","exit_code":3}}
{"error":{"code":"active_flow_not_set","message":"Flow 9b1e… was created but ...","exit_code":1,"flow_id":"9b1e…"}}
{"error":{"code":"spec_invalid","message":"The spec is invalid ...","exit_code":2,"details":{"errors":[{"code":"type_mismatch","stage":"KGPipeline-k","key":"inputs.chunks","detail":"..."}]}}}
{"error":{"code":"revision_conflict","message":"After you read the spec ...","exit_code":1,"details":{"current_revision":9}}}
{"error":{"code":"category_exists","message":"A category with the same name already exists ...","exit_code":6,"details":{"existing_key":"cat_tq9pb3i1"}}}
{"error":{"code":"server_unreachable","message":"cannot connect to the AIDF server (http://127.0.0.1:9, --base-url flag). ...","exit_code":7,"details":{"base_url":"http://127.0.0.1:9","base_url_source":"flag","cause":"Get \"http://127.0.0.1:9/api/v1/projects/summary\": dial tcp 127.0.0.1:9: connect: connection refused"}}}
```

## Compatibility promise

Within the same major version, the following do not change:

- The meaning of the exit code table
- Existing field names and types in `--json` output and error JSON. Fields may be added, so ignore unknown fields.
- Error `code` strings
- `outcome` values and the category (`class`) names of the `status` command
- Result flattening rules (which extensions are selected and where they are placed)

If a breaking change is needed, `schema_version` and the major version go up. `message` text and human-readable table output are not part of the promise.

## User-Agent

Every request sends `User-Agent: aidf/<version> (<os>/<arch>; cli)`. Requests from the `aidf mcp` server end with `; mcp)`.
This includes the release check (`latest.json`) and the binary download from the distribution mirror, not only requests to AIDF.
