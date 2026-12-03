package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	applyRoute  = "POST /api/v1/external/flows/3f0c-flow:apply-spec"
	specRoute   = "GET /api/v1/external/flows/3f0c-flow/spec"
	createRoute = "POST /api/v1/external/projects/P1/flows:from-spec"

	dryRunBody = `{"spec_version":1,"valid":true,"errors":[],"revision":7,"dry_run":true,
		"changes":{"added":[],"removed":["LLMQuery-q"],"modified":["AnalyzeDocument-m0cN3"]},"id_map":{},"stages":[],"flow":{"id":"3f0c-flow","name":"분류 플로우"}}`
	appliedBody = `{"spec_version":1,"valid":true,"errors":[],"revision":8,
		"changes":{"added":["Chunker-a1B2c"],"removed":[],"modified":[]},"id_map":{"chunker":"Chunker-a1B2c"},"stages":[],
		"flow":{"id":"3f0c-flow","name":"분류 플로우"},"applied":true,"flow_version":{"id":"v","version_number":3}}`
	minimalSpec = "flow: {id: 3f0c-flow}\nrevision: 7\nstages:\n  - {id: in, stage: data_input}\n"
)

func runWFIn(t *testing.T, f *wfFake, stdin string, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, stdin, append(args, "--base-url", f.URL, "--project", "P1")...)
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// sentSpec is the apply-spec request body.
type sentSpec struct {
	Revision int              `json:"revision"`
	Stages   []map[string]any `json:"stages"`
}

func lastSent(t *testing.T, f *wfFake, key string) sentSpec {
	t.Helper()
	req := f.last(key)
	if req == nil {
		t.Fatalf("no %s request", key)
	}
	var s sentSpec
	if err := json.Unmarshal([]byte(req.body), &s); err != nil {
		t.Fatalf("body: %v %q", err, req.body)
	}
	return s
}

func fixtureStagesJSON(t *testing.T) []map[string]any {
	t.Helper()
	var orig struct {
		Stages []map[string]any `json:"stages"`
	}
	if err := json.Unmarshal([]byte(specFixture(t, "flow_spec.json")), &orig); err != nil {
		t.Fatal(err)
	}
	return orig.Stages
}

// Applying a file from describe (YAML or JSON) as is sends the same stages and revision as the spec read.
func TestFlowApplyRoundTripFromDescribe(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		f := newWFFake(t, map[string]wfRoute{
			specRoute:  {body: specFixture(t, "flow_spec.json")},
			applyRoute: {body: dryRunBody},
		})
		args := []string{"flow", "describe", "3f0c-flow"}
		if format == "json" {
			args = append(args, "--json")
		}
		desc := runWF(t, f, args...)
		if desc.code != ExitOK {
			t.Fatalf("describe: %d %s", desc.code, desc.stderr)
		}
		path := writeTemp(t, "f."+format, desc.stdout)

		r := runWF(t, f, "flow", "apply", path, "--dry-run")
		if r.code != ExitOK {
			t.Fatalf("%s apply: exit=%d stderr=%q", format, r.code, r.stderr)
		}
		if q := f.last(applyRoute).query.Get("dryRun"); q != "true" {
			t.Errorf("%s: dryRun query %q", format, q)
		}
		sent := lastSent(t, f, applyRoute)
		if sent.Revision != 7 || !reflect.DeepEqual(sent.Stages, fixtureStagesJSON(t)) {
			t.Errorf("%s: body differs from the spec read:\n%s", format, f.last(applyRoute).body)
		}
		if !strings.Contains(r.stdout, "removed   LLMQuery-q") || !strings.Contains(r.stdout, "modified  AnalyzeDocument-m0cN3") {
			t.Errorf("%s: change output: %q", format, r.stdout)
		}
		if !strings.Contains(r.stderr, "Nothing saved") || !strings.Contains(r.stderr, "removed 1") {
			t.Errorf("%s: notice: %q", format, r.stderr)
		}
	}
}

func TestFlowApplyFromStdinPrintsNewRevision(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{applyRoute: {body: appliedBody}})
	r := runWFIn(t, f, minimalSpec+"    # comment\n", "flow", "apply", "-")
	if r.code != ExitOK || r.stdout != "8\n" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	if f.last(applyRoute).query.Get("dryRun") != "" {
		t.Error("without --dry-run it should save")
	}
	if b := f.last(applyRoute).body; b != `{"revision":7,"stages":[{"id":"in","stage":"data_input"}]}` {
		t.Errorf("body: %s", b)
	}
	for _, want := range []string{"revision 7 → 8", "flow version 3", "new stage chunker → Chunker-a1B2c"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("notice lacks %q: %q", want, r.stderr)
		}
	}

	r = runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"applied":true`) || !strings.Contains(r.stdout, `"revision":8`) {
		t.Errorf("--json should be the server response: %q", r.stdout)
	}
}

func TestFlowApplyErrorExitCodes(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		exit   int
		code   string
		json   string // must appear in --json details
		text   string // must appear in human output
	}{
		{"invalid", 422, `{"code":"SPEC_INVALID","statusCode":422,"errors":[{"code":"type_mismatch","stage":"KGPipeline-k","key":"inputs.chunks","detail":"타입이\n다릅니다"},{"code":"invalid_spec","stage":null,"key":"stages"}]}`,
			ExitUsage, "spec_invalid", `"details":{"errors":[{"code":"type_mismatch","stage":"KGPipeline-k","key":"inputs.chunks"`,
			"  KGPipeline-k.inputs.chunks: type_mismatch (타입이 다릅니다)\n  stages: invalid_spec\n"},
		{"conflict", 409, `{"code":"REVISION_CONFLICT","current_revision":9,"statusCode":409}`,
			ExitConflict, "revision_conflict", `"details":{"current_revision":9}`, "re-read with aidf flow describe"},
		{"manual", 409, `{"code":"FLOW_MANUAL","reasons":[{"code":"unsupported_block","node_id":"HTTP-x","detail":"d"}],"statusCode":409}`,
			ExitConflict, "flow_manual", `"details":{"reasons":[{"code":"unsupported_block","node_id":"HTTP-x","detail":"d"}]}`, "AIDF console editor"},
		{"required", 428, `{"code":"REVISION_REQUIRED","statusCode":428}`, ExitUsage, "revision_required", `"code":"revision_required"`, "428"},
		{"auth", 401, `{"statusCode":401}`, ExitAuth, "auth", `"code":"auth"`, "401"},
	}
	for _, tc := range cases {
		f := newWFFake(t, map[string]wfRoute{applyRoute: {status: tc.status, body: tc.body}})
		r := runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--json")
		if r.code != tc.exit || !strings.Contains(r.stderr, `"code":"`+tc.code+`"`) || !strings.Contains(r.stderr, tc.json) || r.stdout != "" {
			t.Errorf("%s --json: exit=%d stderr=%q stdout=%q", tc.name, r.code, r.stderr, r.stdout)
		}
		r = runWFIn(t, f, minimalSpec, "flow", "apply", "-")
		if r.code != tc.exit || !strings.Contains(r.stderr, tc.text) {
			t.Errorf("%s: exit=%d stderr=%q", tc.name, r.code, r.stderr)
		}
	}
}

// valid:false (200) from dry-run is the same error as a 422 on save.
func TestFlowApplyDryRunInvalidExitsUsage(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{applyRoute: {body: `{"spec_version":1,"valid":false,"dry_run":true,"revision":7,
		"errors":[{"code":"unknown_option","stage":"in","key":"options.code"}],"changes":{"added":[],"removed":[],"modified":[]},"id_map":{},"stages":[],"flow":{"id":"3f0c-flow"}}`}})
	r := runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--dry-run")
	if r.code != ExitUsage || !strings.Contains(r.stderr, "  in.options.code: unknown_option\n") || r.stdout != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}

func TestFlowApplyRevisionHandling(t *testing.T) {
	noRevision := "flow: {id: 3f0c-flow}\nstages:\n  - {id: in, stage: data_input}\n"
	latestSpec := strings.Replace(specFixture(t, "flow_spec.json"), `"revision": 7`, `"revision": 12`, 1)

	f := newWFFake(t, map[string]wfRoute{applyRoute: {body: appliedBody}, specRoute: {body: latestSpec}})
	r := runWFIn(t, f, noRevision, "flow", "apply", "-", "--json")
	if r.code != ExitUsage || !strings.Contains(r.stderr, `"code":"revision_required"`) || f.last(applyRoute) != nil || f.last(specRoute) != nil {
		t.Fatalf("without a revision it should stop rather than silently fill one: exit=%d stderr=%q", r.code, r.stderr)
	}

	if r = runWFIn(t, f, noRevision, "flow", "apply", "-", "--revision", "9"); r.code != ExitOK || lastSent(t, f, applyRoute).Revision != 9 {
		t.Errorf("--revision: exit=%d stderr=%q", r.code, r.stderr)
	}
	if r = runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--revision", "9"); r.code != ExitOK || lastSent(t, f, applyRoute).Revision != 9 {
		t.Errorf("--revision should override the file value: exit=%d", r.code)
	}

	r = runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--latest-revision")
	if r.code != ExitOK || f.last(specRoute) == nil || lastSent(t, f, applyRoute).Revision != 12 || !strings.Contains(r.stderr, "overwritten") {
		t.Errorf("--latest-revision should read and use the current revision: exit=%d stderr=%q", r.code, r.stderr)
	}

	for _, args := range [][]string{
		{"--revision", "9", "--latest-revision"},
		{"--revision", "x"},
		{"--revision", "-1"},
	} {
		if r := runWFIn(t, f, minimalSpec, append([]string{"flow", "apply", "-"}, args...)...); r.code != ExitUsage {
			t.Errorf("%v: exit=%d", args, r.code)
		}
	}
}

func TestFlowApplyInputErrorsSendNothing(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{applyRoute: {body: appliedBody}})
	manual := writeTemp(t, "m.yaml", specFixture(t, "flow_spec_manual.json"))
	cases := []struct {
		name  string
		stdin string
		args  []string
		exit  int
		code  string
	}{
		{"no-flow", "revision: 7\nstages: []\n", nil, ExitUsage, "usage"},
		{"flow-mismatch", minimalSpec, []string{"--flow", "other-flow"}, ExitUsage, "usage"},
		{"no-stages", "flow: {id: 3f0c-flow}\nrevision: 7\n", nil, ExitUsage, "usage"},
		{"unknown-stage-key", "flow: {id: 3f0c-flow}\nrevision: 7\nstages:\n  - {id: in, stage: data_input, option: {a: 1}}\n", nil, ExitUsage, "usage"},
		{"bad-yaml", "stages: [\n", nil, ExitUsage, "usage"},
		{"bad-flow-id", "flow: {id: \"../x\"}\nrevision: 7\nstages: []\n", nil, ExitUsage, "usage"},
	}
	for _, tc := range cases {
		r := runWFIn(t, f, tc.stdin, append([]string{"flow", "apply", "-", "--json"}, tc.args...)...)
		if r.code != tc.exit || !strings.Contains(r.stderr, `"code":"`+tc.code+`"`) {
			t.Errorf("%s: exit=%d stderr=%q", tc.name, r.code, r.stderr)
		}
	}
	r := runWF(t, f, "flow", "apply", manual, "--json")
	if r.code != ExitConflict || !strings.Contains(r.stderr, `"code":"flow_manual"`) {
		t.Errorf("manual spec: exit=%d stderr=%q", r.code, r.stderr)
	}
	if f.last(applyRoute) != nil {
		t.Error("a usage error must not send a request")
	}
	// It is fine when --flow matches the file's flow.id. If the file has no flow.id, --flow is used.
	if r := runWFIn(t, f, minimalSpec, "flow", "apply", "-", "--flow", "3f0c-flow"); r.code != ExitOK {
		t.Errorf("same flow: exit=%d %q", r.code, r.stderr)
	}
	if r := runWFIn(t, f, "revision: 7\nstages: []\n", "flow", "apply", "-", "--flow", "3f0c-flow"); r.code != ExitOK || lastSent(t, f, applyRoute).Stages == nil {
		t.Errorf("--flow only: exit=%d %q", r.code, r.stderr)
	}
}

func TestFlowCreateFromSpec(t *testing.T) {
	created := `{"spec_version":1,"valid":true,"errors":[],"revision":1,"changes":{"added":["DataInputTrigger-x1Y2z"],"removed":[],"modified":[]},
		"id_map":{"in":"DataInputTrigger-x1Y2z"},"stages":[],"applied":true,"flow":{"id":"7a1b","name":"스펙 플로우"},"flow_version":{"id":"v","version_number":1}}`
	f := newWFFake(t, map[string]wfRoute{
		createRoute:                             {status: 201, body: created},
		"PATCH /api/v1/projects/P1/active-flow": {body: `{"activeFlowId":"7a1b"}`},
	})
	spec := writeTemp(t, "s.yaml", "name: 파일 이름\nstages:\n  - {id: in, stage: data_input}\n  - {id: an, stage: analyze, from: in, options: {timeout: 900}}\n")

	r := runWF(t, f, "flow", "create", "--spec", spec)
	if r.code != ExitOK || r.stdout != "7a1b\n" || !strings.Contains(r.stderr, "active flow is unchanged") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	want := `{"name":"파일 이름","stages":[{"id":"in","stage":"data_input"},{"id":"an","stage":"analyze","from":"in","options":{"timeout":900}}]}`
	if b := f.last(createRoute).body; b != want {
		t.Errorf("body:\n%s\nwant:\n%s", b, want)
	}
	if f.last("PATCH /api/v1/projects/P1/active-flow") != nil {
		t.Error("without --activate the active flow must not change")
	}

	r = runWFIn(t, f, "stages: [{id: in, stage: data_input}]\n", "flow", "create", "--spec", "-", "--name", "새 이름", "--activate")
	if r.code != ExitOK || !strings.Contains(f.last(createRoute).body, `"name":"새 이름"`) {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	if p := f.last("PATCH /api/v1/projects/P1/active-flow"); p == nil || p.body != `{"flowId":"7a1b"}` {
		t.Errorf("--activate: %+v", p)
	}

	if r = runWF(t, f, "flow", "create", "--spec", writeTemp(t, "n.yaml", "stages: []\n")); r.code != ExitUsage {
		t.Errorf("missing name should be a usage error: %d", r.code)
	}
	if r = runWF(t, f, "flow", "create"); r.code != ExitUsage {
		t.Errorf("missing --spec should be a usage error: %d", r.code)
	}
}

func TestFlowCreateActivateFailureKeepsFlowID(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		createRoute:                             {status: 201, body: `{"valid":true,"errors":[],"revision":1,"changes":{},"applied":true,"flow":{"id":"7a1b","name":"n"}}`},
		"PATCH /api/v1/projects/P1/active-flow": {status: 400, body: `{"errorCode":"ACTIVE_FLOW_NOT_EXECUTABLE"}`},
	})
	r := runWFIn(t, f, "name: n\nstages: []\n", "flow", "create", "--spec", "-", "--activate", "--json")
	if r.code != ExitError || !strings.Contains(r.stderr, `"code":"activate_failed"`) || !strings.Contains(r.stderr, `"flow_id":"7a1b"`) || !strings.Contains(r.stderr, "Do not create it again") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestFlowCreateDryRunDoesNotActivate(t *testing.T) {
	f := newWFFake(t, map[string]wfRoute{
		createRoute: {body: `{"valid":true,"dry_run":true,"errors":[],"revision":1,"changes":{"added":["in"],"removed":[],"modified":[]},"flow":{"name":"n"}}`},
	})
	r := runWFIn(t, f, "name: n\nstages: []\n", "flow", "create", "--spec", "-", "--dry-run", "--activate")
	if r.code != ExitOK || f.last(createRoute).query.Get("dryRun") != "true" || !strings.Contains(r.stdout, "added   in") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
}
