# Concepts

## AIDF integration

### parse_file

Uploads a local file to AIDF and runs the workflow. It polls the status, and when the job is done it downloads and extracts the result ZIP and returns the file paths. If polling times out or the job enters review, it returns the `document_uuid`, which you can later pass to `check_result`.

### check_result

Looks up a job's status once by `document_uuid`. If the job is done it retrieves the results; if it is still in progress it returns the current status. Use it to check the results of long-running or human-in-the-loop (HITL) review jobs later.

### run-selected

Runs only the specified documents and keeps the project's automatic run setting. Documents already being processed by automatic runs may be left out of the request, so when `sentCount: 0` comes back, also check the document status.

### documentId / documentUuid

The upload response carries two identifiers. `documentId` is a number used to select the documents to run with `run-selected`. `documentUuid` is a string used in the URLs of status lookups and result downloads.

### Active flow

The workflow that processes documents in a project. A project must have an active flow before documents can run. If none is set, `aidf` returns an error.

## aidf CLI

### Result flattening (flatten)

Unpacks `text_results.zip` and `image_results.zip` one more level from the ZIP that AIDF returns. Files for the requested output formats are picked by extension and saved to the destination folder. Markdown pages are joined in page order into a single file. [CLI guide](docs/cli.md)

### State file (state)

A local SQLite database that records submitted files. Keyed by the file's SHA-256 and the project, it stores the `document_uuid` and the last result. When an interrupted batch command is run again, files already submitted continue from their existing jobs.

## MCP client environment

### Sandbox path

The path in Anthropic's sandbox where files attached to a Claude chat are stored. A locally running `aidf mcp` cannot access that path. Passing a sandbox path to `parse_file` returns an error asking for a local file path.
