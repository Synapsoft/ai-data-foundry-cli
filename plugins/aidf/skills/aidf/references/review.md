# Page review (HITL) and assignments

Review works per page of one document. Pages are addressed by
`project_document_id` (`PROJECT_DOCUMENT_ID` in `aidf documents`) plus the page
number (`PAGE` in `review pages`). `--json` output is server-native camelCase;
`review page --json` keeps the server's `{"result":{...}}` with snake_case keys.

## Find and read work

```sh
aidf review tasks --json                              # pages assigned to the key's user, all projects
aidf review files --tab mine --project P1 --json      # documents with my open pages
aidf review pages 11 --project P1 --json              # per-page status, lockVersion, assignees
aidf review page 11 3 --xml-out page3.xml --project P1 --json
aidf review confidence 11 3 --project P1 --json       # AI confidence findings for one page
aidf review history 11 3 --latest reject --project P1 --json
```

- `review pages` is a read with a side effect: for a converted document with no
  page rows, the server creates them.
- `review summary`, `review folders`, `review files` answer from the key
  user's point of view. Admins see the whole project; members see only their
  assigned documents. `--tab my-approvals` lists pages waiting for my approval.

## Write

```sh
aidf review draft 11 3 --xml page3.xml --lock-version 4 --project P1 --json
aidf review submit 11 3 --lock-version 5 --project P1 --json
aidf review approve 11 3 --project P1 --json
aidf review reject 11 3 --comment "Missing table" --project P1 --json
aidf review approve 11 3 4 5 --yes --project P1 --json   # bulk
```

- Writes need review enabled on the document and the key's user assigned to
  that page: `draft`/`submit` as reviewer, `approve`/`reject` as approver.
  A 403 usually means not assigned; check `aidf assign list 11`.
- One page uses the single-page route with an optimistic lock. Pass the
  `LOCK_VERSION` you read; omitting it re-reads the current value and can
  overwrite someone else's change. `lock_conflict` (exit 6) means the page
  changed after you read it; nothing was saved. Re-read, then decide.
- Several pages use the bulk route: one transaction, all or nothing, no
  lock check. Bulk `submit`/`approve`/`reject` need `--yes`; get the user's
  agreement on the page list first. Bulk submit on a document without the
  approval step makes pages DONE at once and can start the follow-up flow. Bulk approve does not store a comment.
- `reject` requires `--comment`. Approving the last open page completes review
  and triggers the follow-up flow; treat that as an outward-facing action.
- `review rejudge --yes` re-runs AI confidence only for pages without a
  verdict and costs LLM credits.
- `review settings 11 --approval false --yes` turns off the approval step and
  moves SUBMITTED/REJECTED pages back to IN_PROGRESS. Admin only.

## Assignments (project admin)

```sh
aidf project members --project P1 --json              # USER_ID values
aidf review assignees 11 --project P1 --json          # members who can see this document
aidf assign set 11 1 2 3 --reviewer u1 --approver u2 --project P1 --json
aidf assign update 11 2 --reviewer u3 --approver u2 --project P1 --json
aidf assign apply 11 plan.json --yes --project P1 --json
```

- All assignment writes require the key's user to be a project admin, review
  enabled on the document, and the assignees to be members who can access the
  document. Check with `aidf project access` and `review assignees`.
- `assign set` only fills unassigned pages (409 if any page is already
  assigned). `assign update` changes existing assignments and needs both
  `--reviewer` and `--approver`. `assign replace` upserts, overwriting current
  assignments, and needs `--yes`.
- `projectDocumentId` and page numbers must be positive and at most
  2147483647; otherwise the CLI sends nothing (exit 2).
- `assign apply` takes `[{"pageNum":1,"reviewerId":"u1","approverId":"u2"}]`
  and overwrites only the listed pages; pages not in the file keep their
  assignments. It needs `--yes`.
- Assignment changes notify the assignees (email and in-app).
