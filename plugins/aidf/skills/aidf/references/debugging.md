# Execution diagnosis

Use known IDs directly. If the user asks about live work, `aidf runs --project P1
--json` returns running/queued documents. Follow `next_cursor` with `--cursor`
when needed; queued items can have `flow_id: null`. Do not confuse this with history.

For history and failed stages:

```sh
aidf flow traces FLOW --project P1 --status error --since 24h --json
aidf flow trace FLOW RUN --project P1 --json
aidf flow trace FLOW RUN --project P1 --node NODE --json
aidf flow outputs FLOW RUN --project P1 --json
aidf flow output FLOW RUN NODE OUTPUT --project P1 --dest out --json
```

Traces use `--page`/`--size`, not runs' cursor. Filter by the user's time window
and file/run rather than reading every trace. `run_id` from a test is a trace ID.
`flow trace --nodes`/`--node` retrieves a preview that may be truncated.
Read the failed span and relevant upstream output before proposing a correction.
Distinguish an execution error from an extraction-quality problem.

## Full outputs

Use `flow outputs` to list node names, output names, and storage status.
This response is server-native camelCase: `canDownload`, `outputs[].nodeId`,
`outputName`, `status`, `expiresAt`. Specs/catalog use snake_case; the CLI's
`flow output` download receipt uses `files[].node_id`, `output_name`, `path`.
Do not normalize these by guessing one universal naming scheme.

| status | Meaning and action |
|---|---|
| stored | Download the needed output; inspect the relevant region locally |
| pending | Capture is still uploading; bounded retry of the same output |
| too_large | No downloadable object was retained; repeating download cannot fix it |
| expired | Retention elapsed; consider a new run only if within the request's scope |

`canDownload:false` permits list/preview, not raw download. Explain the admin
permission requirement rather than retrying or changing credentials implicitly.
Capture is best effort and may be disabled/unavailable; an empty output list
does not prove the node never executed or produced nothing. Older runs may have
no capture. A missing trace can also mean an invalid ID or visibility restriction.
Check trace evidence before suggesting a new charged run.

Prefer one relevant output to `--all` for diagnosis. `--all` downloads stored
outputs, reports skipped entries, and can return exit 5 **after saving files**
when others are pending. An interrupted download batch also preserves saved
paths on stdout. Keep those paths; retry only the remaining outputs.
Do not claim skipped expired/too_large outputs were downloaded.

Inspect text/JSON selectively and keep large images, ZIPs, and full documents
out of the conversation unless needed. Downloads are placed under
`DEST/NODE/OUTPUT/`; returned paths are authoritative and same names can overwrite.
