package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

var docPageTypes = []string{"all", "xml", "json", "md"}

func bindDocSummary(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		s, err := cl.GetDocumentSummary(ctx, project)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(s.Raw)
		}
		fmt.Fprintf(c.app.Stdout, "%d total, %d completed on the current version\n", s.Total, s.CompletedCurrent)
		for _, sec := range []struct {
			title string
			items []api.DocumentSummaryItem
		}{{"Recent uploads", s.RecentUploads}, {"Recent results", s.RecentResults}} {
			fmt.Fprintf(c.app.Stdout, "\n%s\n", sec.title)
			tw := c.table()
			fmt.Fprintln(tw, "PROJECT_DOCUMENT_ID\tDOCUMENT_ID\tUUID\tFLOW_STATUS\tNAME")
			for _, d := range sec.items {
				fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\n", d.ID, d.DocumentID, d.DocumentUUID, orDash(d.FlowStatus), d.DocumentName)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
		}
		return nil
	}
}

func bindDocDetail(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		uuid, err := handleArg("documentUuid", c.args[0])
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		d, err := cl.GetDocumentDetail(ctx, project, uuid)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(d.Raw)
		}
		folders := make([]string, len(d.FolderPath))
		for i, f := range d.FolderPath {
			folders[i] = f.Name
		}
		pages := ""
		if d.PageCount != nil {
			pages = fmt.Sprint(*d.PageCount)
		}
		rows := [][2]string{
			{"PROJECT_DOCUMENT_ID", fmt.Sprint(d.ProjectDocumentID)},
			{"DOCUMENT_UUID", d.DocumentUUID},
			{"NAME", d.Name},
			{"DOCUMENT_TYPE", d.DocumentType},
			{"PAGE_COUNT", pages},
			{"STATUS", d.Status},
			{"FLOW_STATUS", deref(d.FlowStatus)},
			{"UPLOADED_AT", d.UploadedAt},
			{"ADDED_AT", d.AddedAt},
			{"LAST_RUN_AT", deref(d.LastRunAt)},
			{"FLOW_ID", deref(d.LangflowFlowID)},
			{"RUN_ID", deref(d.LangflowRunID)},
			{"FLOW_VERSION_ID", deref(d.FlowVersionID)},
			{"FAILURE_STAGE", deref(d.FailureStage)},
			{"FAILURE_CODE", deref(d.FailureCode)},
			{"FAILURE_SUMMARY", deref(d.FailureSummary)},
			{"FLOW_ERROR", oneLine(deref(d.FlowErrorMessage))},
			{"FOLDER_PATH", "/" + strings.Join(folders, "/")},
		}
		keys := make([]string, 0, len(d.ExternalIDs))
		for k := range d.ExternalIDs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rows = append(rows, [2]string{"EXTERNAL_ID." + k, d.ExternalIDs[k]})
		}
		tw := c.table()
		fmt.Fprintln(tw, "KEY\tVALUE")
		for _, r := range rows {
			fmt.Fprintf(tw, "%s\t%s\n", r[0], docDash(r[1]))
		}
		return tw.Flush()
	}
}

// bindDocTrace prints the trace of the document's last run by stage. The server looks it up by the document's langflowRunId, so a never-run document gets 404.
func bindDocTrace(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		tr, err := cl.GetDocumentTrace(ctx, project, id)
		if err != nil {
			return err
		}
		version := ""
		if tr.FlowVersionNumber != nil {
			version = fmt.Sprintf(", flow version %d", *tr.FlowVersionNumber)
		}
		c.notice("last run %s: %s%s", tr.ID, tr.Status, version)
		if c.g.json {
			return c.printRaw(tr.Raw)
		}
		tw := c.table()
		fmt.Fprintln(tw, "NAME\tTYPE\tSTATUS\tLATENCY_MS\tERROR")
		var walk func(spans []api.TraceSpan, depth int)
		walk = func(spans []api.TraceSpan, depth int) {
			for _, s := range spans {
				latency := ""
				if s.LatencyMs != nil {
					latency = fmt.Sprint(*s.LatencyMs)
				}
				fmt.Fprintf(tw, "%s%s\t%s\t%s\t%s\t%s\n", strings.Repeat("  ", depth), traceName(s.Name), s.Type, s.Status, latency, oneLine(deref(s.Error)))
				walk(s.Children, depth+1)
			}
		}
		walk(tr.Spans, 0)
		return tw.Flush()
	}
}

func bindDocRename(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(2); err != nil {
			return err
		}
		id, err := positiveIDArg("documentId", c.args[0])
		if err != nil {
			return err
		}
		name := strings.TrimSpace(c.args[1])
		if name == "" {
			return usageError("document name is empty")
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		res, err := cl.RenameDocument(ctx, id, name)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(res.Raw)
		}
		_, err = fmt.Fprintf(c.app.Stdout, "%d\t%s\n", res.ID, res.Name)
		return err
	}
}

// bindDocDelete removes a document from the project. The argument is project_documents.id (the server path parameter is named documentId but is looked up that way).
func bindDocDelete(fs *flag.FlagSet) func(context.Context, *call) error {
	yes := confirmFlag(fs, "confirm removing the document from the project")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		if err := needYes(*yes, "doc delete removes the document from the project. It disappears from lists, runs, review, and downloads, and cannot be restored with the CLI. The argument is projectDocumentId (the ID column of aidf documents)."); err != nil {
			return err
		}
		cl, project, err := c.projectSession(ctx)
		if err != nil {
			return err
		}
		raw, err := cl.RemoveProjectDocument(ctx, project, id)
		if err != nil {
			return err
		}
		c.notice("removed document %d from the project. The original document and files remain on the server, but this cannot be undone with the CLI. Running workflow executions are not stopped; pause them first with aidf jobs pause if needed", id)
		if c.g.json {
			return c.printRaw(raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, id)
		return err
	}
}

// bindDocPagesDownload downloads a ZIP of each page's latest version (review edits applied, rejected excluded). It is not the original file.
func bindDocPagesDownload(fs *flag.FlagSet) func(context.Context, *call) error {
	typ := fs.String("type", "all", "format to download: all, xml, json, md")
	dest := fs.String("dest", ".", "directory for the ZIP; writes to <dest>/<projectDocumentId>.pages.zip")
	timeout := fs.Int("timeout", 0, "max seconds to wait for the transfer (default AIDF_ZIP_TIMEOUT)")
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(1); err != nil {
			return err
		}
		id, err := positiveIDArg("projectDocumentId", c.args[0])
		if err != nil {
			return err
		}
		if !slices.Contains(docPageTypes, *typ) {
			return usageError("--type must be one of %s: %q", strings.Join(docPageTypes, ", "), *typ)
		}
		if *timeout < 0 {
			return usageError("--timeout must be non-negative: %d", *timeout)
		}
		destDir, err := filepath.Abs(*dest)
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
		limit := ops.ZipTimeout(cfg, *timeout)
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		path := filepath.Join(destDir, fmt.Sprintf("%d.pages.zip", id))
		n, err := ops.WriteFileAtomic(path, func(w io.Writer) (int64, error) {
			return cl.DownloadDocumentPagesTo(ctx, project, id, *typ, w, cfg.MaxResultBytes)
		})
		if errors.Is(err, api.ErrNoPages) {
			return &Error{Code: "api_error", Message: err.Error(), Exit: ExitError}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("ZIP transfer did not finish within the time limit (%s); increase --timeout or AIDF_ZIP_TIMEOUT: %w", limit, context.DeadlineExceeded)
		}
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printJSON(struct {
				ProjectDocumentID int64  `json:"project_document_id"`
				Type              string `json:"type"`
				Path              string `json:"path"`
				SizeBytes         int64  `json:"size_bytes"`
			}{id, *typ, path, n})
		}
		_, err = fmt.Fprintln(c.app.Stdout, path)
		return err
	}
}

func bindDocUploadLimits(*flag.FlagSet) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		if err := c.wantArgs(0); err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		l, err := cl.GetUploadLimits(ctx)
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printRaw(l.Raw)
		}
		_, err = fmt.Fprintln(c.app.Stdout, l.MaxFileSize)
		return err
	}
}

// docDash shows empty values as - in tables.
func docDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
