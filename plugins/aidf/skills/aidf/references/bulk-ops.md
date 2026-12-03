# Bulk operations

Batch jobs run server-side over one selection set (a frozen snapshot of
documents). Both return a handle immediately and build or run in the
background. Responses with `--json` are server-native camelCase (`id`,
`status`, `totalCount`, `outcomeCounts`); the download receipt is CLI
snake_case (`job_id`, `files[].path`).

## Workflow

```sh
aidf selection create --status FAILED --folder 12 --subfolders --wait --project P1 --json
aidf selection get SID --project P1 --json        # totalCount, statusCounts
aidf batch start rerun --selection SID --confirm-count N --project P1 --json
aidf batch get JOB --project P1 --json            # poll within budget
aidf batch results JOB --project P1 --json
aidf batch download JOB --all --dest out --project P1 --json
aidf selection create --from-job JOB --outcome failed --wait --project P1 --json
```

1. Build the set with `--wait`. Exit 1 `selection_failed` carries the server
   reason; exit 5 means still building, so resume with `selection get`.
2. Show the user `totalCount` and `statusCounts` and agree on the scope.
   Use `selection items` to spot-check documents; `present:false` items were
   deleted or are no longer visible.
3. Start with `--confirm-count` set to that count.
4. To retry only the failures of a rerun, wait until `batch get` reports
   `settled: true`, then build a new set from the job with `--outcome failed`.
   Narrow or subtract sets with `--from-selection` or
   `selection combine difference LEFT RIGHT` instead of re-deriving criteria.

## Selection sets

- Criteria are ANDed; no criteria means the whole project. `--status` takes
  `UPLOADED`, `PROCESSING`, `CONVERTED`, `CREDIT_EXHAUSTED`, `FAILED`,
  `PENDING`, `STOPPED`, `REVIEW_PENDING` (repeat or comma-separate).
  `--since`/`--until` filter last run time (ISO 8601 or `24h`).
  `--external-id key=value` matches exactly; `key=prefix*` by prefix.
- A set is a snapshot: later status changes do not change its members.
  `selection recompute` counts changed and missing documents since the
  snapshot without changing the set.
- Sets expire 90 days after creation.

## Batch jobs

| Kind | Effect | Permission | Kind-only flags |
|---|---|---|---|
| rerun | Re-run documents on the active flow's current version | flow.edit_run | `--allow-unknown-version` |
| bundle | Split ZIP of original files plus manifest | data.access.all | none |
| move | Move documents to one folder | data.access.all | `--target-folder` or `--target-path`, `--create-path` |
| report | Daily/status/folder/failure CSVs and `report.md`; no `--selection` means whole project | data.access.all | none |

`aidf batch cancel JOB --project P1` stops a job.

- Starting is not idempotent: a repeated start creates a second job. After an
  uncertain response, run `aidf batch list` before starting again.
- Always pass `--confirm-count` with the count the user saw. On
  `confirm_count_mismatch` the set changed; report `details.current_count`
  and confirm with the user before retrying with the new count.
- `batch get` exits 0 for every status. Read `status`
  (`queued`/`running`/`completed`/`partially_failed`/`failed`/`cancelled`),
  `outcomeCounts`, `skipBreakdown`, and `error`. For rerun, `inFlightCount`
  and `settled` say whether sent documents finished; jobs completing does not
  mean documents finished converting.
- Poll with a bounded budget; long reruns can take hours. Return the job ID and
  the `batch get` command instead of waiting indefinitely.
- `cancel` stops a running job after its current chunk; documents already sent
  still process. Moves already applied stay applied.
- Results and jobs are deleted 90 days after the job ends.

## External IDs

`aidf doc external-ids PROJECT_DOCUMENT_ID --set key=value --project P1`
replaces the document's whole external-ID map: keys not given are deleted.
To change one key, read the current values first (`selection items` shows
`externalIds`) and send them all. `--clear` deletes all; `--from FILE` takes a
JSON object whose values must be strings (`{"lawId":"009339"}` keeps the
leading zeros). The ID is the project document ID (documents list `id`),
not the document UUID. Select by external ID with
`aidf selection create --external-id key=value` (or `key=prefix*`).
