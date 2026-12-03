package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

var (
	analyzerFormats = []string{"json", "md", "xml"}
	analyzerParsers = []string{"da", "docling", "mineru"}
)

type analyzeResult struct {
	DocumentUUID string `json:"document_uuid"`
	Path         string `json:"path"`
	SizeBytes    int64  `json:"size_bytes"`
}

// bindAnalyzerAnalyze analyzes an uploaded document and saves the result ZIP. It spends credits, so failures are not retried.
// The project is sent only when set via --project, the environment, or config; otherwise the server finds the document's project.
func bindAnalyzerAnalyze(fs *flag.FlagSet) func(context.Context, *call) error {
	formats := &choiceList{allowed: analyzerFormats, fold: strings.ToLower}
	fs.Var(formats, "format", "result format: json, md, xml (repeat or comma-separate; default json)")
	parser := fs.String("parser", "", "parser: da, docling, mineru (default da)")
	dest := fs.String("dest", ".", "directory for the result ZIP; writes to <dest>/<uuid>.analysis.zip")
	timeout := fs.Int("timeout", 0, "max seconds to wait for analysis and transfer (default AIDF_ZIP_TIMEOUT)")
	return func(ctx context.Context, c *call) error {
		uuid, err := c.uuidArg()
		if err != nil {
			return err
		}
		if *parser != "" && !slices.Contains(analyzerParsers, *parser) {
			return usageError("--parser must be one of %s: %q", strings.Join(analyzerParsers, ", "), *parser)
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
		project := cfg.DefaultProjectID
		if project != "" {
			if err := ops.ValidateID("project", project); err != nil {
				return usageError("%v", err)
			}
		}
		ctx, cancel := context.WithTimeout(ctx, ops.ZipTimeout(cfg, *timeout))
		defer cancel()
		path := filepath.Join(destDir, uuid+".analysis.zip")
		n, err := ops.WriteFileAtomic(path, func(w io.Writer) (int64, error) {
			return cl.AnalyzeByUUIDTo(ctx, uuid, project, formats.values, *parser, w, cfg.MaxResultBytes)
		})
		if errors.Is(err, context.DeadlineExceeded) {
			return &Error{Code: outcomeTimeout, Exit: ExitTimeout,
				Message: "analysis did not finish within the time limit (--timeout, default AIDF_ZIP_TIMEOUT); running again may spend credits again"}
		}
		if err != nil {
			return err
		}
		if c.g.json {
			return c.printJSON(analyzeResult{uuid, path, n})
		}
		_, err = fmt.Fprintln(c.app.Stdout, path)
		return err
	}
}

// optionalBool is a true|false flag sent only when given. Standard bool flags cannot take "--approval false".
type optionalBool struct{ v *bool }

func (o *optionalBool) String() string {
	if o.v == nil {
		return ""
	}
	return strconv.FormatBool(*o.v)
}

func (o *optionalBool) Set(s string) error {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return fmt.Errorf("must be true or false: %q", s)
	}
	o.v = &b
	return nil
}

func bindAnalyzerEnableReview(fs *flag.FlagSet) func(context.Context, *call) error {
	var approval, aiConfidence optionalBool
	fs.Var(&approval, "approval", "enable the approval step: true|false (unchanged if omitted)")
	fs.Var(&aiConfidence, "ai-confidence", "enable AI confidence scoring: true|false (unchanged if omitted)")
	return func(ctx context.Context, c *call) error {
		uuid, err := c.uuidArg()
		if err != nil {
			return err
		}
		cl, err := c.client()
		if err != nil {
			return err
		}
		if err := cl.EnableReview(ctx, uuid, approval.v, aiConfidence.v); err != nil {
			return err
		}
		c.notice("enabled review for document %s", uuid)
		if c.g.json {
			return c.printJSON(struct {
				DocumentUUID string `json:"document_uuid"`
			}{uuid})
		}
		_, err = fmt.Fprintln(c.app.Stdout, uuid)
		return err
	}
}

func runAnalyzerStatus(ctx context.Context, c *call) error {
	if err := c.wantArgs(0); err != nil {
		return err
	}
	cl, err := c.client()
	if err != nil {
		return err
	}
	raw, err := cl.AnalyzerStatus(ctx)
	if err != nil {
		return err
	}
	if c.g.json {
		return c.printRaw(raw)
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return fmt.Errorf("server response is not JSON: %w", err)
	}
	buf.WriteByte('\n')
	_, err = c.app.Stdout.Write(buf.Bytes())
	return err
}
