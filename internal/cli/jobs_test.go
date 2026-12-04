package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// docSpec is the behavior the fake AIDF shows per uploaded file name.
type docSpec struct {
	statuses  []string // values /status returns in turn (last one repeats). Empty means succeeded
	export    []byte   // /export body. nil means nestedExport
	blocked   string   // blockedReason of run-selected
	zeroSent  bool     // run-selected returns sentCount 0
	statusErr int      // if non-zero, /status fails with this status code
}

type docState struct {
	spec *docSpec
	idx  int
}

// jobFake is an AIDF stub that knows upload, run, status and export. Each document's behavior is chosen by its uploaded file name.
type jobFake struct {
	*httptest.Server
	t       *testing.T
	mu      sync.Mutex
	specs   map[string]*docSpec
	docs    map[string]*docState // uuid → state
	byID    map[int64]string     // documentId → uuid
	uploads int
	runs    int
	exports int
}

func newJobFake(t *testing.T, specs map[string]*docSpec) *jobFake {
	t.Helper()
	f := &jobFake{t: t, specs: specs, docs: map[string]*docState{}, byID: map[int64]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *jobFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer good-key" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/api/v1/projects/summary":
		_, _ = w.Write([]byte(`[{"publicId":"P1","name":"하나뿐"}]`))
	case strings.HasSuffix(p, "/documents/upload"):
		_, hdr, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.uploads++
		id := int64(f.uploads)
		uuid := fmt.Sprintf("00000000-0000-4000-8000-%012d", id)
		spec := f.specs[hdr.Filename]
		if spec == nil {
			spec = &docSpec{}
		}
		f.docs[uuid] = &docState{spec: spec}
		f.byID[id] = uuid
		f.mu.Unlock()
		fmt.Fprintf(w, `{"documentId":%d,"documentUuid":%q}`, id, uuid)
	case p == "/api/v1/jobs/run-selected":
		var body struct {
			DocumentIDs []int64 `json:"documentIds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.runs++
		spec := f.docs[f.byID[body.DocumentIDs[0]]].spec
		f.mu.Unlock()
		switch {
		case spec.blocked != "":
			fmt.Fprintf(w, `{"sentCount":0,"dispatchedDocumentIds":[],"blockedReason":%q}`, spec.blocked)
		case spec.zeroSent:
			_, _ = w.Write([]byte(`{"sentCount":0,"dispatchedDocumentIds":[]}`))
		default:
			fmt.Fprintf(w, `{"sentCount":1,"dispatchedDocumentIds":[%d]}`, body.DocumentIDs[0])
		}
	case strings.HasSuffix(p, "/status"):
		d := f.doc(w, p, "/status")
		if d == nil {
			return
		}
		if d.spec.statusErr != 0 {
			http.Error(w, `{"message":"status unavailable"}`, d.spec.statusErr)
			return
		}
		f.mu.Lock()
		st := "succeeded"
		if n := len(d.spec.statuses); n > 0 {
			st = d.spec.statuses[min(d.idx, n-1)]
		}
		d.idx++
		f.mu.Unlock()
		fmt.Fprintf(w, `{"status":%q}`, st)
	case strings.HasSuffix(p, "/export"):
		d := f.doc(w, p, "/export")
		if d == nil {
			return
		}
		f.mu.Lock()
		f.exports++
		f.mu.Unlock()
		body := d.spec.export
		if body == nil {
			body = nestedExport(f.t)
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(body)
	default:
		http.NotFound(w, r)
	}
}

func (f *jobFake) doc(w http.ResponseWriter, path, suffix string) *docState {
	uuid := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/external/documents/"), suffix)
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.docs[uuid]
	if d == nil {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
	}
	return d
}

func (f *jobFake) counts() (uploads, runs, exports int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads, f.runs, f.exports
}

func zipBytes(t *testing.T, entries ...[2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(e[1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// nestedExport has the shape of a real server export (text_results.zip and image_results.zip inside the ZIP).
func nestedExport(t *testing.T) []byte {
	text := zipBytes(t,
		[2]string{"docinfo.xml", "<doc/>"},
		[2]string{"in_10.md", "p10\n"},
		[2]string{"in_2.md", "p2\n"},
		[2]string{"in_1.md", "p1\n"},
		[2]string{"in_1.json", "{}"},
	)
	images := zipBytes(t, [2]string{"in_1.png", "png"})
	return zipBytes(t, [2]string{"text_results.zip", string(text)}, [2]string{"image_results.zip", string(images)})
}

// jobEnv is a run environment with a fake AIDF, a key and a temporary config directory.
type jobEnv struct {
	t    *testing.T
	fake *jobFake
	dir  string
	work string
}

func newJobEnv(t *testing.T, specs map[string]*docSpec) *jobEnv {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	t.Setenv("AIDF_STATE_DIR", "")
	t.Setenv("AIDF_STATE_DIR", "")
	return &jobEnv{t: t, fake: newJobFake(t, specs), dir: dir, work: t.TempDir()}
}

// file creates an input file in the work directory. Content is the hash key, so it differs per name.
func (e *jobEnv) file(name string) string {
	e.t.Helper()
	p := filepath.Join(e.work, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("content of "+name), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *jobEnv) run(stdin string, args ...string) result {
	e.t.Helper()
	var out, errb bytes.Buffer
	app := &App{
		Version: "1.2.3", Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb, ConfigDir: e.dir,
		tuneConfig: func(c *config.Config) {
			c.PollInterval = time.Millisecond
			c.PollTimeout = 300 * time.Millisecond
		},
	}
	code := app.Run(context.Background(), append(args, "--base-url", e.fake.URL))
	return result{code, out.String(), errb.String()}
}

type parseJSON struct {
	Results []struct {
		Path         string   `json:"path"`
		DocumentUUID string   `json:"document_uuid"`
		Outcome      string   `json:"outcome"`
		Reused       bool     `json:"reused"`
		Files        []string `json:"files"`
		Error        string   `json:"error"`
	} `json:"results"`
}

func decode(t *testing.T, r result) parseJSON {
	t.Helper()
	var got parseJSON
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q (stderr=%q)", r.stdout, r.stderr)
	}
	return got
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseWritesConcatenatedMarkdown(t *testing.T) {
	e := newJobEnv(t, nil)
	in := e.file("계약서.pdf")
	dest := filepath.Join(e.work, "out")

	r := e.run("", "parse", in, "--output", "md", "--dest", dest, "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", r.code, r.stderr)
	}
	got := decode(t, r)
	if len(got.Results) != 1 {
		t.Fatalf("results = %+v", got.Results)
	}
	res := got.Results[0]
	md := filepath.Join(dest, "계약서.md")
	if res.Path != in || res.Outcome != "succeeded" || res.Reused || res.DocumentUUID == "" || !slices.Equal(res.Files, []string{md}) || res.Error != "" {
		t.Errorf("result = %+v", res)
	}
	if body := mustRead(t, md); body != "p1\np2\np10\n" {
		t.Errorf("md = %q, want pages in order 1, 2, 10", body)
	}

	// Text mode writes only the created file paths to stdout.
	r = e.run("", "parse", in, "--output", "md", "--dest", dest)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != md {
		t.Errorf("text exit=%d stdout=%q", r.code, r.stdout)
	}
}

func TestParseSecondRunDoesNotReupload(t *testing.T) {
	e := newJobEnv(t, nil)
	in := e.file("a.pdf")
	dest := filepath.Join(e.work, "out")

	if r := e.run("", "parse", in, "--output", "md", "--dest", dest); r.code != ExitOK {
		t.Fatalf("first run exit=%d %s", r.code, r.stderr)
	}
	uploads1, runs1, _ := e.fake.counts()
	if err := os.Remove(filepath.Join(dest, "a.md")); err != nil {
		t.Fatal(err)
	}

	r := e.run("", "parse", in, "--output", "md", "--dest", dest, "--json")
	uploads2, runs2, _ := e.fake.counts()
	if r.code != ExitOK || uploads2 != uploads1 || runs2 != runs1 {
		t.Fatalf("second run should upload and run nothing: exit=%d uploads %d→%d runs %d→%d", r.code, uploads1, uploads2, runs1, runs2)
	}
	if res := decode(t, r).Results[0]; !res.Reused || res.Outcome != "succeeded" {
		t.Errorf("result = %+v", res)
	}
	if mustRead(t, filepath.Join(dest, "a.md")) == "" {
		t.Errorf("second run should fetch results again too")
	}

	if r := e.run("", "parse", in, "--output", "md", "--dest", dest, "--force"); r.code != ExitOK {
		t.Fatalf("--force exit=%d", r.code)
	}
	if uploads3, _, _ := e.fake.counts(); uploads3 != uploads1+1 {
		t.Errorf("--force should upload again: uploads=%d", uploads3)
	}
}

func TestParseForgottenDocumentPointsToForce(t *testing.T) {
	e := newJobEnv(t, nil)
	in := e.file("gone.pdf")
	if r := e.run("", "parse", in, "--dest", e.work); r.code != ExitOK {
		t.Fatalf("exit=%d", r.code)
	}
	e.fake = newJobFake(t, nil) // the state file remains but AIDF does not know the document
	r := e.run("", "parse", in, "--dest", e.work)
	if r.code != ExitError || !strings.Contains(r.stderr, "--force") {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

// submit does not wait, so it never hits the 404 from polling. If the document the state file points to was deleted, it is not reported as submitted.
func TestSubmitForgottenDocumentPointsToForce(t *testing.T) {
	e := newJobEnv(t, nil)
	in := e.file("gone.pdf")
	if r := e.run("", "submit", in); r.code != ExitOK {
		t.Fatalf("exit=%d", r.code)
	}
	e.fake = newJobFake(t, nil) // the state file remains but AIDF does not know the document
	r := e.run("", "submit", in, "--json")
	if r.code != ExitError || !strings.Contains(r.stderr, "--force") {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if res := decode(t, r).Results[0]; res.Outcome != "failed" || !res.Reused {
		t.Errorf("result = %+v", res)
	}
	if uploads, _, _ := e.fake.counts(); uploads != 0 {
		t.Errorf("should not upload again: uploads=%d", uploads)
	}
}

// If a reused document's status cannot be read for a reason other than 404, it is not a failure. Calling it one would make the user upload the same file again with --force.
func TestSubmitReusedLookupErrorKeepsSubmitted(t *testing.T) {
	e := newJobEnv(t, map[string]*docSpec{"busy.pdf": {statusErr: http.StatusForbidden}})
	in := e.file("busy.pdf")
	if r := e.run("", "submit", in); r.code != ExitOK {
		t.Fatalf("exit=%d", r.code)
	}
	r := e.run("", "submit", in, "--json")
	if r.code != ExitOK {
		t.Errorf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if res := decode(t, r).Results[0]; res.Outcome == "failed" || !res.Reused {
		t.Errorf("result = %+v", res)
	}
}

func TestParseOutcomeExitCodes(t *testing.T) {
	cases := []struct {
		statuses []string
		exit     int
		outcome  string
	}{
		{[]string{"review_pending"}, ExitReviewPending, "review_pending"},
		{[]string{"processing"}, ExitTimeout, "timeout"},
		{[]string{"failed"}, ExitError, "failed"},
	}
	for _, tc := range cases {
		e := newJobEnv(t, map[string]*docSpec{"x.pdf": {statuses: tc.statuses}})
		r := e.run("", "parse", e.file("x.pdf"), "--dest", e.work, "--json")
		if r.code != tc.exit {
			t.Errorf("%v: exit=%d, want %d (stderr=%s)", tc.statuses, r.code, tc.exit, r.stderr)
			continue
		}
		res := decode(t, r).Results[0]
		if res.Outcome != tc.outcome || res.DocumentUUID == "" {
			t.Errorf("%v: result = %+v", tc.statuses, res)
		}
		if _, _, exports := e.fake.counts(); exports != 0 {
			t.Errorf("%v: unfinished documents must not be exported", tc.statuses)
		}
	}
}

func TestParseResumesAfterReviewPending(t *testing.T) {
	e := newJobEnv(t, map[string]*docSpec{"r.pdf": {statuses: []string{"review_pending", "succeeded"}}})
	in := e.file("r.pdf")
	if r := e.run("", "parse", in, "--dest", e.work); r.code != ExitReviewPending {
		t.Fatalf("first run exit=%d", r.code)
	}
	if r := e.run("", "parse", in, "--dest", e.work); r.code != ExitOK {
		t.Fatalf("rerun after review should go on to fetch results: exit=%d %s", r.code, r.stderr)
	}
	if uploads, _, _ := e.fake.counts(); uploads != 1 {
		t.Errorf("uploads=%d, want 1", uploads)
	}
}

func TestParseBatchExitPrecedence(t *testing.T) {
	specs := map[string]*docSpec{
		"ok.pdf":     {},
		"review.pdf": {statuses: []string{"review_pending"}},
		"slow.pdf":   {statuses: []string{"processing"}},
		"bad.pdf":    {statuses: []string{"failed"}},
	}
	cases := []struct {
		files []string
		exit  int
	}{
		{[]string{"ok.pdf", "review.pdf", "slow.pdf", "bad.pdf"}, ExitError},
		{[]string{"ok.pdf", "review.pdf", "slow.pdf"}, ExitTimeout},
		{[]string{"ok.pdf", "review.pdf"}, ExitReviewPending},
		{[]string{"ok.pdf"}, ExitOK},
	}
	for _, tc := range cases {
		e := newJobEnv(t, specs)
		args := []string{"parse", "--dest", filepath.Join(e.work, "out"), "--json"}
		for _, f := range tc.files {
			args = append(args, e.file(f))
		}
		r := e.run("", args...)
		if r.code != tc.exit {
			t.Errorf("%v: exit=%d, want %d (stderr=%s)", tc.files, r.code, tc.exit, r.stderr)
		}
		got := decode(t, r)
		if len(got.Results) != len(tc.files) {
			t.Fatalf("%v: %d results", tc.files, len(got.Results))
		}
		for i, res := range got.Results {
			if filepath.Base(res.Path) != tc.files[i] {
				t.Errorf("results should follow input order: #%d = %s", i, res.Path)
			}
		}
		if got.Results[0].Outcome != "succeeded" {
			t.Errorf("%v: another file's failure must not block a successful file: %+v", tc.files, got.Results[0])
		}
	}
}

func TestParseNoActiveFlowIsUsageErrorWithHint(t *testing.T) {
	for name, spec := range map[string]*docSpec{
		"blocked":   {blocked: "NO_ACTIVE_FLOW"},
		"zero-sent": {zeroSent: true, statuses: []string{"uploaded"}},
	} {
		e := newJobEnv(t, map[string]*docSpec{"a.pdf": spec, "b.pdf": spec, "c.pdf": spec})
		r := e.run("", "parse", e.file("a.pdf"), e.file("b.pdf"), e.file("c.pdf"), "--concurrency", "1", "--dest", e.work)
		if r.code != ExitUsage || !strings.Contains(r.stderr, "aidf flow use parse") {
			t.Errorf("%s: exit=%d stderr=%q", name, r.code, r.stderr)
		}
		if uploads, _, _ := e.fake.counts(); uploads != 1 {
			t.Errorf("%s: without an active flow the rest must not be uploaded: uploads=%d", name, uploads)
		}
		e.run("", "parse", e.file("a.pdf"), "--dest", e.work)
		if uploads, _, _ := e.fake.counts(); uploads != 2 {
			t.Errorf("%s: a submission that never ran must not stay in state, so a rerun submits again: uploads=%d", name, uploads)
		}
	}
}

func TestParseMissingFileDoesNotStopBatch(t *testing.T) {
	e := newJobEnv(t, nil)
	r := e.run("", "parse", filepath.Join(e.work, "nope.pdf"), e.file("ok.pdf"), "--dest", e.work, "--json")
	if r.code != ExitError {
		t.Fatalf("exit=%d", r.code)
	}
	got := decode(t, r)
	if got.Results[0].Outcome != "failed" || !strings.Contains(got.Results[0].Error, "cannot access file") || got.Results[1].Outcome != "succeeded" {
		t.Errorf("results = %+v", got.Results)
	}
	if strings.Contains(r.stderr, "MCP") {
		t.Errorf("CLI hints must not contain MCP wording: %q", r.stderr)
	}
}

func TestParseReadsFileListFromStdinAndDirectories(t *testing.T) {
	e := newJobEnv(t, nil)
	a, b := e.file("in/a.pdf"), e.file("in/b.pdf")
	e.file("in/.hidden")
	dest := filepath.Join(e.work, "out")

	r := e.run(a+"\n\n"+b+"\n", "parse", "--dest", dest, "--json")
	if r.code != ExitOK || len(decode(t, r).Results) != 2 {
		t.Fatalf("stdin list: exit=%d stdout=%s stderr=%s", r.code, r.stdout, r.stderr)
	}
	r = e.run(a+"\n", "parse", "-", "--dest", dest, "--json")
	if r.code != ExitOK || len(decode(t, r).Results) != 1 {
		t.Fatalf("- arg: exit=%d stdout=%s", r.code, r.stdout)
	}
	r = e.run("", "parse", filepath.Join(e.work, "in"), "--dest", dest, "--json")
	if got := decode(t, r); r.code != ExitOK || len(got.Results) != 2 {
		t.Fatalf("directory input should yield 2 results, skipping hidden files: %+v", got.Results)
	}
	r = e.run("", "parse", filepath.Join(e.work, "in", "*.pdf"), "--dest", dest, "--json")
	if r.code != ExitOK || len(decode(t, r).Results) != 2 {
		t.Fatalf("glob input: exit=%d", r.code)
	}
	if uploads, _, _ := e.fake.counts(); uploads != 2 {
		t.Errorf("the same two files ran four times but uploads should be 2: %d", uploads)
	}
	if r := e.run("", "parse", "--dest", dest); r.code != ExitUsage {
		t.Errorf("no input should be a usage error: exit=%d", r.code)
	}
}

func TestParseSameNameInDifferentFolders(t *testing.T) {
	e := newJobEnv(t, nil)
	dest := filepath.Join(e.work, "out")
	r := e.run("", "parse", e.file("x/r.pdf"), e.file("y/r.pdf"), "--dest", dest, "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d %s", r.code, r.stderr)
	}
	got := decode(t, r)
	if got.Results[0].Files[0] == got.Results[1].Files[0] {
		t.Errorf("two same-named files wrote to the same result file: %s", got.Results[0].Files[0])
	}
}

func TestParseNonMarkdownOutputGoesToPerFileFolder(t *testing.T) {
	e := newJobEnv(t, nil)
	dest := filepath.Join(e.work, "out")
	r := e.run("", "parse", e.file("doc.pdf"), "--output", "json", "--dest", dest)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != filepath.Join(dest, "doc", "in_1.json") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := e.run("", "parse", e.file("doc.pdf"), "--output", "pdf"); r.code != ExitUsage {
		t.Errorf("unknown --output should be a usage error: %d", r.code)
	}
}

func TestParseDefaultOutputKeepsWholeTreePerFile(t *testing.T) {
	e := newJobEnv(t, nil)
	dest := filepath.Join(e.work, "out")
	r := e.run("", "parse", e.file("doc.pdf"), "--dest", dest, "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", r.code, r.stderr)
	}
	files := decode(t, r).Results[0].Files
	if len(files) != 6 {
		t.Errorf("default (all) should keep the whole extracted tree: %v", files)
	}
	if got := mustRead(t, filepath.Join(dest, "doc", "image_results", "in_1.png")); got != "png" {
		t.Errorf("image = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dest, "doc", "text_results.zip")); !os.IsNotExist(err) {
		t.Errorf("all should extract nested ZIPs")
	}
}

func TestParseZipOutputKeepsExportAsIs(t *testing.T) {
	e := newJobEnv(t, nil)
	dest := filepath.Join(e.work, "out")
	r := e.run("", "parse", e.file("doc.pdf"), "--output", "zip", "--dest", dest)
	zipPath := filepath.Join(dest, "doc.zip")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != zipPath {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if mustRead(t, zipPath) != string(nestedExport(t)) {
		t.Errorf("zip should keep the export body as is, unextracted")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 1 {
		t.Errorf("dest should contain exactly one ZIP: %d entries", len(entries))
	}
}

func TestSubmitThenWaitStatusResultDownload(t *testing.T) {
	// The second submit reads the status once to check that the reused document still exists.
	e := newJobEnv(t, map[string]*docSpec{"s.pdf": {statuses: []string{"processing", "processing", "succeeded"}}})
	in := e.file("s.pdf")

	r := e.run("", "submit", in)
	uuid := strings.TrimSpace(r.stdout)
	if r.code != ExitOK || uuid == "" {
		t.Fatalf("submit exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if r := e.run("", "submit", in); r.code != ExitOK || strings.TrimSpace(r.stdout) != uuid {
		t.Errorf("submitting the same file should give the same uuid: %q", r.stdout)
	}
	if uploads, _, _ := e.fake.counts(); uploads != 1 {
		t.Errorf("uploads=%d", uploads)
	}

	r = e.run("", "status", uuid)
	if r.code != ExitOK || r.stdout != "processing\tin_progress\n" {
		t.Errorf("status = %q (exit %d)", r.stdout, r.code)
	}
	r = e.run("", "wait", uuid)
	if r.code != ExitOK || r.stdout != uuid+"\tsucceeded\n" {
		t.Errorf("wait exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if _, _, exports := e.fake.counts(); exports != 0 {
		t.Errorf("wait must not download results: exports=%d", exports)
	}
	r = e.run("", "status", uuid, "--json")
	if strings.TrimSpace(r.stdout) != `{"document_uuid":"`+uuid+`","status":"succeeded","class":"succeeded"}` {
		t.Errorf("status --json = %q", r.stdout)
	}

	dest := filepath.Join(e.work, "res")
	r = e.run("", "result", uuid, "--output", "md", "--dest", dest)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != filepath.Join(dest, uuid+".md") {
		t.Errorf("result exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = e.run("", "result", uuid, "--output", "images", "--dest", dest, "--json")
	want := `{"document_uuid":"` + uuid + `","files":["` + filepath.ToSlash(filepath.Join(dest, "in_1.png")) + `"]}`
	if r.code != ExitOK || filepath.ToSlash(strings.TrimSpace(r.stdout)) != want {
		t.Errorf("result images = %q", r.stdout)
	}

	zipDest := filepath.Join(e.work, "zipres")
	r = e.run("", "result", uuid, "--output", "zip", "--dest", zipDest)
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != filepath.Join(zipDest, uuid+".zip") {
		t.Errorf("result zip exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	} else if mustRead(t, filepath.Join(zipDest, uuid+".zip")) != string(nestedExport(t)) {
		t.Errorf("result --output zip should save the export body as is")
	}

	r = e.run("", "download", uuid, "--dest", dest)
	zipPath := filepath.Join(dest, uuid+".zip")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != zipPath {
		t.Fatalf("download exit=%d stdout=%q", r.code, r.stdout)
	}
	if mustRead(t, zipPath) != string(nestedExport(t)) {
		t.Errorf("download should save the export body as is")
	}
}

func TestWaitExitCodesAndBatch(t *testing.T) {
	e := newJobEnv(t, map[string]*docSpec{
		"rv.pdf": {statuses: []string{"review_pending"}},
		"ok.pdf": {},
	})
	rv := strings.TrimSpace(e.run("", "submit", e.file("rv.pdf")).stdout)
	ok := strings.TrimSpace(e.run("", "submit", e.file("ok.pdf")).stdout)

	if r := e.run("", "wait", rv); r.code != ExitReviewPending {
		t.Errorf("review-pending wait exit=%d", r.code)
	}
	r := e.run("", "wait", ok, rv, "--json")
	if r.code != ExitReviewPending {
		t.Errorf("multi-uuid wait exit=%d", r.code)
	}
	got := decode(t, r)
	if got.Results[0].Outcome != "succeeded" || got.Results[1].Outcome != "review_pending" {
		t.Errorf("results = %+v", got.Results)
	}
	if r := e.run("", "wait", "../x"); r.code != ExitUsage {
		t.Errorf("invalid uuid exit=%d", r.code)
	}
}

func TestUploadOnlyDoesNotRun(t *testing.T) {
	e := newJobEnv(t, nil)
	r := e.run("", "upload", e.file("u.pdf"), "--json")
	var got struct {
		Path         string `json:"path"`
		DocumentUUID string `json:"document_uuid"`
		DocumentID   int64  `json:"document_id"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || r.code != ExitOK {
		t.Fatalf("exit=%d stdout=%q err=%v", r.code, r.stdout, err)
	}
	if got.DocumentUUID == "" || got.DocumentID != 1 {
		t.Errorf("upload = %+v", got)
	}
	if _, runs, _ := e.fake.counts(); runs != 0 {
		t.Errorf("upload must not run: runs=%d", runs)
	}
}

func TestResultBeforeReadyExplainsNextStep(t *testing.T) {
	e := newJobEnv(t, nil)
	// Uses a separate server to imitate an export that returns 409.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"message":"not exportable"}`)
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	app := &App{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, ConfigDir: e.dir}
	code := app.Run(context.Background(), []string{"result", "00000000-0000-4000-8000-000000000001", "--dest", e.work, "--base-url", srv.URL})
	if code != ExitError || !strings.Contains(errb.String(), "aidf wait") {
		t.Errorf("exit=%d stderr=%q", code, errb.String())
	}
}

func TestResultOfFailedDocumentSaysFailed(t *testing.T) {
	e := newJobEnv(t, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/status") {
			_, _ = io.WriteString(w, `{"status":"FAILED"}`)
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"message":"not exportable"}`)
	}))
	defer srv.Close()
	for _, cmd := range []string{"result", "download"} {
		var out, errb bytes.Buffer
		app := &App{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, ConfigDir: e.dir}
		code := app.Run(context.Background(), []string{cmd, "00000000-0000-4000-8000-000000000001", "--dest", e.work, "--base-url", srv.URL})
		if code != ExitError || !strings.Contains(errb.String(), "failed") || strings.Contains(errb.String(), "aidf wait") {
			t.Errorf("%s: exit=%d stderr=%q", cmd, code, errb.String())
		}
	}
}

// result and download of a document awaiting review exit with 4, like wait and parse.
func TestResultReviewPendingExit(t *testing.T) {
	const u = "550e8400-e29b-41d4-a716-446655440000"
	doc := "/api/v1/external/documents/" + u
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + doc + "/export": {http.StatusConflict, `{"message":"not exportable"}`},
		"GET " + doc + "/status": {0, `{"status":"review_pending"}`},
	})
	for _, args := range [][]string{{"result", u, "--dest", t.TempDir()}, {"download", u, "--dest", t.TempDir()}} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		if e := jsonError(t, r.stderr); r.code != ExitReviewPending || e.Code != "review_pending" {
			t.Errorf("%v: %d %q", args[0], r.code, r.stderr)
		}
	}
}

// A workflow that produces no result: waiting does not help, so result and download do not suggest aidf wait.
func TestResultNoFinalResultIsConflict(t *testing.T) {
	const u = "550e8400-e29b-41d4-a716-446655440000"
	doc := "/api/v1/external/documents/" + u
	f := newRouteFake(t, map[string]stubResponse{
		"GET " + doc + "/export": {http.StatusConflict, `{"code":"NO_FINAL_RESULT"}`},
		"GET " + doc + "/status": {0, `{"status":"succeeded"}`},
	})
	for _, args := range [][]string{{"result", u, "--dest", t.TempDir()}, {"download", u, "--dest", t.TempDir()}} {
		r := runRoutes(t, f, append([]string{"--json"}, args...)...)
		e := jsonError(t, r.stderr)
		if r.code != ExitConflict || e.Code != "no_final_result" || strings.Contains(e.Message, "aidf wait") {
			t.Errorf("%v: %d %q", args[0], r.code, r.stderr)
		}
	}
}

// The server also reports a stopped document as failed. status shows the failure code with it.
func TestStatusShowsFailureReason(t *testing.T) {
	const u = "550e8400-e29b-41d4-a716-446655440000"
	f := newRouteFake(t, map[string]stubResponse{
		"GET /api/v1/external/documents/" + u + "/status": {0, `{"status":"failed","failure":{"code":"STOPPED","message":"Processing was stopped before it finished."}}`},
	})
	r := runRoutes(t, f, "status", u)
	if r.code != ExitOK || r.stdout != "failed\tfailed\n" || !strings.Contains(r.stderr, "Failure reason: STOPPED (Processing was stopped") {
		t.Errorf("text: %d %q %q", r.code, r.stdout, r.stderr)
	}
	r = runRoutes(t, f, "status", u, "--json")
	if !strings.Contains(r.stdout, `"failure":{"code":"STOPPED"`) {
		t.Errorf("json: %q", r.stdout)
	}
}
