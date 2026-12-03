package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// ingestionTypes maps --type values to server enums.
var ingestionTypes = map[string]string{
	"google-drive": "GOOGLE_DRIVE",
	"s3":           "S3",
	"mcp":          "MCP",
	"email-imap":   "EMAIL_IMAP",
	"web-scraping": "WEB_SCRAPING",
}

// ingestionRequired lists keys each connector requires at construction. A server 400 carries no reason, so check first.
var ingestionRequired = map[string]struct{ credentials, rootConfig []string }{
	"GOOGLE_DRIVE": {credentials: []string{"serviceAccountJson"}},
	"S3":           {credentials: []string{"accessKeyId", "secretAccessKey"}, rootConfig: []string{"bucket"}},
	"MCP":          {credentials: []string{"endpoint"}},
	"EMAIL_IMAP":   {credentials: []string{"user", "password"}, rootConfig: []string{"host"}},
	"WEB_SCRAPING": {rootConfig: []string{"pageUrl"}},
}

// ingestionIntervals is the scheduled-ingestion interval enum.
var ingestionIntervals = []string{"6H", "12H", "1D", "7D"}

// maxIngestionItems caps the items in one ingestion job (server DTO ArrayMaxSize).
const maxIngestionItems = 50

const codeIngestionOwnerLeft = "INGESTION_SOURCE_OWNER_LEFT"

// ingestionErr rewrites default status messages (e.g. document 404) for the ingestion context. Error code and exit code are unchanged.
func ingestionErr(err error, badRequest string) error {
	var ae *api.APIError
	if !errors.As(err, &ae) {
		return err
	}
	e := classify(err)
	switch {
	case ae.Code == codeIngestionOwnerLeft:
		e.Message = "source not used because the member who registered it left the project (409 INGESTION_SOURCE_OWNER_LEFT). Re-enter credentials with aidf ingestion update <sourceId> --credentials to use it again"
	case ae.Status == http.StatusNotFound:
		e.Message = "ingestion source or job not found (404): the source was deleted or the id does not exist"
	case ae.Status == http.StatusForbidden:
		// The server also rejects a nonexistent job id with 403 (it does not tell it apart from another project's job).
		e.Message = "Ingestion access denied (403): the source or job id may not exist or may belong to another project, or you lack permission (read needs ingestion.view; write needs project admin + ingestion.edit)"
	case ae.Status == http.StatusBadRequest && badRequest != "":
		e.Message = badRequest
	}
	if ae.ServerMessage != "" {
		reason := ae.ServerMessage
		if ae.Code != "" {
			reason = ae.Code + ": " + reason
		}
		e.Message += ". Server reason: " + reason
		if e.Details == nil {
			e.Details = &ErrorDetails{}
		}
		e.Details.ServerCode, e.Details.ServerMessage = ae.Code, ae.ServerMessage
	}
	return e
}

// redactSent masks the credential values sent in this request inside the server's reason. A connection-check failure
// can carry the external server's response verbatim (IMAP and the like), which may repeat the username or password.
// Values under secret keys (password, token, ...) are masked whatever their length; other values only from 4
// characters up (so short values such as a port do not mangle the sentence).
func redactSent(err error, cred json.RawMessage) error {
	var ae *api.APIError
	if !errors.As(err, &ae) || ae.ServerMessage == "" || len(cred) == 0 {
		return err
	}
	var v any
	if json.Unmarshal(cred, &v) != nil {
		return err
	}
	var secrets []string
	var walk func(x any, secretKey bool)
	walk = func(x any, secretKey bool) {
		switch t := x.(type) {
		case string:
			if len(t) >= 4 || (secretKey && t != "") {
				secrets = append(secrets, t)
			}
		case map[string]any:
			for k, y := range t {
				walk(y, secretKey || isSecretKey(k))
			}
		case []any:
			for _, y := range t {
				walk(y, secretKey)
			}
		}
	}
	walk(v, false)
	ae.RedactServer(secrets)
	return err
}

// isSecretKey reports whether a credentials JSON key names a secret value (password, apiKey, accessToken, clientSecret, ...).
func isSecretKey(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"pass", "secret", "token", "key", "auth", "cred"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// ingestionObject reads a --credentials/--root-config file and checks that it is a JSON object.
// It contains credentials, so errors never include the content.
func (c *call) ingestionObject(path, what string) (json.RawMessage, map[string]json.RawMessage, error) {
	b, err := c.readInput(path, what)
	if err != nil {
		return nil, nil, err
	}
	var m map[string]json.RawMessage
	t := bytes.TrimSpace(b)
	if len(t) == 0 || t[0] != '{' || json.Unmarshal(t, &m) != nil {
		return nil, nil, usageError("%s must be a JSON object", what)
	}
	return t, m, nil
}

// ingestionInputs reads --credentials and --root-config. They cannot both be stdin.
func (c *call) ingestionInputs(credPath, rootPath string) (cred, root json.RawMessage, credKeys, rootKeys map[string]json.RawMessage, err error) {
	if credPath == "-" && rootPath == "-" {
		return nil, nil, nil, nil, usageError("--credentials and --root-config cannot both read stdin (-)")
	}
	if credPath != "" {
		if cred, credKeys, err = c.ingestionObject(credPath, "--credentials"); err != nil {
			return
		}
	}
	if rootPath != "" {
		if root, rootKeys, err = c.ingestionObject(rootPath, "--root-config"); err != nil {
			return
		}
	}
	return
}

func ingestionMissingKeys(m map[string]json.RawMessage, keys []string) []string {
	var out []string
	for _, k := range keys {
		if v, ok := m[k]; !ok || string(v) == "null" || string(v) == `""` {
			out = append(out, k)
		}
	}
	return out
}

func ingestionSourceArg(c *call) (int64, error) {
	if err := c.wantArgs(1); err != nil {
		return 0, err
	}
	return positiveIDArg("sourceId", c.args[0])
}

func ingestionFolderFlag(v int64) (*int64, error) {
	if v < 0 {
		return nil, usageError("--folder must be a positive integer: %d", v)
	}
	if v == 0 {
		return nil, nil
	}
	return &v, nil
}

// ingestionSchedule is the SCHEDULE column. Appends off when an interval is set but disabled.
func ingestionSchedule(s api.IngestionSource) string {
	switch {
	case s.ScheduleInterval == nil:
		return "-"
	case s.ScheduleEnabled:
		return *s.ScheduleInterval
	default:
		return *s.ScheduleInterval + "(off)"
	}
}

// ingestionTargetFolder is the TARGET_FOLDER column. If unset, it is the auto folder (its id once assigned).
func ingestionTargetFolder(s api.IngestionSource) string {
	if s.TargetFolderID != nil {
		return strconv.FormatInt(*s.TargetFolderID, 10)
	}
	if s.ResolvedTargetFolderID != nil {
		return "auto:" + strconv.FormatInt(*s.ResolvedTargetFolderID, 10)
	}
	return "auto"
}

func bindIngestionSources(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		list, err := cl.ListIngestionSources(ctx, project)
		if err != nil {
			return ingestionErr(err, "")
		}
		if c.g.json {
			return c.printRaw(list.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tTYPE\tNAME\tSTATUS\tSCHEDULE\tTARGET_FOLDER\tLAST_RUN\tNEXT_RUN\tLAST_ERROR")
		for _, s := range list.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Type, s.Name, s.Status, ingestionSchedule(s),
				ingestionTargetFolder(s), orDash(s.LastRunAt), orDash(s.NextRunAt), orDash(s.LastErrorCode))
		}
		return tw.Flush()
	}
}

const ingestionSaveRejected = "ingestion source not saved (400): a value is malformed, or the server failed to connect to the external source. Check credentials, address, permissions and --folder"

func bindIngestionCreate(fs *flag.FlagSet) func(context.Context, *call) error {
	typ := fs.String("type", "", "google-drive|s3|mcp|email-imap|web-scraping")
	name := fs.String("name", "", "Source name (up to 100 characters)")
	credentials := fs.String("credentials", "", "Credentials JSON object file (- for stdin). Optional for web-scraping")
	rootConfig := fs.String("root-config", "", "Browse root config JSON object file (- for stdin)")
	folder := fs.Int64("folder", 0, "Folder id for ingested documents (default: an auto folder named after the source)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		kind, ok := ingestionTypes[strings.ReplaceAll(strings.ToLower(strings.TrimSpace(*typ)), "_", "-")]
		if !ok {
			return usageError("--type must be one of google-drive, s3, mcp, email-imap, web-scraping: %q", *typ)
		}
		n := strings.TrimSpace(*name)
		if n == "" || utf8.RuneCountInString(n) > 100 {
			return usageError("--name must be 1-100 characters")
		}
		if *credentials == "" && kind != "WEB_SCRAPING" {
			return usageError("--credentials is required (JSON object file, - for stdin)")
		}
		target, err := ingestionFolderFlag(*folder)
		if err != nil {
			return err
		}
		cred, root, credKeys, rootKeys, err := c.ingestionInputs(*credentials, *rootConfig)
		if err != nil {
			return err
		}
		if cred == nil {
			cred = json.RawMessage(`{}`)
		}
		req := ingestionRequired[kind]
		if miss := ingestionMissingKeys(credKeys, req.credentials); len(miss) > 0 {
			return usageError("%s credentials require %s", kind, strings.Join(miss, ", "))
		}
		if miss := ingestionMissingKeys(rootKeys, req.rootConfig); len(miss) > 0 {
			return usageError("%s requires %s in --root-config", kind, strings.Join(miss, ", "))
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		src, err := cl.CreateIngestionSource(ctx, project, api.IngestionSourceCreate{
			Type: kind, Name: n, Credentials: cred, RootConfig: root, TargetFolderID: target,
		})
		if err != nil {
			return ingestionErr(redactSent(err, cred), ingestionSaveRejected)
		}
		if c.g.json {
			return c.printRaw(src.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, src.ID)
		return err
	}
}

func bindIngestionUpdate(fs *flag.FlagSet) func(context.Context, *call) error {
	name := fs.String("name", "", "New name (up to 100 characters)")
	credentials := fs.String("credentials", "", "New credentials JSON object file (- for stdin). Replaces them wholesale")
	rootConfig := fs.String("root-config", "", "New browse root config JSON object file (- for stdin). Replaces it wholesale")
	folder := fs.Int64("folder", 0, "Folder id for ingested documents")
	clearFolder := fs.Bool("clear-folder", false, "Clear the target folder and revert to the auto folder")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		n := strings.TrimSpace(*name)
		if utf8.RuneCountInString(n) > 100 {
			return usageError("--name must be at most 100 characters")
		}
		target, err := ingestionFolderFlag(*folder)
		if err != nil {
			return err
		}
		if target != nil && *clearFolder {
			return usageError("--folder and --clear-folder cannot be used together")
		}
		if n == "" && *credentials == "" && *rootConfig == "" && target == nil && !*clearFolder {
			return usageError("nothing to change: pass at least one of --name, --credentials, --root-config, --folder, --clear-folder")
		}
		cred, root, _, _, err := c.ingestionInputs(*credentials, *rootConfig)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		src, err := cl.UpdateIngestionSource(ctx, project, id, api.IngestionSourceUpdate{
			Name: n, Credentials: cred, RootConfig: root, TargetFolderID: target, ClearTargetFolder: *clearFolder,
		})
		if err != nil {
			return ingestionErr(redactSent(err, cred), ingestionSaveRejected)
		}
		if c.g.json {
			return c.printRaw(src.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, src.ID)
		return err
	}
}

func bindIngestionDelete(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "Confirm deleting the source and stopping scheduled ingestion")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		if err := needYes(*yes, "ingestion delete removes the source and stops scheduled ingestion (job history and uploaded documents are kept)."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		if err := cl.DeleteIngestionSource(ctx, project, id); err != nil {
			return ingestionErr(err, "")
		}
		if c.g.json {
			return c.printJSON(struct {
				SourceID int64 `json:"source_id"`
				Deleted  bool  `json:"deleted"`
			}{id, true})
		}
		_, err = fmt.Fprintln(c.app.Stdout, id)
		return err
	}
}

func bindIngestionBrowse(fs *flag.FlagSet) func(context.Context, *call) error {
	parent := fs.String("parent", "", "Native id of the folder to browse (default: the source's root)")
	cursor := fs.String("cursor", "", "Next page (the value the previous page printed to stderr)")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.BrowseIngestionSource(ctx, project, id, *parent, *cursor)
		if err != nil {
			return ingestionErr(err, "could not browse the external source (400): the server could not connect to it, or --parent/--cursor is wrong. Check the credentials")
		}
		if res.NextCursor != nil && *res.NextCursor != "" {
			next := fmt.Sprintf("aidf ingestion browse %d --cursor %s", id, ingestionShellQuote(*res.NextCursor))
			if *parent != "" {
				next += " --parent " + ingestionShellQuote(*parent)
			}
			c.notice("next page available: %s", next)
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tKIND\tNAME\tMIME_TYPE\tSIZE\tMODIFIED")
		for _, it := range res.Items {
			kind, size := "file", "-"
			if it.IsFolder {
				kind = "folder"
			}
			if it.Size != nil {
				size = strconv.FormatFloat(*it.Size, 'f', -1, 64)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.ID, kind, it.Name, ingestionDash(it.MimeType), size, ingestionDash(it.ModifiedAt))
		}
		return tw.Flush()
	}
}

func ingestionDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ingestionShellQuote quotes a value in a hint so it can be pasted into a shell as is.
func ingestionShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' ||
			(r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func bindIngestionSchedule(fs *flag.FlagSet) func(context.Context, *call) error {
	interval := fs.String("interval", "", "Scheduled ingestion interval 6h|12h|1d|7d")
	off := fs.Bool("off", false, "Turn off scheduled ingestion (manual only)")
	folder := fs.Int64("folder", 0, "Folder id for scheduled ingestion (default: keep the current value)")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		iv := strings.ToUpper(strings.TrimSpace(*interval))
		switch {
		case iv == "" && !*off:
			return usageError("pass --interval or --off")
		case iv != "" && *off:
			return usageError("--interval and --off cannot be used together")
		case iv != "" && !slices.Contains(ingestionIntervals, iv):
			return usageError("--interval must be one of 6h, 12h, 1d, 7d: %q", *interval)
		}
		target, err := ingestionFolderFlag(*folder)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		src, err := cl.UpdateIngestionSchedule(ctx, project, id, iv, !*off, target)
		if err != nil {
			return ingestionErr(err, "scheduled ingestion not changed (400): check --interval and --folder")
		}
		if *off {
			c.notice("scheduled ingestion turned off")
		} else {
			c.notice("scheduled ingestion every %s, next run %s", iv, orDash(src.NextRunAt))
		}
		if c.g.json {
			return c.printRaw(src.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, src.ID)
		return err
	}
}

// printIngestionJobStarted prints a started job. If a job is still in progress, the server returns it instead of creating one.
func (c *call) printIngestionJobStarted(res *api.IngestionJobStarted) error {
	if res.AlreadyRunning {
		c.notice("this source has unfinished job %d, so no new job was created", res.JobID)
	}
	c.notice("see progress with aidf ingestion job %d and uploaded documents with aidf ingestion items %d", res.JobID, res.JobID)
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	_, err := fmt.Fprintln(c.app.Stdout, res.JobID)
	return err
}

func bindIngestionRunNow(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "Confirm ingesting the whole external source as documents")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		if err := needYes(*yes, "ingestion run-now makes the server scan the whole external source and upload new files as documents. Uses credits if auto-run is on."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.RunIngestionNow(ctx, project, id)
		if err != nil {
			return ingestionErr(err, "")
		}
		return c.printIngestionJobStarted(res)
	}
}

// ingestionItems turns --items content into job items. Accepts the browse --json object (with an items array) or an item array,
// and drops fields the server DTO lacks (isFolder etc.).
func ingestionItems(b []byte) ([]api.IngestionItem, error) {
	t := bytes.TrimSpace(b)
	var raw []map[string]json.RawMessage
	if len(t) > 0 && t[0] == '{' {
		var wrapped struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if json.Unmarshal(t, &wrapped) != nil || wrapped.Items == nil {
			return nil, usageError("--items must be an item array or an object with an items array (ingestion browse --json output)")
		}
		raw = wrapped.Items
	} else if json.Unmarshal(t, &raw) != nil {
		return nil, usageError("--items must be an item array or an object with an items array (ingestion browse --json output)")
	}
	if len(raw) == 0 {
		return nil, usageError("--items has no items")
	}
	if len(raw) > maxIngestionItems {
		return nil, usageError("--items takes at most %d items at a time (got %d). Split it into several runs", maxIngestionItems, len(raw))
	}
	items := make([]api.IngestionItem, 0, len(raw))
	for i, m := range raw {
		var it api.IngestionItem
		var folder bool
		if m == nil || json.Unmarshal(m["id"], &it.ID) != nil || json.Unmarshal(m["name"], &it.Name) != nil || it.ID == "" || it.Name == "" {
			return nil, usageError("--items item %d has no string id or name", i+1)
		}
		if v, ok := m["mimeType"]; ok && string(v) != "null" && json.Unmarshal(v, &it.MimeType) != nil {
			return nil, usageError("--items item %d: mimeType is not a string", i+1)
		}
		if v, ok := m["size"]; ok && string(v) != "null" && json.Unmarshal(v, &it.Size) != nil {
			return nil, usageError("--items item %d: size is not a number", i+1)
		}
		if v, ok := m["isFolder"]; ok && json.Unmarshal(v, &folder) == nil && folder {
			return nil, usageError("--items item %d (%s) is a folder. Folders cannot be ingested; use ingestion browse --parent to pick files inside it", i+1, it.Name)
		}
		items = append(items, it)
	}
	return items, nil
}

func bindIngestionCollect(fs *flag.FlagSet) func(context.Context, *call) error {
	itemsPath := fs.String("items", "", "JSON file of items to ingest (- for stdin): ingestion browse --json output or an item array")
	folder := fs.Int64("folder", 0, "Folder id for this ingestion only (default: the source's target folder)")
	yes := confirmFlag(fs, "Confirm uploading the chosen items as documents (uses credits if auto-run is on)")
	return func(ctx context.Context, c *call) error {
		id, err := ingestionSourceArg(c)
		if err != nil {
			return err
		}
		if *itemsPath == "" {
			return usageError("--items is required (JSON file, - for stdin)")
		}
		target, err := ingestionFolderFlag(*folder)
		if err != nil {
			return err
		}
		b, err := c.readInput(*itemsPath, "--items")
		if err != nil {
			return err
		}
		items, err := ingestionItems(b)
		if err != nil {
			return err
		}
		if err := needYes(*yes, "ingestion collect uploads %d chosen items as documents. Uses credits if auto-run is on.", len(items)); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		res, err := cl.CreateIngestionJob(ctx, project, id, items, target)
		if err != nil {
			return ingestionErr(err, "ingestion job not created (400): check the item shape and --folder. The current server may always reject collect with 400 due to an item validation defect; use aidf ingestion run-now")
		}
		return c.printIngestionJobStarted(res)
	}
}

func ingestionJobRow(tw io.Writer, j api.IngestionJob) {
	name := "-"
	if j.SourceName != nil {
		name = *j.SourceName
	}
	fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\n", j.ID, j.SourceID, name, j.Status, j.RunMode,
		j.TotalCount, j.SuccessCount, j.FailCount, j.SkippedCount, j.CreatedAt, orDash(j.CompletedAt))
}

const ingestionJobHeader = "JOB_ID\tSOURCE_ID\tSOURCE\tSTATUS\tMODE\tTOTAL\tSUCCESS\tFAILED\tSKIPPED\tCREATED\tCOMPLETED"

// defaultIngestionJobsLimit is the default count for jobs. Without limit the server returns everything.
const defaultIngestionJobsLimit = 50

func bindIngestionJobs(fs *flag.FlagSet) func(context.Context, *call) error {
	source := fs.Int64("source", 0, "Only this source's jobs")
	limit := fs.Int("limit", defaultIngestionJobsLimit, "Number of entries to show")
	offset := fs.Int("offset", 0, "Number of entries to skip")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if *source < 0 {
			return usageError("--source must be a positive integer: %d", *source)
		}
		if *limit < 1 {
			return usageError("--limit must be at least 1: %d", *limit)
		}
		if *offset < 0 {
			return usageError("--offset must be at least 0: %d", *offset)
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		list, err := cl.ListIngestionJobs(ctx, project, *source, *limit, *offset)
		if err != nil {
			return ingestionErr(err, "")
		}
		if len(list.Items) == *limit {
			c.notice("there may be more: --offset %d", *offset+*limit)
		}
		if c.g.json {
			return c.printRaw(list.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, ingestionJobHeader)
		for _, j := range list.Items {
			ingestionJobRow(tw, j)
		}
		return tw.Flush()
	}
}

func ingestionJobArg(c *call) (int64, error) {
	if err := c.wantArgs(1); err != nil {
		return 0, err
	}
	return positiveIDArg("jobId", c.args[0])
}

func bindIngestionJob(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		id, err := ingestionJobArg(c)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		j, err := cl.GetIngestionJob(ctx, project, id)
		if err != nil {
			return ingestionErr(err, "")
		}
		if c.g.json {
			return c.printRaw(j.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, ingestionJobHeader)
		ingestionJobRow(tw, j.IngestionJob)
		return tw.Flush()
	}
}

func bindIngestionItems(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		id, err := ingestionJobArg(c)
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		list, err := cl.ListIngestionJobItems(ctx, project, id)
		if err != nil {
			return ingestionErr(err, "")
		}
		if c.g.json {
			return c.printRaw(list.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ITEM_ID\tSTATUS\tREASON\tNAME\tSOURCE_ITEM_ID\tDOCUMENT_UUID\tPROCESSED")
		for _, it := range list.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", it.ID, it.Status, orDash(it.ReasonCode), orDash(it.SourceName),
				it.SourceItemID, orDash(it.DocumentUUID), it.ProcessedAt)
		}
		return tw.Flush()
	}
}
