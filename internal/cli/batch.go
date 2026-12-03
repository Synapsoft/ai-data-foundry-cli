package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

var (
	handlePattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	resultNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// handleArg validates a server-issued uuid handle (batch job, selection set, ontology).
func handleArg(kind, v string) (string, error) {
	if !handlePattern.MatchString(v) {
		return "", usageError("%s must be a uuid: %q", kind, v)
	}
	return v, nil
}

// batchKind holds the input rules for one batch job kind. The server accepts only that kind's fields.
type batchKind struct {
	name      string
	selection bool     // whether --selection is required
	flags     []string // flags specific to this kind
}

var batchKinds = []batchKind{
	{"rerun", true, []string{"allow-unknown-version"}},
	{"bundle", true, nil},
	{"move", true, []string{"target-folder", "target-path", "create-path"}},
	{"report", false, nil},
}

func findBatchKind(name string) (batchKind, error) {
	names := make([]string, len(batchKinds))
	for i, k := range batchKinds {
		if k.name == name {
			return k, nil
		}
		names[i] = k.name
	}
	return batchKind{}, usageError("unknown job kind: %q (valid: %s)", name, strings.Join(names, ", "))
}

// checkKindFlags rejects flags that belong to another kind. set holds the flag names given on the command line.
func (k batchKind) checkKindFlags(set map[string]bool) error {
	for _, other := range batchKinds {
		if other.name == k.name {
			continue
		}
		for _, f := range other.flags {
			if set[f] {
				return usageError("--%s applies only to %s jobs", f, other.name)
			}
		}
	}
	return nil
}

func bindBatchStart(fs *flag.FlagSet) func(context.Context, *call) error {
	selection := fs.String("selection", "", "target selection set id (required except for report; report without it covers the whole project)")
	confirm := fs.Int64("confirm-count", 0, "confirmed selection set count; the job does not start if the current count differs")
	allowUnknown := fs.Bool("allow-unknown-version", false, "rerun: run even if the active flow version cannot be verified")
	targetFolder := fs.Int64("target-folder", 0, "move: destination folder id")
	targetPath := fs.String("target-path", "", "move: destination folder path (/forms/2024)")
	createPath := fs.Bool("create-path", false, "move: create --target-path if it does not exist")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		kind, err := findBatchKind(c.args[0])
		if err != nil {
			return err
		}
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		if err := kind.checkKindFlags(set); err != nil {
			return err
		}
		start := api.BatchJobStart{Kind: kind.name}
		switch {
		case *selection != "":
			if start.SelectionSetID, err = handleArg("--selection", *selection); err != nil {
				return err
			}
		case kind.selection:
			return usageError("%s jobs require --selection", kind.name)
		case set["confirm-count"]:
			return usageError("--confirm-count requires --selection")
		}
		if set["confirm-count"] {
			if *confirm < 0 {
				return usageError("--confirm-count must be non-negative: %d", *confirm)
			}
			start.ConfirmCount = confirm
		}
		if set["allow-unknown-version"] {
			start.AllowUnknownVersion = allowUnknown
		}
		if kind.name == "move" {
			if set["target-folder"] == set["target-path"] {
				return usageError("move jobs take exactly one of --target-folder or --target-path")
			}
			if set["target-folder"] {
				if *targetFolder < 1 {
					return usageError("--target-folder must be a positive integer: %d", *targetFolder)
				}
				start.TargetFolderID = targetFolder
			}
			if set["target-path"] {
				if strings.TrimSpace(*targetPath) == "" {
					return usageError("--target-path is empty")
				}
				start.TargetPath = targetPath
			}
			if set["create-path"] {
				if !set["target-path"] {
					return usageError("--create-path requires --target-path")
				}
				start.CreatePath = createPath
			}
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		job, err := cl.StartBatchJob(ctx, project, start)
		if err != nil {
			return err
		}
		c.notice("track progress with aidf batch get %s", job.ID)
		return c.printBatchHandle(job)
	}
}

// printBatchHandle prints a start/cancel result: one "<jobId>\t<status>" line for humans, the raw server response with --json.
func (c *call) printBatchHandle(job *api.BatchJob) error {
	if c.g.json {
		return c.printRaw(job.Raw)
	}
	_, err := fmt.Fprintf(c.app.Stdout, "%s\t%s\n", job.ID, job.Status)
	return err
}

func bindBatchList(fs *flag.FlagSet) func(context.Context, *call) error {
	pf := bindPageFlags(fs)
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		if err := pf.check(); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		page, err := cl.ListBatchJobs(ctx, project, *pf.cursor, *pf.limit)
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor != nil {
			c.notice("more results; next page: aidf batch list --cursor %s", *page.NextCursor)
		}
		if c.g.json {
			return c.printRaw(page.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "ID\tKIND\tSTATUS\tPROCESSED\tTOTAL\tCREATED")
		for _, j := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\n", j.ID, j.Kind, j.Status, j.ProcessedCount, j.TotalCount, j.CreatedAt)
		}
		return tw.Flush()
	}
}

// batchSession validates the first argument as a job id and resolves the client and project.
func (c *call) batchSession(ctx context.Context) (*api.Client, string, string, error) {
	jobID, err := handleArg("jobId", c.args[0])
	if err != nil {
		return nil, "", "", err
	}
	cl, project, err := c.projectSession(ctx)
	return cl, project, jobID, err
}

// runBatchGet exits 0 regardless of job state; check STATUS to see whether it finished.
func runBatchGet(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, jobID, err := c.batchSession(ctx)
	if err != nil {
		return err
	}
	job, err := cl.GetBatchJob(ctx, project, jobID)
	if err != nil {
		return err
	}
	if job.Error != nil {
		c.notice("failure reason: %s %s", job.Error.Code, oneLine(job.Error.Message))
	}
	if job.InFlightCount != nil {
		c.notice("%d dispatched documents still queued or processing, settled %t", *job.InFlightCount, deref(job.Settled))
	}
	if c.g.json {
		return c.printRaw(job.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "ID\tKIND\tSTATUS\tPROCESSED\tTOTAL\tSENT\tFAILED\tSKIPPED")
	fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\n", job.ID, job.Kind, job.Status, job.ProcessedCount, job.TotalCount,
		job.OutcomeCounts.Sent, job.OutcomeCounts.Failed, job.OutcomeCounts.Skipped)
	return tw.Flush()
}

func runBatchResults(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, jobID, err := c.batchSession(ctx)
	if err != nil {
		return err
	}
	res, err := cl.ListBatchJobResults(ctx, project, jobID)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printRaw(res.Raw)
	}
	tw := c.table()
	fmt.Fprintln(tw, "NAME\tSIZE\tPART\tDOCUMENTS\tTYPE")
	for _, f := range res.Items {
		part := ""
		if f.PartNo != nil {
			part = strconv.Itoa(*f.PartNo)
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%d\t%s\n", f.Name, f.Size, part, f.DocumentCount, f.ContentType)
	}
	return tw.Flush()
}

func runBatchCancel(ctx context.Context, c *call) error {
	if err := c.wantArgs(1); err != nil {
		return err
	}
	cl, project, jobID, err := c.batchSession(ctx)
	if err != nil {
		return err
	}
	job, err := cl.CancelBatchJob(ctx, project, jobID)
	if err != nil {
		return err
	}
	if job.Status == "running" {
		c.notice("stopping after the current chunk; documents already dispatched will still be processed. Check with aidf batch get %s", job.ID)
	}
	return c.printBatchHandle(job)
}

// validResultName reports whether a result file name is safe as a single path segment. The server uses the same character set.
func validResultName(name string) bool {
	return resultNamePattern.MatchString(name) && name != "." && name != ".."
}

type savedResult struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
}

type batchDownloadResult struct {
	JobID string        `json:"job_id"`
	Files []savedResult `json:"files"`
}

func bindBatchDownload(fs *flag.FlagSet) func(context.Context, *call) error {
	dest := fs.String("dest", ".", "directory for result files; writes to <dest>/<jobId>/<name>")
	all := fs.Bool("all", false, "download all result files")
	return func(ctx context.Context, c *call) error {
		if len(c.args) == 0 {
			return usageError("jobId is required")
		}
		names := c.args[1:]
		if *all == (len(names) > 0) {
			return usageError("give either result file names or --all, not both")
		}
		for _, n := range names {
			if !validResultName(n) {
				return usageError("invalid result file name (letters, digits, ., _, -): %q", n)
			}
		}
		destDir, err := filepath.Abs(*dest)
		if err != nil {
			return usageError("invalid --dest path: %v", err)
		}
		jobID, err := handleArg("jobId", c.args[0])
		if err != nil {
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
		if *all {
			if names, err = c.batchResultNames(ctx, cl, project, jobID); err != nil {
				return err
			}
		}
		res := batchDownloadResult{JobID: jobID, Files: []savedResult{}}
		for _, name := range names {
			path := filepath.Join(destDir, jobID, name)
			n, err := saveBatchResult(ctx, cl, cfg, project, jobID, name, path)
			if err != nil {
				// Keep files already downloaded. Their paths are printed first so they need not be fetched again.
				if len(res.Files) > 0 {
					_ = c.printBatchDownload(res)
				}
				return err
			}
			res.Files = append(res.Files, savedResult{name, path, n})
		}
		return c.printBatchDownload(res)
	}
}

// batchResultNames returns the names --all downloads. Names unusable as paths are skipped with a notice.
func (c *call) batchResultNames(ctx context.Context, cl *api.Client, project, jobID string) ([]string, error) {
	res, err := cl.ListBatchJobResults(ctx, project, jobID)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range res.Items {
		if !validResultName(f.Name) {
			c.notice("skipped: name %q is not usable as a path", f.Name)
			continue
		}
		names = append(names, f.Name)
	}
	if len(names) == 0 {
		c.notice("no result files to download; the job may not have uploaded results yet (aidf batch get %s)", jobID)
	}
	return names, nil
}

// saveBatchResult applies an AIDF_ZIP_TIMEOUT transfer deadline to each file.
func saveBatchResult(ctx context.Context, cl *api.Client, cfg *config.Config, project, jobID, name, path string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, ops.ZipTimeout(cfg, 0))
	defer cancel()
	n, err := ops.WriteFileAtomic(path, func(w io.Writer) (int64, error) {
		return cl.DownloadBatchJobResultTo(ctx, project, jobID, name, w, cfg.MaxResultBytes)
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return 0, &Error{Code: outcomeTimeout, Exit: ExitTimeout,
			Message: fmt.Sprintf("transfer of result file %s exceeded the time limit (AIDF_ZIP_TIMEOUT)", name)}
	}
	return n, err
}

func (c *call) printBatchDownload(res batchDownloadResult) error {
	if c.g.json {
		return c.printJSON(res)
	}
	for _, f := range res.Files {
		fmt.Fprintln(c.app.Stdout, f.Path)
	}
	return nil
}
