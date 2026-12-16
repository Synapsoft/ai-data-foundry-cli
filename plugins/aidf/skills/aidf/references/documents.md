# Document processing

Replace the example IDs and paths with the values for the current task.
Keep the selected `--base-url` too when using a nondefault deployment.

## Choose the shortest path

```sh
aidf parse "in/report.pdf" --project P1 --dest out --json
aidf submit "in/*.pdf" --project P1 --json
aidf wait UUID --project P1 --timeout 180 --json
aidf result UUID --project P1 --dest out --json
```

Use `parse` for a conversion that should produce files now. Use `submit` for
explicit asynchronous handoff, then keep its document UUIDs for `wait`/`result`.
`upload` only uploads; `download` saves an unexpanded result ZIP. Neither replaces
`parse`. `wait` does not download anything.

`parse`/`submit` accept files, directories, globs, or newline-delimited paths on
stdin (`-`). Directories contain **only their immediate regular, non-hidden
files**. For recursive PDF requests, enumerate matching files yourself, then
pass exact paths or a newline list. Quote paths and globs appropriately for the
shell, and use `--` before positional paths beginning with `-`.

Concurrency defaults to 4. Do not raise it speculatively; start with a small
representative sample for a new flow or a large batch. User-provided limits win.

## Interpret the batch, not only its exit code

`parse`, `submit`, and `wait` return `{"results":[...]}` even on partial failure.
Items have `path` and/or `document_uuid`, `outcome`, and optional `status`,
`reused`, `files`, `error`. Missing optional fields are normal.

| outcome | Action |
|---|---|
| succeeded | For parse, inspect `files`; for wait, call result when requested |
| submitted | Save UUID; wait later |
| timeout | Resume the UUID with wait/status, then result |
| review_pending | Report review is required; resume after the user completes it |
| failed | Read item.error; recover only the affected input if justified |

Exit priority is auth/no-active-flow, then any failure, then timeout, then review,
then success. A single exit code therefore cannot describe every input.
Authentication or absent active flow stops inputs that have not started; do not
say those files were uploaded. See [errors.md](errors.md).

## Resume and rerun

`parse`/`submit` reuse a successfully submitted UUID for the same content hash
and project. Repeating a timed-out parse normally continues from that UUID.
If the UUID is already known, `wait` and `result` make that intent clearer.
The state record is written only after upload **and submission** succeed; a
failed submission or lost response can leave an uploaded document without a
record. Do not describe every retry as duplicate-proof.

Use `--force` only for inputs deliberately being rerun, such as a confirmed
failed document after fixing its cause or reprocessing with a changed flow.
State keys do not include flow/revision: changing the active flow does not make
an unchanged file run again. Do not force the whole batch to fix one failed item.
Do not edit/delete the SQLite state DB to recover a job.

## Results

The server export is a ZIP holding nested `text_results.zip` (docinfo.xml and
per-page `.md`/`.xml`/`.json`/`.tex`) and `image_results.zip` (page images).

| `--output` | Result |
|---|---|
| `all` (default) | Both nested ZIPs extracted; whole tree kept under `<dest>/<name>/` (`text_results/…`, `image_results/…`). Nothing is discarded. |
| `md` | Page Markdown joined in natural page order into one `<dest>/<name>.md`. Everything else is discarded. Error if the flow produced no `.md`. |
| `json` / `xml` / `images` | Only that extension, under `<dest>/<name>/`. Everything else is discarded. `images` may legitimately be empty. |
| `zip` | Export ZIP saved unextracted as `<dest>/<name>.zip` (inner ZIPs untouched). |

Pick by the user's goal: one readable text → `md`; page images or structured
data → `all` or the specific kind; hand the raw archive to another tool → `zip`.
If a narrow output lacks what is now needed, rerun the same `parse` with another
`--output`: the content hash reuses the uploaded document, so only extraction
repeats. Pass `--output` explicitly when the shape matters: aidf releases before
this change default to `md` and have no `zip` (check `aidf version --json`).
JSON output **format selection** (`--output json`) is distinct from
machine-readable CLI reporting (`--json`).

`parse` uses the original file stem, with hash suffixes for input name collisions;
`result` uses the UUID. Returned `files` are absolute paths and authoritative.
`result` and other downloads can overwrite same-named files: use a separate dest
when preserving earlier results matters. CLI extracts nested result ZIPs itself;
do not apply the MCP server's older manual-unzip procedure.

Check paths and sample content before claiming completion. A succeeded run can
still produce poor extraction or lack the output format the user requested.

## Project documents and folders

```sh
aidf documents --project P1 --recursive --json
aidf documents --project P1 --folder 7 --status FAILED,STOPPED --json
aidf doc move 11 --folder 7 --project P1 --json
aidf doc category 11 cat_tq9pb3i1 --project P1 --json
aidf folder list --all --project P1 --json
aidf folder create-path /contracts/2026 --project P1 --json
aidf download --results --folder 7 --project P1 --dest out --json
```

A document has three IDs; keep each in its role. `project_document_id` is for
`doc move`/`doc category`; `document_id` is for `download --document`;
`document_uuid` is for `status`/`wait`/`result`/`download UUID`.

- `documents` without `--folder` lists only the **root** (documents in no
  folder). Add `--recursive` for the whole project. `--search` always searches
  subfolders, so do not compare a search result against one folder's contents.
  Before claiming a document is missing, follow `next_cursor` until
  `has_more` is false. `flow_status: null` means never run.
- `folder create` and `folder create-path` create duplicates when the name
  already exists. Run `folder list` (narrow with `--parent`) first.
- `folder delete` deletes only an empty folder. `folder_not_empty` (exit 6)
  means nothing was deleted; `details.subfolders`/`details.documents` give the
  counts at all levels. Move documents out with `doc move` unless the user wants
  them gone.
- `folder delete --recursive` deletes the folder with every subfolder and
  document in it, like the web. Alone it only shows the counts and exits 2:
  show them to the user, and only after they agree rerun with
  `--confirm-subfolders N --confirm-documents M` copied from that report.
  Never fill in counts the user has not seen. `confirm_count_mismatch` means
  the folder changed and nothing was deleted; confirm the new counts first.
  Deleted documents behave as with `doc delete`; runs already in progress keep
  going unless paused first with `jobs pause`.
- `download --originals|--results|--analysis` saves one unexpanded ZIP as
  `<dest>/originals.zip`, `<dest>/results.zip`, or `<dest>/analysis.zip`,
  overwriting the same name. Folders include their subfolders.
- `--results` is the output of the workflow's final block, only for documents
  whose workflow has finished; review-pending documents are left out (use
  `--analysis` for their pre-review output). `--analysis` is the
  document-analysis block's ZIP as produced: auto-corrections applied, review
  edits not applied, page images and `.tex` included. It is available for
  running or review-pending documents once this run's analysis has finished.
  Documents without that output are left out; if all are left out the command
  fails with `api_error` (exit 1) saying there is nothing to download, and no
  file is saved. For per-page results with review edits, use
  `doc pages-download`.
- An "expired or was already used" ticket error just needs the same command
  run again; each run gets a new ticket.
- `jobs stop-all --yes` stops queued and running documents and turns off
  auto-run. `jobs resume-all --yes` turns auto-run on and sends unprocessed
  documents; `sent_count: 0` may mean nothing was pending or no active flow.
  Both need the user's confirmation first.

## Inspect and change one document or folder

```sh
aidf doc summary --project P1 --json
aidf doc detail UUID --project P1 --json          # status, last run, failed stage, folder path
aidf doc trace 11 --project P1 --json             # stages of the last run only
aidf doc pages-download 11 --type md --dest out --project P1 --json
aidf jobs status --project P1 --json              # auto-run on/off, processing count
aidf folder tree --project P1 --json
```

- `doc trace` shows only the most recent run of that document; use
  `flow traces` for history across runs. 404 `TRACE_NOT_AVAILABLE` means the
  document never ran. 502 `TRACE_NOT_READY`/`TRACE_UPSTREAM_UNAVAILABLE` means
  the trace is not stored yet or the log server is unreachable; retry later.
- `doc pages-download` saves the latest per-page result including review edits
  to `<dest>/<project_document_id>.pages.zip`. It is not the original file
  (use `download --originals`) and not the workflow result (`download UUID`).
- `doc rename DOCUMENT_ID NAME` takes `document_id`. `doc delete 11 --yes`
  takes `project_document_id`, removes the document from the project, cannot be
  undone through the CLI, and does not stop a running workflow. Confirm first.
- `jobs pause UUID --yes` sets the document to `STOPPED` even if it already
  finished, and only a rerun undoes that. Use it only on queued or running
  documents, after the user confirms.
- `folder visibility`, `folder access`, and `folder inherited-visibility` need
  `member.manage`. `--scope all` clears this folder's setting so it inherits
  from its parent; `--grant` replaces the whole allowed-user list. Check
  `folder inherited-visibility` and get the user's agreement before changing.
  `folder visibility` always needs `--yes`; `--scope member` can also prune
  allowed users of subfolders. A 404 means the folder is not in the project or
  a `--grant` user is not a project member.

## Direct analysis (no workflow)

`aidf analyzer analyze UUID --format json,md --parser da --dest out --json`
runs the document analyzer directly on an uploaded document and saves the
raw ZIP to `out/UUID.analysis.zip` (not extracted). It spends credits and is
never retried; after a timeout, check credit use before running again. Prefer
`parse`/`result` unless the user asks for the analyzer itself or a specific
parser (`da`, `docling`, `mineru`). `analyzer status` shows engine health.
`analyzer enable-review UUID --approval true` turns on review for a document.
