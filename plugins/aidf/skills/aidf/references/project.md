# Project, account, and ingestion

## Who am I and what may I do

```sh
aidf whoami --json
aidf project access --project P1 --json     # isOwner, isAdmin, permissions, allowedCategoryKeys
aidf project get --project P1 --json
aidf project members --project P1 --json
aidf credits balance --json
```

Check `project access` before admin-only work (folder visibility,
assignments, ingestion writes, webhook history) instead of probing with writes.
The API key has no scope of its own; it acts with its owner's project role.

- `project create --name N` makes a new project owned by the key's user.
  `project create-default` refuses with `default_project_exists` (exit 6) when
  a default project already exists (`details.project_id`); rename it with
  `project update --name` instead. Use create-default only when asked.
- `project update` changes only the flags you pass. Admin only.
- `project invitations` lists invitations the key's user sent; the server
  marks expired ones while reading. `project accept-invite -` reads the token
  from stdin; never put it in a command argument or chat.
- Deleting projects, inviting or removing members, and editing roles are not
  available with an API key.

## Credits, knowledge graph, webhooks

```sh
aidf credits history --flow spent --from 2026-11-01 --json
aidf kg runs --project P1 --json
aidf kg run RUN --project P1 --json
aidf webhook deliveries --status FAILED --project P1 --json   # admin only
aidf webhook delivery DELIVERY_UUID --project P1 --json
```

Follow the `--cursor`/`--offset` that stderr reports until there is no next
page before counting.

## Ingestion sources (external storage)

```sh
aidf ingestion sources --project P1 --json
aidf ingestion browse 7 --project P1 --json
aidf ingestion jobs --source 7 --project P1 --json
aidf ingestion items JOB --project P1 --json
```

- Reads need `ingestion.view`. Writes (`create`, `update`, `delete`,
  `schedule`, `run-now`, `collect`) need a project admin with `ingestion.edit`.
- `--credentials` and `--root-config` are JSON object files (`-` for stdin).
  Never echo credentials; the CLI and server do not print them back.
- `browse` contacts the external source from the server. `run-now --yes`
  collects the whole source and, with auto-run on, processes documents and
  spends credits. `delete --yes` stops scheduling but keeps job history and
  uploaded documents. Confirm these with the user.
- `collect --yes` can spend credits like `run-now`, but it currently fails
  with 400 because of a server validation defect; use `run-now` until it is
  fixed. The 400 message says so too.
