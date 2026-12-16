// Package cli is the aidf command-line tool. Commands are registered in a single commands table and parsed with the standard flag package.
// stdout carries data only; stderr carries notices and errors only.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/credentials"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
)

// SchemaVersion is the version of the --json output shape. Bump it only on breaking shape changes.
const SchemaVersion = 1

// App is the execution environment. main supplies the real stdio; tests supply buffers.
type App struct {
	Version         string
	Stdin           io.Reader
	Stdout          io.Writer
	Stderr          io.Writer
	ConfigDir       string // <UserConfigDir>/aidf. If empty, commands that need config or credentials fail
	AutoUpdateCheck bool
	StdinIsTerminal bool
	ReadSecret      func() (string, error) // reads one line from the terminal without echo

	// tuneConfig lets tests shrink values such as the poll interval, which env vars can only set in whole seconds.
	tuneConfig func(*config.Config)
}

// command is one row of the command table. A two-word name is a grouped command (e.g. "config set").
// bind registers command-specific flags on fs and returns the function to run after parsing.
type command struct {
	name    string
	args    string
	summary string
	bind    func(fs *flag.FlagSet) func(ctx context.Context, c *call) error
}

func noFlags(run func(ctx context.Context, c *call) error) func(*flag.FlagSet) func(context.Context, *call) error {
	return func(*flag.FlagSet) func(context.Context, *call) error { return run }
}

var commands = []command{
	{"login", "", "Verify and save an API key (stdin if piped, otherwise prompt)", noFlags(runLogin)},
	{"logout", "", "Remove the saved API key", noFlags(runLogout)},
	{"projects", "", "List the projects the API key's user owns", noFlags(runProjects)},
	{"parse", "<file|dir|glob|-…>", "Upload, run, wait and fetch results in one step. Already-uploaded files are not re-uploaded", bindParse},
	{"submit", "<file|dir|glob|-…>", "Upload and start a run only. Prints document_uuid", bindSubmit},
	{"wait", "<uuid…>", "Wait until finished (does not download results). Exit code reports the outcome", bindWait},
	{"status", "<uuid>", "Show the current status once", noFlags(runStatus)},
	{"result", "<uuid>", "Fetch results into --dest (nested ZIPs flattened)", bindResult},
	{"upload", "<file>", "Upload only (no run)", noFlags(runUpload)},
	{"download", "<uuid> | (--originals|--results) [--document N,…] [--folder N,…]", "Save the result ZIP without extracting. With --originals/--results, bundle documents and folders into one ZIP", bindDownload},
	{"flow presets", "", "List presets you can create a flow from", noFlags(runFlowPresets)},
	{"flow use", "<preset>", "Create a flow from a preset and make it active, only if the project has no active flow (otherwise print the active flow). --activate always creates and activates", bindFlowUse},
	{"flow list", "", "List the project's flows (* marks the active one)", noFlags(runFlowList)},
	{"flow active", "", "Show the project's active flow", noFlags(runFlowActive)},
	{"flow activate", "<flowId>", "Change the active flow. Applies to newly arriving documents", noFlags(runFlowActivate)},
	{"flow describe", "[<flowId>]", "Show a flow spec as YAML (defaults to the active flow)", noFlags(runFlowDescribe)},
	{"flow apply", "<specfile|->", "Change a flow from a spec file (--dry-run validates only)", bindFlowApply},
	{"flow create", "--spec <specfile|->", "Create a new flow from a spec file (--spec). The active flow is unchanged", bindFlowCreate},
	{"flow stages", "", "Catalog of stages usable in specs", noFlags(runFlowStages)},
	{"flow traces", "<flowId>", "List a flow's execution traces", bindFlowTraces},
	{"flow trace", "<flowId> <traceId>", "Per-stage details of one execution (--nodes for per-stage results)", bindFlowTrace},
	{"flow test", "<flowId|--active> (<file> | --document <uuid>)", "Test-run a flow on one file or an existing document and wait. The test document stays in the project's \"테스트\" folder; no webhooks", bindFlowTest},
	{"flow test-status", "<flowId> <runId>", "Test run status (--wait to wait until finished)", bindFlowTestStatus},
	{"flow test-stop", "<flowId> <runId>", "Stop a test run", noFlags(runFlowTestStop)},
	{"flow outputs", "<flowId> <runId>", "List a run's raw per-stage outputs (name, size, status, expiry)", noFlags(runFlowOutputs)},
	{"flow output", "<flowId> <runId> (<nodeId> <outputName> | --all)", "Download raw outputs into --dest (--all for everything available)", bindFlowOutput},
	{"category list", "", "List project categories (the keys used by a classify stage's category_key)", bindCategoryList},
	{"category create", "--name <name>", "Create a category and print its key. Does nothing if the name exists (exit code 6)", bindCategoryCreate},
	{"category update", "<key>", "Change a category's name or description (key unchanged)", bindCategoryUpdate},
	{"category delete", "<key>", "Delete a category. Refused while documents or roles use it", noFlags(runCategoryDelete)},
	{"documents", "", "List project documents (filter by folder, status or name; paged)", bindDocuments},
	{"doc move", "<projectDocumentId>", "Move one document to another folder (root if --folder is omitted)", bindDocMove},
	{"doc category", "<projectDocumentId> (<categoryKey> | --clear)", "Set or clear one document's category", bindDocCategory},
	{"folder list", "", "List folders (root level by default, --all for all)", bindFolderList},
	{"folder create", "<name>", "Create one folder and print its id. Creates a new one even if the name exists", bindFolderCreate},
	{"folder create-path", "<path…>", "Create a path such as /a/b/c in one step and print the id of each segment", bindFolderCreatePath},
	{"folder move", "<folderId>", "Move a folder under another parent (root if --parent is omitted)", bindFolderMove},
	{"folder delete", "<folderId> [--recursive [--confirm-subfolders N --confirm-documents M]]", "Deletes an empty folder. --recursive reports what it holds; with the confirmed counts, deletes its subfolders and documents too, like the web", bindFolderDelete},
	{"jobs stop-all", "--yes", "Stop all queued and in-progress documents in the project and turn off auto-run", bindJobsStopAll},
	{"jobs resume-all", "--yes", "Run all unprocessed documents in the project and turn on auto-run (later uploads run automatically)", bindJobsResumeAll},
	{"runs", "", "Documents currently running or queued", bindRuns},
	{"doc external-ids", "<projectDocumentId>", "Replace a document's external IDs wholesale (missing keys are removed)", bindDocExternalIDs},
	{"selection create", "", "Create a selection (a snapshot of matching documents). Prints the selection id", bindSelectionCreate},
	{"selection combine", "<difference|intersection> <leftId> <rightId>", "Create a new selection from the difference or intersection of two selections", bindSelectionCombine},
	{"selection list", "", "List selections (newest first)", bindSelectionList},
	{"selection get", "<selectionId>", "Selection status, count and per-status counts", noFlags(runSelectionGet)},
	{"selection items", "<selectionId>", "List a selection's documents", bindSelectionItems},
	{"selection recompute", "<selectionId>", "Recount items whose status changed or that disappeared since the snapshot", noFlags(runSelectionRecompute)},
	{"batch start", "<rerun|bundle|move|report>", "Start a batch job (rerun, bundle, move, report) on a selection. Prints the job id", bindBatchStart},
	{"batch list", "", "List batch jobs (newest first)", bindBatchList},
	{"batch get", "<jobId>", "Batch job status and per-outcome counts", noFlags(runBatchGet)},
	{"batch results", "<jobId>", "List a batch job's result files", noFlags(runBatchResults)},
	{"batch download", "<jobId> (<name…> | --all)", "Download result files to <dest>/<jobId>/<name>", bindBatchDownload},
	{"batch cancel", "<jobId>", "Cancel a batch job. A running job stops after the current chunk", noFlags(runBatchCancel)},
	{"analyzer analyze", "<documentUuid>", "Analyze an uploaded document and save the result ZIP to <dest>/<uuid>.analysis.zip (uses credits)", bindAnalyzerAnalyze},
	{"analyzer enable-review", "<documentUuid>", "Turn on review for a document (approval step, AI confidence options)", bindAnalyzerEnableReview},
	{"analyzer status", "", "Analysis engine status", noFlags(runAnalyzerStatus)},
	{"ontology create", "<file|->", "Register an ontology definition JSON as a draft. Items must be promoted before extraction uses them", bindOntologyCreate},
	{"ontology list", "", "List the project's ontology drafts", noFlags(runOntologyList)},
	{"ontology get", "<uuid>", "Per-item decisions of a draft (--json includes the full definition)", noFlags(runOntologyGet)},
	{"ontology confirmed", "", "The project's confirmed ontology (applies to later extractions)", noFlags(runOntologyConfirmed)},
	{"ontology approve", "<uuid> <itemId…>", "Promote draft items to the confirmed ontology", noFlags(runOntologyApprove)},
	{"ontology reject", "<uuid> <itemId…>", "Reject draft items", noFlags(runOntologyReject)},
	{"doc summary", "", "Project document summary (total and completed counts, recent uploads and results)", bindDocSummary},
	{"doc detail", "<documentUuid>", "One document's status, last run, failed stage and folder path", bindDocDetail},
	{"doc trace", "<projectDocumentId>", "Per-stage trace of a document's last run", bindDocTrace},
	{"doc rename", "<documentId> <name>", "Rename a document", bindDocRename},
	{"doc delete", "<projectDocumentId> --yes", "Remove a document from the project (the original file is kept)", bindDocDelete},
	{"doc pages-download", "<projectDocumentId>", "Download the latest per-page versions (with review edits) as a ZIP into <dest>", bindDocPagesDownload},
	{"doc upload-limits", "", "Maximum uploadable file size", bindDocUploadLimits},
	{"jobs pause", "<documentUuid> --yes", "Pause one document's run (an already finished document also becomes STOPPED)", bindJobsPause},
	{"jobs get", "<jobId>", "Status of one worker job (upload/analysis). Other aidf commands do not print this jobId", bindJobsGet},
	{"jobs status", "", "Project workflow run status", bindJobsStatus},
	{"folder tree", "", "Folder tree with per-folder document counts", bindFolderTree},
	{"folder rename", "<folderId> <name>", "Rename a folder", bindFolderRename},
	{"folder access", "", "Visibility settings for all folders (requires member.manage)", bindFolderAccess},
	{"folder inherited-visibility", "<folderId>", "The parent visibility a folder falls back to if its own is cleared", bindFolderInheritedVisibility},
	{"folder visibility", "<folderId> --scope <all|owner|member> --yes", "Change folder visibility (requires member.manage; members set on subfolders may be cleaned up)", bindFolderVisibility},
	{"review tasks", "", "Pages assigned to you for review or returned to you", bindReviewTasks},
	{"review pages", "<projectDocumentId>", "Per-page review status of a document", bindReviewPages},
	{"review stats", "<projectDocumentId>", "Page counts per review status for a document", bindReviewStats},
	{"review page", "<projectDocumentId> <pageNum>", "One page (XML and lockVersion)", bindReviewPage},
	{"review confidence", "<projectDocumentId> [<pageNum>]", "AI confidence judgments (with a page, the flagged blocks)", bindReviewConfidence},
	{"review rejudge", "<projectDocumentId> --yes", "Re-run AI confidence judgment on pages without one", bindReviewRejudge},
	{"review history", "<projectDocumentId> <pageNum>", "A page's submit and reject history", bindReviewHistory},
	{"review draft", "<projectDocumentId> <pageNum> --xml <file|->", "Save a page's edits as a draft", bindReviewDraft},
	{"review submit", "<projectDocumentId> <pageNum…>", "Submit pages for review (several in bulk, requires --yes)", bindReviewSubmit},
	{"review approve", "<projectDocumentId> <pageNum…>", "Approve pages (several in bulk, requires --yes)", bindReviewApprove},
	{"review reject", "<projectDocumentId> <pageNum…> --comment <reason>", "Reject pages (several in bulk, requires --yes)", bindReviewReject},
	{"review summary", "", "Project review progress (assigned pages, completion rate)", bindReviewSummary},
	{"review folders", "", "List folders under review", bindReviewFolders},
	{"review files", "", "List documents under review", bindReviewFiles},
	{"review assignees", "<projectDocumentId>", "Members who can be assigned to a document", bindReviewAssignees},
	{"review settings", "<projectDocumentId> --approval <true|false>", "Turn a document's approval step on or off (admin)", bindReviewSettings},
	{"assign list", "<projectDocumentId>", "Per-page reviewer and approver assignments of a document", bindAssignList},
	{"assign set", "<projectDocumentId> <pageNum…> --reviewer <id> --approver <id>", "Assign a reviewer and approver to unassigned pages (admin)", bindAssignSet},
	{"assign update", "<projectDocumentId> <pageNum…> --reviewer <id> --approver <id>", "Change the assigned reviewer and approver (admin)", bindAssignUpdate},
	{"assign replace", "<projectDocumentId> <pageNum…> --reviewer <id> --approver <id> --yes", "Overwrite page assignments (creates them if missing; admin)", bindAssignReplace},
	{"assign apply", "<projectDocumentId> <file|->", "Overwrite page assignments from a file (creates them if missing; admin; requires --yes)", bindAssignApply},
	{"ingestion sources", "", "List ingestion sources", bindIngestionSources},
	{"ingestion create", "--type <type> --name <name> --credentials <file|->", "Create an ingestion source (admin)", bindIngestionCreate},
	{"ingestion update", "<sourceId>", "Change an ingestion source's name, credentials or settings (admin)", bindIngestionUpdate},
	{"ingestion delete", "<sourceId> --yes", "Delete an ingestion source (admin)", bindIngestionDelete},
	{"ingestion browse", "<sourceId>", "Browse an ingestion source's items", bindIngestionBrowse},
	{"ingestion schedule", "<sourceId>", "Configure scheduled ingestion for a source (admin)", bindIngestionSchedule},
	{"ingestion run-now", "<sourceId> --yes", "Ingest from a source now (admin)", bindIngestionRunNow},
	{"ingestion collect", "<sourceId> --items <file|-> --yes", "Ingest only the chosen items (admin)", bindIngestionCollect},
	{"ingestion jobs", "", "Ingestion job history", bindIngestionJobs},
	{"ingestion job", "<jobId>", "One ingestion job", bindIngestionJob},
	{"ingestion items", "<jobId>", "Documents uploaded by an ingestion job", bindIngestionItems},
	{"project get", "", "Project information", bindProjectGet},
	{"project create", "--name <name>", "Create a project", bindProjectCreate},
	{"project update", "", "Change the project's name, description or options (admin)", bindProjectUpdate},
	{"project default-status", "", "Whether a default project exists", bindProjectDefaultStatus},
	{"project create-default", "--name <name>", "Create the default project (refuses if one already exists)", bindProjectCreateDefault},
	{"project members", "", "List project members", bindProjectMembers},
	{"project member-sources", "", "Ingestion source count per member (requires member.manage)", bindProjectMemberSources},
	{"project roles", "", "List project roles", bindProjectRoles},
	{"project permissions", "", "Permissions that can be granted to roles (requires role.manage)", bindProjectPermissions},
	{"project access", "", "The API key user's permissions in this project", bindProjectAccess},
	{"project invitations", "", "Invitations you have sent", bindProjectInvitations},
	{"project accept-invite", "<token|->", "Accept an invitation and join the project", bindProjectAcceptInvite},
	{"whoami", "", "API key user information", bindWhoami},
	{"credits balance", "", "Credit balance", bindCreditsBalance},
	{"credits history", "", "Credit grant and usage history", bindCreditsHistory},
	{"credits caps", "", "Credit caps", bindCreditsCaps},
	{"kg runs", "", "List knowledge-graph extraction runs", bindKGRuns},
	{"kg run", "<runId>", "Details of one knowledge-graph extraction run", bindKGRun},
	{"webhook deliveries", "", "Webhook delivery history (admin)", bindWebhookDeliveries},
	{"webhook delivery", "<deliveryUuid>", "Details of one webhook delivery (admin)", bindWebhookDelivery},
	{"mcp", "", "Run the MCP server over stdio (launched by Claude Code, Claude Desktop, Codex)", noFlags(runMCP)},
	{"config list", "", "Show config file values", noFlags(runConfigList)},
	{"config get", "<key>", "Show one config value (key: base_url, project)", noFlags(runConfigGet)},
	{"config set", "<key> <value>", "Save a config value (empty value removes it)", noFlags(runConfigSet)},
	{"update", "[--check|--with-plugin]", "Check for a release or update the CLI and the aidf skill (--with-plugin: the Codex plugin too)", bindUpdate},
	{"skill install", "[--claude] [--codex] [--dir <folder>]", "Install the aidf agent skill for Claude Code and Codex", bindSkillInstall},
	{"version", "", "Print the version", noFlags(runVersion)},
}

// globals are common flags allowed anywhere (before or after the command).
type globals struct {
	json    bool
	quiet   bool
	baseURL string
	project string
}

// register re-registers flags with the current values as defaults, so values already parsed before the command are not reset.
func (g *globals) register(fs *flag.FlagSet) {
	fs.BoolVar(&g.json, "json", g.json, "Print results and errors as JSON")
	fs.BoolVar(&g.quiet, "quiet", g.quiet, "Suppress stderr notices (errors are still printed)")
	fs.StringVar(&g.baseURL, "base-url", g.baseURL, "AIDF URL (overrides config and env)")
	fs.StringVar(&g.project, "project", g.project, "Project id (overrides config and env)")
}

// Run executes args (without the program name) and returns the exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	g := &globals{}
	root := newFlagSet("aidf")
	g.register(root)
	if err := root.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printHelp(a.Stdout)
			return ExitOK
		}
		return a.fail(g, usageError("%v", err))
	}
	rest := root.Args()
	if len(rest) == 0 {
		a.printHelp(a.Stderr)
		return ExitUsage
	}
	if rest[0] == "help" {
		a.printHelp(a.Stdout)
		return ExitOK
	}
	cmd, rest, err := lookup(rest)
	if err != nil {
		return a.fail(g, err)
	}

	fs := newFlagSet("aidf " + cmd.name)
	g.register(fs)
	run := cmd.bind(fs)
	positional, err := parseInterspersed(fs, rest)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(a.Stdout, "Usage: aidf %s %s\n  %s\n\n", cmd.name, cmd.args, cmd.summary)
			fs.SetOutput(a.Stdout)
			fs.PrintDefaults()
			return ExitOK
		}
		return a.fail(g, usageError("%v", err))
	}
	c := &call{app: a, g: g, args: positional}
	if err := run(ctx, c); err != nil {
		return a.fail(g, err)
	}
	if cmd.name != "update" && cmd.name != "mcp" && cmd.name != "version" {
		c.checkUpdate(ctx)
	}
	return ExitOK
}

// parseInterspersed also parses flags that follow positional args (aidf config get project --json).
// The standard flag package stops at the first positional arg, so positional args are peeled off one at a time and parsing resumes. Everything after "--" is positional.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		consumed := len(args) - fs.NArg()
		terminated := consumed > 0 && args[consumed-1] == "--"
		args = fs.Args()
		if terminated {
			return append(positional, args...), nil
		}
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// lookup tries two-word commands first, then one-word commands.
func lookup(args []string) (*command, []string, error) {
	if len(args) >= 2 {
		if c := find(args[0] + " " + args[1]); c != nil {
			return c, args[2:], nil
		}
	}
	if c := find(args[0]); c != nil {
		return c, args[1:], nil
	}
	if subs := subcommands(args[0]); len(subs) > 0 {
		return nil, nil, usageError("%s needs a subcommand: %s", args[0], strings.Join(subs, ", "))
	}
	return nil, nil, usageError("unknown command: %s (see aidf help)", args[0])
}

func find(name string) *command {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func subcommands(group string) []string {
	var subs []string
	for _, c := range commands {
		if g, sub, ok := strings.Cut(c.name, " "); ok && g == group {
			subs = append(subs, sub)
		}
	}
	return subs
}

func (a *App) printHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: aidf [global flags] <command> [flags] [args]")
	fmt.Fprintln(w, "\nCommands:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		fmt.Fprintf(tw, "  %s %s\t%s\n", c.name, c.args, c.summary)
	}
	_ = tw.Flush()
	fmt.Fprintln(w, "\nGlobal flags (anywhere: before or after the command, between args):")
	fs := newFlagSet("aidf")
	(&globals{}).register(fs)
	fs.SetOutput(w)
	fs.PrintDefaults()
	fmt.Fprintln(w, "\nExit codes: 0 success, 1 general error, 2 usage error, 3 auth, 4 awaiting review, 5 timeout, 6 conflict, 7 server unreachable")
}

func (a *App) fail(g *globals, err error) int {
	e := classify(err)
	if g.json {
		_ = json.NewEncoder(a.Stderr).Encode(map[string]*Error{"error": e})
	} else {
		fmt.Fprintf(a.Stderr, "aidf: %s\n", e.Message)
		e.Details.write(a.Stderr)
	}
	return e.Exit
}

// call is the execution context of one command invocation.
type call struct {
	app  *App
	g    *globals
	args []string
	out  sync.Mutex // keeps batch goroutines from interleaving output lines
}

func (c *call) path(name string) (string, error) {
	if c.app.ConfigDir == "" {
		return "", errors.New("cannot find the config directory (check HOME or XDG_CONFIG_HOME)")
	}
	return filepath.Join(c.app.ConfigDir, name), nil
}

func (c *call) settingsPath() (string, error) { return c.path("config.json") }

func (c *call) credentials() (credentials.Store, error) {
	p, err := c.path("credentials")
	return credentials.Store{FilePath: p}, err
}

// config merges settings in order: flag > env > config file > default.
func (c *call) config() (*config.Config, error) {
	var file config.Settings
	if p, err := c.settingsPath(); err == nil {
		if file, err = config.LoadSettings(p); err != nil {
			return nil, err
		}
	}
	cfg := config.LoadCLI(file, config.Settings{BaseURL: c.g.baseURL, Project: c.g.project})
	if c.app.tuneConfig != nil {
		c.app.tuneConfig(cfg)
	}
	return cfg, nil
}

func (c *call) newClient(cfg *config.Config, key string) *api.Client {
	cl := api.New(cfg.BaseURL, key, cfg.HTTPTimeout, cfg.InsecureSkipVerify)
	cl.SetUserAgent(useragent.String(c.app.Version, useragent.CLI))
	cl.SetBaseURLSource(cfg.BaseURLSource)
	return cl
}

// client is a client built from the saved key. Exit code 3 if there is no key.
func (c *call) client() (*api.Client, error) {
	cl, _, err := c.session()
	return cl, err
}

// session returns the client together with the config it was built from.
func (c *call) session() (*api.Client, *config.Config, error) {
	cfg, err := c.config()
	if err != nil {
		return nil, nil, err
	}
	store, err := c.credentials()
	if err != nil {
		return nil, nil, err
	}
	key, _, err := store.Lookup()
	if err != nil {
		return nil, nil, err
	}
	if key == "" {
		return nil, nil, authError("no API key. Save one with aidf login or set AIDF_API_KEY")
	}
	return c.newClient(cfg, key), cfg, nil
}

// stateDir is the location of the submission state DB. AIDF_STATE_DIR overrides it.
func (c *call) stateDir() (string, error) {
	if d := config.Env("STATE_DIR"); d != "" {
		return d, nil
	}
	return c.path("state")
}

func (c *call) notice(format string, args ...any) {
	if !c.g.quiet {
		fmt.Fprintf(c.app.Stderr, format+"\n", args...)
	}
}

func (c *call) printJSON(v any) error {
	return json.NewEncoder(c.app.Stdout).Encode(v)
}

func (c *call) wantArgs(n int) error {
	if len(c.args) != n {
		return usageError("wrong number of arguments (want %d, got %d)", n, len(c.args))
	}
	return nil
}

// maxInputBytes caps JSON read from a file or stdin, as with --from and ontology create.
const maxInputBytes = 8 << 20

// readInput reads the contents of path; "-" means stdin. Usage error if it cannot be opened or exceeds the cap.
func (c *call) readInput(path, what string) ([]byte, error) {
	var r io.Reader = c.app.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, usageError("cannot open %s file: %v", what, err)
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, maxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", what, err)
	}
	if len(b) > maxInputBytes {
		return nil, usageError("%s is too large (%d-byte limit)", what, maxInputBytes)
	}
	return b, nil
}
