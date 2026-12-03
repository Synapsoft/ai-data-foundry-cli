# Workflow specs and tests

## Inspect and bootstrap

```sh
aidf flow active --project P1 --json
aidf flow list --project P1 --json
aidf flow presets --project P1 --json
aidf flow stages --json
aidf flow describe FLOW --project P1 --json
```

An absent active flow is `active_flow_id: null`, exit 0 for `flow active`.
If parsing needs setup, inspect existing flows before creating another.
Without `--activate`, `flow use parse` creates and activates a preset flow only
when the project has no active flow; otherwise it creates nothing and prints the
existing active flow id (`created: false` in `--json`). With `--activate` it
always creates a new flow and makes it active.
Activate an appropriate existing flow instead when that satisfies the request.
`flow activate FLOW` changes future documents; it does not rerun existing ones.

## Edit an existing flow

1. Save `flow describe FLOW --json` to a JSON file. Prefer JSON when you edit:
   it preserves the server response and avoids YAML scalar coercion. Default YAML
   output exists for people who read or hand-edit the spec in a terminal; use it
   when the user wants a file they will edit themselves. `apply` accepts either.
2. Preserve the full `stages` list and `revision`; change only what is requested.
3. Before adding or editing a classify stage, run `aidf category list --project P1 --json`
   and use only keys from it; see "Classify stages need project categories".
4. Run `aidf flow apply edited.json --project P1 --dry-run --json`.
5. Correct `spec_invalid` using `error.details.errors[]` (`stage`, `key`, `code`,
   `detail`). Examine added/modified/**removed** stages before saving.
6. If saving is in scope, run the same apply without `--dry-run`. The CLI writes
   by default, unlike the MCP tool. Keep the new returned revision and stage IDs.
7. Test the saved flow on a sample if requested, then inspect the relevant results.

`flow.id` selects the flow; `--flow` must match it when both are present.
Omitted stages are deleted; unknown IDs create stages. Stage kinds cannot be
changed in place. Options are partial updates, but the stage list is a full DAG.
Use `from` for one default connection, `inputs` for named slots, and
`NODE.OUTPUT` for a particular output; use catalog names/types, not guessed slots.
The catalog lists only blocks the key's user may add. An existing flow may contain a
stage that is not in it; keep that stage as is and do not add new ones of its kind.
Preserve `{"$masked":true}` in existing flows: it keeps the secret unchanged.
`manual:true` means the flow cannot be represented/edited by this spec interface.

On `revision_conflict`, describe again, reapply the intended change while keeping
other edits, and dry-run again. Do not use `--latest-revision` to bypass conflict
checking unless the user explicitly requests overwriting concurrent changes.

## Classify stages need project categories

A classify stage's `category_key` must be a server-issued project category key
(`cat_xxxxxxxx`). Downstream stages read the routed document from
`CLASSIFY_STAGE.category_KEY_result`, for example
`DocuClassify-N6JEd.category_cat_tq9pb3i1_result`.

```sh
aidf category list --project P1 --json
aidf category create --name "Contracts" --description "Signed contracts" --project P1 --json
```

Check the list first and reuse an existing key. Create only missing categories,
then use the returned `key` in the spec. If the name already exists, `create`
exits 6 (`category_exists`) without creating anything and reports the existing
key in `error.details.existing_key`; use that key. Creating needs `flow.edit_run`.

Why: categories that exist only in the spec are overwritten by the project's
categories when Langflow opens or resyncs the node, so they vanish without warning.
Do not invent keys or reuse keys from another project.

## Experiment without changing production

`flow test` executes the latest **saved** spec, not a local file. Editing an
active flow before testing already affects production routing.

For an isolated experiment, describe the source, modify a copy, then:

```sh
aidf flow create --spec experiment.json --name "Sample experiment" --project P1 --dry-run --json
aidf flow create --spec experiment.json --name "Sample experiment" --project P1 --json
aidf flow test NEW_FLOW sample.pdf --project P1 --no-wait --json
aidf flow test-status NEW_FLOW RUN --project P1 --wait --timeout 180 --json
```

Do not add `--activate` for an experiment. New flows cannot use `$masked` secrets;
resolve required credential fields through the user's existing secret mechanism
or explain what prevents a valid clone. Do not copy secret placeholders as values.
The initial create already saves the modified stages; no extra apply is needed.
Saving into production and activation are separate from successful experimentation.

`flow create` and `flow use` are non-idempotent. If activation fails after creation,
read `error.flow_id`, inspect that flow, and activate it only if requested.
If a response is lost, inspect `flow list` and candidate specs before deciding
whether a retry would create another flow. Do not equate all 5xx with no write.

## Test lifecycle

`flow test FLOW FILE` and `flow test FLOW --document UUID` are mutually exclusive.
`--active` substitutes for FLOW; it does not isolate edits to the active flow.
Tests use the project root “테스트” (Test) folder; existing documents run as copies, and tests
do not change production document states or emit production webhooks. They still
consume credits and leave test documents. Do not describe tests as cost-free.

Keep `flow_id` and `run_id` even on exits 1/4/5. Resume with `test-status` and
the same IDs; calling `flow test` again starts another run. `test-status` without
`--wait` exits 0 even when the returned status is failed: read the status.
Terminal states are succeeded, review_pending, failed, cancelled. Read
[debugging.md](debugging.md) for failed stages or quality inspection.
To cancel a test the user wants stopped, use `flow test-stop FLOW RUN`.

## User ontologies (knowledge graph)

```sh
aidf ontology create ontology.json --name "Notice" --project P1 --json
aidf ontology get UUID --project P1 --json     # items[].id, kind, itemKey, status
aidf ontology approve UUID 11 12 --project P1
aidf ontology confirmed --project P1 --json
```

`create` sends the KG node's ontology JSON unchanged; it must be a JSON
object with `name`. Registering does not affect extraction: schema items stay
`pending` until approved. `reused:true` means an identical draft already
existed. Approval applies to later extractions only; already extracted
documents must be re-run (a `batch start rerun` over a selection). Multiple
item IDs are all-or-nothing. Alignment items (`type_isa`, `pred_equiv`) are
approved in the console's alignment queue, not here.
