package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/state"
)

// Outcome values of item. Part of the --json compatibility promise.
const (
	outcomeSucceeded     = "succeeded"
	outcomeReviewPending = "review_pending"
	outcomeTimeout       = "timeout"
	outcomeFailed        = "failed"
	outcomeSubmitted     = "submitted"
)

// item is the result of one input in a batch command (parse, submit, wait).
type item struct {
	Path         string   `json:"path,omitempty"`
	DocumentUUID string   `json:"document_uuid,omitempty"`
	Outcome      string   `json:"outcome"`
	Reused       bool     `json:"reused,omitempty"`
	Status       string   `json:"status,omitempty"`
	Files        []string `json:"files,omitempty"`
	Error        string   `json:"error,omitempty"`
	err          error
}

func (it item) failed(err error) item {
	it.Outcome = outcomeFailed
	it.err = err
	it.Error = err.Error()
	if e := classify(err); e.Code == "no_active_flow" || e.Code == api.CodeServerUnreachable {
		it.Error = e.Message // ops messages are console hints; connection-failure messages carry a code, so they become CLI hints
	}
	return it
}

// fromResult copies a poll result into an item.
func (it item) fromResult(r ops.Result) item {
	it.Status = r.Status
	switch r.Outcome {
	case ops.OutcomeSucceeded:
		it.Outcome = outcomeSucceeded
		it.Files = r.Files
	case ops.OutcomeReviewPending:
		it.Outcome = outcomeReviewPending
	default:
		it.Outcome = outcomeTimeout
	}
	return it
}

// stopsBatch reports whether the error will fail the remaining inputs too (auth, no active flow, server unreachable).
// Continuing to upload after such an error only piles up documents in AIDF that will never run.
func stopsBatch(err error) bool {
	e := classify(err)
	return e.Exit == ExitAuth || e.Exit == ExitUnreachable || e.Code == "no_active_flow"
}

// batchError picks the exit code from batch results.
// auth, server unreachable, no active flow > failed (1) > timeout (5) > awaiting review (4) > success (0).
func batchError(items []item) error {
	var failed, timeout, review int
	for _, it := range items {
		switch it.Outcome {
		case outcomeFailed:
			if stopsBatch(it.err) {
				return classify(it.err)
			}
			failed++
		case outcomeTimeout:
			timeout++
		case outcomeReviewPending:
			review++
		}
	}
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{failed, "failed"}, {timeout, "timed out"}, {review, "awaiting review"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		}
	}
	msg := fmt.Sprintf("%d inputs: %s", len(items), strings.Join(parts, ", "))
	switch {
	case failed > 0:
		if len(items) == 1 {
			msg = items[0].Error
		}
		return &Error{Code: "failed", Message: msg, Exit: ExitError}
	case timeout > 0:
		return &Error{Code: "timeout", Message: msg + ". Run the same command again to keep waiting", Exit: ExitTimeout}
	case review > 0:
		return &Error{Code: "review_pending", Message: msg + ". Finish the review in the console, then run again", Exit: ExitReviewPending}
	}
	return nil
}

// runBatch runs inputs concurrency at a time. One input's failure does not block the others, but
// after a stopsBatch error, inputs not yet started are skipped. Results keep input order.
// inputs carry only Path or DocumentUUID. done is called under the lock each time an input finishes.
func runBatch(ctx context.Context, inputs []item, concurrency int, one func(context.Context, item) item, done func(item)) []item {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make([]item, len(inputs))
	sem := make(chan struct{}, concurrency)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, in := range inputs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			var it item
			if ctx.Err() != nil {
				it = in.failed(errors.New("skipped: the batch stopped after an earlier error"))
			} else {
				it = one(ctx, in)
			}
			if it.Outcome == outcomeFailed && stopsBatch(it.err) {
				cancel()
			}
			mu.Lock()
			out[i] = it
			done(it)
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func pathItems(paths []string) []item {
	items := make([]item, len(paths))
	for i, p := range paths {
		items[i] = item{Path: p}
	}
	return items
}

// report prints batch results and returns the error that sets the exit code.
// Text mode writes each input as it finishes (so long batches show progress); --json writes once at the end.
func (c *call) report(items []item) error {
	if c.g.json {
		if items == nil {
			items = []item{}
		}
		if err := c.printJSON(struct {
			Results []item `json:"results"`
		}{items}); err != nil {
			return err
		}
	}
	return batchError(items)
}

// printItem writes one input's result in text mode. stdout gets only values meant to be piped on.
func (c *call) printItem(it item, stdoutValues []string) {
	if c.g.json {
		return
	}
	c.out.Lock()
	defer c.out.Unlock()
	for _, v := range stdoutValues {
		fmt.Fprintln(c.app.Stdout, v)
	}
	label := it.Path
	if label == "" {
		label = it.DocumentUUID
	}
	switch it.Outcome {
	case outcomeFailed:
		fmt.Fprintf(c.app.Stderr, "aidf: %s: %s\n", label, it.Error)
	case outcomeTimeout:
		fmt.Fprintf(c.app.Stderr, "aidf: %s: still processing (document_uuid %s)\n", label, it.DocumentUUID)
	case outcomeReviewPending:
		fmt.Fprintf(c.app.Stderr, "aidf: %s: awaiting review (document_uuid %s)\n", label, it.DocumentUUID)
	}
}

func timeoutFlag(fs *flag.FlagSet) *int {
	return fs.Int("timeout", 0, "Max seconds to wait (default AIDF_POLL_TIMEOUT, 180)")
}

func concurrencyFlag(fs *flag.FlagSet) *int {
	return fs.Int("concurrency", 4, "Number of files to process concurrently")
}

func outputFlag(fs *flag.FlagSet) *string {
	kinds := make([]string, len(ops.OutputKinds))
	for i, k := range ops.OutputKinds {
		kinds[i] = string(k)
	}
	return fs.String("output", string(ops.DefaultOutput), "Output to fetch: "+strings.Join(kinds, "|"))
}

func parseOutputKind(s string) (ops.OutputKind, error) {
	if k := ops.OutputKind(s); slices.Contains(ops.OutputKinds, k) {
		return k, nil
	}
	return "", usageError("unknown --output value: %s", s)
}

func checkConcurrency(n int) error {
	if n < 1 {
		return usageError("--concurrency must be at least 1")
	}
	return nil
}

// fileJob is the execution context shared by parse and submit.
type fileJob struct {
	c       *call
	client  *api.Client
	cfg     *config.Config
	project string
	store   *state.Store
	force   bool
}

func (c *call) newFileJob(ctx context.Context, force bool) (*fileJob, func(), error) {
	cl, cfg, err := c.session()
	if err != nil {
		return nil, nil, err
	}
	project, err := c.resolveProject(ctx, cl, cfg)
	if err != nil {
		return nil, nil, err
	}
	dir, err := c.stateDir()
	if err != nil {
		return nil, nil, err
	}
	store, err := state.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	return &fileJob{c: c, client: cl, cfg: cfg, project: project, store: store, force: force}, func() { _ = store.Close() }, nil
}

// submit reuses the uuid if the state has the same (hash, project); otherwise, or with --force, it submits anew.
// State is recorded only after a successful submit: reusing a document whose run failed after upload would wait forever.
func (j *fileJob) submit(ctx context.Context, it item) (item, string) {
	path := it.Path
	if err := validateUploadPath(path); err != nil {
		return it.failed(err), ""
	}
	hash, err := state.HashFile(path)
	if err != nil {
		return it.failed(err), ""
	}
	if !j.force {
		e, ok, err := j.store.Lookup(ctx, hash, j.project)
		if err != nil {
			return it.failed(err), hash
		}
		if ok {
			it.DocumentUUID, it.Reused, it.Outcome = e.DocumentUUID, true, outcomeSubmitted
			j.c.notice("%s: already submitted, not uploading again (document_uuid %s)", path, e.DocumentUUID)
			return it, hash
		}
	}
	uuid, err := ops.Submit(ctx, j.client, j.project, path)
	if err != nil {
		return it.failed(err), hash
	}
	it.DocumentUUID, it.Outcome = uuid, outcomeSubmitted
	j.record(ctx, hash, it)
	return it, hash
}

// record saves state. On failure the document is already being processed, so the result stands and only a notice is printed.
func (j *fileJob) record(ctx context.Context, hash string, it item) {
	if err := j.store.Record(ctx, hash, j.project, it.DocumentUUID, it.Outcome); err != nil {
		j.c.notice("%s: %v", it.Path, err)
	}
}

func bindSubmit(fs *flag.FlagSet) func(context.Context, *call) error {
	force := fs.Bool("force", false, "Ignore the state file and upload again")
	concurrency := concurrencyFlag(fs)
	return func(ctx context.Context, c *call) error {
		if err := checkConcurrency(*concurrency); err != nil {
			return err
		}
		paths, err := c.inputPaths()
		if err != nil {
			return err
		}
		job, closeJob, err := c.newFileJob(ctx, *force)
		if err != nil {
			return err
		}
		defer closeJob()
		items := runBatch(ctx, pathItems(paths), *concurrency, func(ctx context.Context, in item) item {
			it, _ := job.submit(ctx, in)
			if it.Reused {
				// parse notices a 404 while polling, but submit does not wait. Check once so a deleted document is not reported as submitted.
				// Only a 404 counts as failure. Calling a transient error a failure would make the user upload the same file again with --force.
				if _, err := job.client.GetStatus(ctx, it.DocumentUUID); err != nil && isNotFound(err) {
					return it.failed(reusedLookupError(it.DocumentUUID, err))
				}
			}
			return it
		}, func(it item) {
			c.printItem(it, nonEmpty(it.DocumentUUID))
		})
		return c.report(items)
	}
}

func bindParse(fs *flag.FlagSet) func(context.Context, *call) error {
	output := outputFlag(fs)
	dest := fs.String("dest", ".", "Directory for results")
	concurrency := concurrencyFlag(fs)
	force := fs.Bool("force", false, "Ignore the state file and upload again")
	timeout := timeoutFlag(fs)
	return func(ctx context.Context, c *call) error {
		kind, err := parseOutputKind(*output)
		if err != nil {
			return err
		}
		if err := checkConcurrency(*concurrency); err != nil {
			return err
		}
		paths, err := c.inputPaths()
		if err != nil {
			return err
		}
		destDir, err := filepath.Abs(*dest)
		if err != nil {
			return usageError("invalid --dest path: %v", err)
		}
		job, closeJob, err := c.newFileJob(ctx, *force)
		if err != nil {
			return err
		}
		defer closeJob()
		dupStems := duplicateStems(paths)
		wait := time.Duration(*timeout) * time.Second

		items := runBatch(ctx, pathItems(paths), *concurrency, func(ctx context.Context, in item) item {
			it, hash := job.submit(ctx, in)
			if it.Outcome == outcomeFailed {
				return it
			}
			name := stem(it.Path)
			if dupStems[strings.ToLower(name)] {
				name += "-" + hash[:8] // so same-named files from different folders don't overwrite each other's results
			}
			outDir := destDir
			if !kind.SingleFile() {
				outDir = filepath.Join(destDir, name)
			}
			uuid := it.DocumentUUID
			r, err := ops.PollAndRetrieveWith(ctx, job.client, job.cfg, uuid, wait, func(ctx context.Context) ([]string, error) {
				return ops.FetchResult(ctx, job.client, job.cfg, uuid, kind, outDir, name)
			})
			switch {
			case err != nil && it.Reused:
				it = it.failed(reusedLookupError(uuid, err))
			case err != nil:
				it = it.failed(err)
			default:
				it = it.fromResult(r)
			}
			job.record(ctx, hash, it)
			return it
		}, func(it item) {
			c.printItem(it, it.Files)
		})
		return c.report(items)
	}
}

func bindWait(fs *flag.FlagSet) func(context.Context, *call) error {
	timeout := timeoutFlag(fs)
	return func(ctx context.Context, c *call) error {
		if len(c.args) == 0 {
			return usageError("document_uuid is required")
		}
		for _, u := range c.args {
			if err := ops.ValidateDocumentUUID(u); err != nil {
				return usageError("%v", err)
			}
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		wait := time.Duration(*timeout) * time.Second
		inputs := make([]item, len(c.args))
		for i, u := range c.args {
			inputs[i] = item{DocumentUUID: u}
		}
		items := runBatch(ctx, inputs, 4, func(ctx context.Context, it item) item {
			r, err := ops.Wait(ctx, cl, cfg, it.DocumentUUID, wait)
			if err != nil {
				return it.failed(err)
			}
			return it.fromResult(r)
		}, func(it item) {
			c.printItem(it, []string{it.DocumentUUID + "\t" + it.Outcome})
		})
		return c.report(items)
	}
}

func runStatus(ctx context.Context, c *call) error {
	uuid, err := c.uuidArg()
	if err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	ds, err := cl.GetDocumentStatus(ctx, uuid)
	if err != nil {
		return err
	}
	st := ds.Status
	class := ops.ClassifyStatus(st).String()
	if c.g.json {
		return c.printJSON(struct {
			DocumentUUID string               `json:"document_uuid"`
			Status       string               `json:"status"`
			Class        string               `json:"class"`
			Failure      *api.DocumentFailure `json:"failure,omitempty"`
		}{uuid, st, class, ds.Failure})
	}
	// The server also reports a stopped (jobs pause) document as failed. Only the failure code tells which it was.
	if f := ds.Failure; f != nil && f.Code != "" {
		c.notice("Failure reason: %s%s", oneLine(f.Code), detailSuffix(f.Message))
	}
	_, err = fmt.Fprintf(c.app.Stdout, "%s\t%s\n", st, class)
	return err
}

func bindResult(fs *flag.FlagSet) func(context.Context, *call) error {
	output := outputFlag(fs)
	dest := fs.String("dest", ".", "Directory for results")
	return func(ctx context.Context, c *call) error {
		kind, err := parseOutputKind(*output)
		if err != nil {
			return err
		}
		uuid, err := c.uuidArg()
		if err != nil {
			return err
		}
		destDir, err := filepath.Abs(*dest)
		if err != nil {
			return usageError("invalid --dest path: %v", err)
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, ops.ZipTimeout(cfg, 0))
		defer cancel()
		files, err := ops.FetchResult(ctx, cl, cfg, uuid, kind, destDir, uuid)
		if err != nil {
			return notReady(ctx, cl, err, uuid)
		}
		if c.g.json {
			return c.printJSON(struct {
				DocumentUUID string   `json:"document_uuid"`
				Files        []string `json:"files"`
			}{uuid, files})
		}
		for _, f := range files {
			fmt.Fprintln(c.app.Stdout, f)
		}
		return nil
	}
}

func bindDownload(fs *flag.FlagSet) func(context.Context, *call) error {
	dest := fs.String("dest", ".", "Directory for the ZIP")
	originals := fs.Bool("originals", false, "Bundle the uploaded originals of --document/--folder documents into one ZIP")
	results := fs.Bool("results", false, "Bundle the completed workflow results of --document/--folder documents into one ZIP")
	analysis := fs.Bool("analysis", false, "Bundle the document analysis output (analysis block ZIP, review edits not applied) of --document/--folder documents into one ZIP")
	var documents, folders idList
	fs.Var(&documents, "document", "document_id list (comma-separated, repeatable). Use with --originals/--results/--analysis")
	fs.Var(&folders, "folder", "Folder id list (comma-separated, repeatable, includes subfolders). Use with --originals/--results/--analysis")
	return func(ctx context.Context, c *call) error {
		var kinds []string
		if *originals {
			kinds = append(kinds, string(api.ZipOriginals))
		}
		if *results {
			kinds = append(kinds, string(api.ZipResults))
		}
		if *analysis {
			kinds = append(kinds, string(api.ZipAnalysis))
		}
		if len(kinds) > 1 {
			return usageError("use only one of --originals, --results, --analysis")
		}
		if len(kinds) == 1 {
			return c.downloadBulk(ctx, kinds[0], *dest, documents, folders)
		}
		if len(documents) > 0 || len(folders) > 0 {
			return usageError("use --document/--folder with one of --originals, --results, --analysis")
		}
		uuid, err := c.uuidArg()
		if err != nil {
			return err
		}
		path, err := filepath.Abs(filepath.Join(*dest, uuid+".zip"))
		if err != nil {
			return usageError("invalid --dest path: %v", err)
		}
		cl, cfg, err := c.session()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, ops.ZipTimeout(cfg, 0))
		defer cancel()
		if err := ops.DownloadExport(ctx, cl, cfg, uuid, path); err != nil {
			return notReady(ctx, cl, err, uuid)
		}
		if c.g.json {
			return c.printJSON(struct {
				DocumentUUID string `json:"document_uuid"`
				Path         string `json:"path"`
			}{uuid, path})
		}
		_, err = fmt.Fprintln(c.app.Stdout, path)
		return err
	}
}

// downloadBulk saves the originals, results or analysis ZIP of a document/folder set to dest/<kind>.zip (atomically replacing any existing file).
func (c *call) downloadBulk(ctx context.Context, kindName, dest string, documents, folders []int64) error {
	if len(c.args) > 0 {
		return usageError("--originals/--results/--analysis take no positional args. Select with --document/--folder")
	}
	if len(documents) == 0 && len(folders) == 0 {
		return usageError("one of --document or --folder is required")
	}
	if err := ops.RequirePositiveIDs("--document", documents); err != nil {
		return usageError("%v", err)
	}
	if err := ops.RequirePositiveIDs("--folder", folders); err != nil {
		return usageError("%v", err)
	}
	if err := api.ValidateZipSelection(documents, folders); err != nil {
		return usageError("%v", err)
	}
	kind, name, err := ops.ZipKind(kindName)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(filepath.Join(dest, name))
	if err != nil {
		return usageError("invalid --dest path: %v", err)
	}
	cl, cfg, err := c.session()
	if err != nil {
		return err
	}
	project, err := c.resolveProject(ctx, cl, cfg)
	if err != nil {
		return err
	}
	limit := ops.ZipTimeout(cfg, 0)
	err = ops.SaveZip(ctx, cl, cfg, ops.ZipRequest{
		ProjectID: project, Kind: kind, DocumentIDs: documents, FolderIDs: folders, Timeout: limit,
	}, path)
	if errors.Is(err, api.ErrEmptyZip) {
		return &Error{Code: "api_error", Message: err.Error(), Exit: ExitError}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("ZIP transfer did not finish within the time limit (%s). Increase AIDF_ZIP_TIMEOUT or narrow --document/--folder: %w", limit, context.DeadlineExceeded)
	}
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printJSON(struct {
			Kind        string  `json:"kind"`
			Path        string  `json:"path"`
			DocumentIDs []int64 `json:"document_ids"`
			FolderIDs   []int64 `json:"folder_ids"`
		}{kindName, path, orEmpty(documents), orEmpty(folders)})
	}
	_, err = fmt.Fprintln(c.app.Stdout, path)
	return err
}

func runUpload(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	path := c.args[0]
	if err := validateUploadPath(path); err != nil {
		return err
	}
	cl, cfg, err := c.session()
	if err != nil {
		return err
	}
	project, err := c.resolveProject(ctx, cl, cfg)
	if err != nil {
		return err
	}
	up, err := cl.UploadDocument(ctx, project, path)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printJSON(struct {
			Path         string `json:"path"`
			DocumentUUID string `json:"document_uuid"`
			DocumentID   int64  `json:"document_id"`
		}{path, up.DocumentUUID, up.DocumentID})
	}
	_, err = fmt.Fprintln(c.app.Stdout, up.DocumentUUID)
	return err
}

// reusedLookupError is the error for failing to read the document the state file points to. If the document was deleted, it says to upload again with --force.
func reusedLookupError(uuid string, err error) error {
	if isNotFound(err) {
		return fmt.Errorf("document %s from the state file was not found in AIDF. Upload again with --force: %w", uuid, err)
	}
	return err
}

func isNotFound(err error) bool {
	var ae *api.APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

func isForbidden(err error) bool {
	var ae *api.APIError
	return errors.As(err, &ae) && ae.Status == http.StatusForbidden
}

// notReady turns an export 409 into a message that shows what to do next.
// Documents that failed processing also get 409, so check the status once to catch cases where waiting won't help.
func notReady(ctx context.Context, cl *api.Client, err error, uuid string) error {
	if api.IsNotExportable(err) {
		st, serr := cl.GetStatus(ctx, uuid)
		if serr == nil && ops.ClassifyStatus(st) == ops.StatusFailed {
			return fmt.Errorf("document processing failed, so there are no results to fetch (status %s). Check with aidf status %s", st, uuid)
		}
		// Report it with the same exit code (4) as wait and parse.
		if serr == nil && ops.ClassifyStatus(st) == ops.StatusReviewPending {
			return &Error{Code: outcomeReviewPending, Exit: ExitReviewPending,
				Message: fmt.Sprintf("The document is waiting for review (status %s), so there is no result yet. Finish the review in the console, then run this again", st)}
		}
		return fmt.Errorf("results are not ready yet (still processing or awaiting review). Wait with aidf wait %s, then run again", uuid)
	}
	return err
}

func (c *call) uuidArg() (string, error) {
	if err := c.wantArgs(1); err != nil {
		return "", err
	}
	if err := ops.ValidateDocumentUUID(c.args[0]); err != nil {
		return "", usageError("%v", err)
	}
	return c.args[0], nil
}

// resolveProject picks, in order: --project > env > config file > the only project, if there is just one.
func (c *call) resolveProject(ctx context.Context, cl *api.Client, cfg *config.Config) (string, error) {
	p, err := ops.ResolveProjectID(ctx, cl, cfg, "")
	if err == nil {
		return p, nil
	}
	var ae *api.APIError
	if errors.As(err, &ae) {
		return "", err
	}
	return "", usageError("%v\nSpecify --project or save one with aidf config set project <id>", strings.TrimSpace(err.Error()))
}

// validateUploadPath adds CLI hints to ops.ValidateUploadPath. Path problems are usage errors.
func validateUploadPath(path string) error {
	err := ops.ValidateUploadPath(path)
	if err == nil {
		return nil
	}
	var ae *ops.AccessError
	if errors.As(err, &ae) {
		return usageError("cannot access file: %v", ae.Err)
	}
	return usageError("%v", err)
}

// inputPaths expands args (files, directories, globs) into a file list. If the only arg is "-",
// or there are no args and stdin is not a terminal, it reads one path per line from stdin.
// Directories contribute only their immediate regular files (subfolders and dotfiles are skipped).
func (c *call) inputPaths() ([]string, error) {
	args := c.args
	if (len(args) == 0 && !c.app.StdinIsTerminal) || (len(args) == 1 && args[0] == "-") {
		var err error
		if args, err = readLines(c.app); err != nil {
			return nil, err
		}
	}
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[filepath.Clean(p)] {
			seen[filepath.Clean(p)] = true
			paths = append(paths, p)
		}
	}
	for _, a := range args {
		fi, err := os.Stat(a)
		switch {
		case err == nil && fi.IsDir():
			entries, err := os.ReadDir(a)
			if err != nil {
				return nil, usageError("cannot read directory: %v", err)
			}
			for _, e := range entries {
				if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
					add(filepath.Join(a, e.Name()))
				}
			}
		case err != nil && strings.ContainsAny(a, "*?["):
			matches, gerr := filepath.Glob(a)
			if gerr != nil || len(matches) == 0 {
				return nil, usageError("no files match pattern: %s", a)
			}
			for _, m := range matches {
				add(m)
			}
		default:
			add(a) // missing files are reported as per-file failures (other files keep going)
		}
	}
	if len(paths) == 0 {
		return nil, usageError("no files to process. Pass files, directories or globs, or list paths on stdin")
	}
	return paths, nil
}

func readLines(a *App) ([]string, error) {
	var lines []string
	sc := bufio.NewScanner(a.Stdin)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("failed to read stdin: %w", err)
	}
	return lines, nil
}

func stem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func duplicateStems(paths []string) map[string]bool {
	count := map[string]int{}
	for _, p := range paths {
		count[strings.ToLower(stem(p))]++ // they also collide on case-insensitive file systems
	}
	dup := map[string]bool{}
	for s, n := range count {
		if n > 1 {
			dup[s] = true
		}
	}
	return dup
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
