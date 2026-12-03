package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// flowFake is an AIDF stub that only knows the preset list and flows:from-preset. The create response is set by status and body.
type flowFake struct {
	*httptest.Server
	mu      sync.Mutex
	status  int
	body    string
	creates int
	path    string
	sent    map[string]any
	active  string // GET active-flow body. Empty means no active flow
	actives int
}

func newFlowFake(t *testing.T, status int, body string) *flowFake {
	t.Helper()
	f := &flowFake{status: status, body: body}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/external/flow-presets":
			_, _ = w.Write([]byte(`{"presets":[{"name":"parse","title":"기본 플로우","description":"문서를 파싱한다","needsCategories":false}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/active-flow"):
			f.mu.Lock()
			f.actives++
			body := f.active
			f.mu.Unlock()
			if body == "" {
				body = `{"activeFlowId":null,"flow":null}`
			}
			_, _ = w.Write([]byte(body))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/flows:from-preset"):
			b, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.creates++
			f.path = r.URL.Path
			_ = json.Unmarshal(b, &f.sent)
			f.mu.Unlock()
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(f.body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *flowFake) seenCreates() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.creates
}

func (f *flowFake) lastCreate() (path string, sent map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.path, f.sent
}

func runFlow(t *testing.T, f *flowFake, args ...string) result {
	t.Helper()
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	return run(t, dir, "", append(args, "--base-url", f.URL, "--project", "P1")...)
}

func TestFlowPresetsTableAndJSON(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{}`)
	r := runFlow(t, f, "flow", "presets")
	if r.code != ExitOK || !strings.Contains(r.stdout, "NAME") || !strings.Contains(r.stdout, "parse") || !strings.Contains(r.stdout, "기본 플로우") {
		t.Fatalf("table output: exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	r = runFlow(t, f, "flow", "presets", "--json")
	var got struct {
		Presets []presetOut `json:"presets"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || len(got.Presets) != 1 || got.Presets[0].Name != "parse" {
		t.Fatalf("JSON output: %v %q", err, r.stdout)
	}
	if !strings.Contains(r.stdout, `"needs_categories":false`) {
		t.Errorf("JSON field names should be snake_case: %q", r.stdout)
	}
}

func TestFlowUseActivatesWhenNoActiveFlow(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{"flowId":"f-1","name":"기본 플로우","preset":"parse","active":true,"activeFlowId":"f-1"}`)
	r := runFlow(t, f, "flow", "use", "parse")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != "f-1" || !strings.Contains(r.stderr, "made it active") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	path, sent := f.lastCreate()
	if path != "/api/v1/external/projects/P1/flows:from-preset" {
		t.Errorf("path: %q", path)
	}
	if len(sent) != 2 || sent["preset"] != "parse" || sent["activate"] != false {
		t.Errorf("the default request should carry only preset and activate=false: %v", sent)
	}
}

func TestFlowUseSendsOnlyAllowedFields(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{"flowId":"f-2","name":"내 플로우","preset":"parse","active":true,"activeFlowId":"f-2"}`)
	r := runFlow(t, f, "flow", "use", "parse", "--name", "내 플로우", "--description", "설명", "--activate", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
	want := map[string]any{"preset": "parse", "name": "내 플로우", "description": "설명", "activate": true}
	_, sent := f.lastCreate()
	if len(sent) != len(want) {
		t.Errorf("only allowed fields should be sent: %v", sent)
	}
	for k, v := range want {
		if sent[k] != v {
			t.Errorf("%s=%v want %v", k, sent[k], v)
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got["flow_id"] != "f-2" || got["active"] != true || got["active_flow_id"] != "f-2" {
		t.Errorf("JSON output: %v %q", err, r.stdout)
	}
}

func TestFlowUseKeepsExistingActiveFlow(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{}`)
	f.active = `{"activeFlowId":"f-old","flow":{"id":"f-old","name":"기본 플로우","isActive":true}}`
	r := runFlow(t, f, "flow", "use", "parse")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != "f-old" || f.seenCreates() != 0 {
		t.Fatalf("with an active flow it should not create one and print that id: exit=%d stdout=%q creates=%d", r.code, r.stdout, f.seenCreates())
	}
	if !strings.Contains(r.stderr, "no new flow was created") || !strings.Contains(r.stderr, "--activate") {
		t.Errorf("stderr notice: %q", r.stderr)
	}
	r = runFlow(t, f, "flow", "use", "parse", "--json")
	var got map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got["flow_id"] != "f-old" || got["created"] != false || got["active"] != true {
		t.Errorf("JSON output: %v %q", err, r.stdout)
	}
}

func TestFlowUseActivateSkipsActiveCheck(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{"flowId":"f-new","name":"기본 플로우","preset":"parse","active":true,"activeFlowId":"f-new"}`)
	f.active = `{"activeFlowId":"f-old","flow":null}`
	r := runFlow(t, f, "flow", "use", "parse", "--activate")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != "f-new" || f.seenCreates() != 1 {
		t.Fatalf("exit=%d stdout=%q creates=%d", r.code, r.stdout, f.seenCreates())
	}
}

func TestFlowUseInactiveExplainsActivate(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{"flowId":"f-new","name":"기본 플로우","preset":"parse","active":false,"activeFlowId":"f-old"}`)
	r := runFlow(t, f, "flow", "use", "parse")
	if r.code != ExitOK || strings.TrimSpace(r.stdout) != "f-new" {
		t.Fatalf("exit=%d stdout=%q", r.code, r.stdout)
	}
	for _, s := range []string{"f-old", "--activate"} {
		if !strings.Contains(r.stderr, s) {
			t.Errorf("stderr lacks %q: %q", s, r.stderr)
		}
	}
}

func TestFlowUseErrorExitCodes(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		exit    int
		code    string
		flowID  string
		mention string
	}{
		{"preset", 404, `{"statusCode":404,"errorCode":"PRESET_NOT_FOUND","message":"no"}`, ExitUsage, "preset_not_found", "", "aidf flow presets"},
		{"folder", 409, `{"statusCode":409,"errorCode":"WORKFLOW_FOLDER_MISSING","message":"no"}`, ExitConflict, "workflow_folder_missing", "", "administrator"},
		{"folder-flow", 409, `{"statusCode":409,"errorCode":"WORKFLOW_FOLDER_MISSING","message":"no","flowId":"f-9"}`, ExitConflict, "workflow_folder_missing", "f-9", "administrator"},
		{"active", 503, `{"statusCode":503,"errorCode":"ACTIVE_FLOW_NOT_SET","message":"no","flowId":"f-7"}`, ExitError, "active_flow_not_set", "f-7", "Running again will create another flow"},
		{"unavailable", 503, `{"code":"WORKFLOW_UNAVAILABLE","message":"no"}`, ExitError, "workflow_unavailable", "", "try again shortly"},
		{"forbidden", 403, `{"statusCode":403,"message":"no"}`, ExitError, "permission_denied", "", "403"},
		{"bad-request", 400, `{"statusCode":400,"message":"no"}`, ExitUsage, "invalid_input", "", "400"},
	}
	for _, tc := range cases {
		f := newFlowFake(t, tc.status, tc.body)
		r := runFlow(t, f, "flow", "use", "parse", "--json")
		var got struct {
			Error Error `json:"error"`
		}
		if err := json.Unmarshal([]byte(r.stderr), &got); err != nil {
			t.Fatalf("%s: parsing error JSON: %v %q", tc.name, err, r.stderr)
		}
		if r.code != tc.exit || got.Error.Code != tc.code || got.Error.FlowID != tc.flowID || !strings.Contains(got.Error.Message, tc.mention) {
			t.Errorf("%s: exit=%d err=%+v", tc.name, r.code, got.Error)
		}
		if r.stdout != "" {
			t.Errorf("%s: stdout should be empty on failure: %q", tc.name, r.stdout)
		}
		if f.seenCreates() != 1 {
			t.Errorf("%s: the create request should be sent once (no retry): %d", tc.name, f.seenCreates())
		}
	}
}

func TestFlowUseActiveFlowNotSetTextShowsFlowID(t *testing.T) {
	f := newFlowFake(t, http.StatusServiceUnavailable, `{"statusCode":503,"errorCode":"ACTIVE_FLOW_NOT_SET","message":"no","flowId":"f-7"}`)
	r := runFlow(t, f, "flow", "use", "parse")
	if r.code != ExitError || !strings.Contains(r.stderr, "f-7") || !strings.Contains(r.stderr, "Check it in the console") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
}

func TestFlowUseRejectedKeyIsAuthError(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{}`)
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "bad-key")
	r := run(t, dir, "", "flow", "use", "parse", "--base-url", f.URL, "--project", "P1")
	if r.code != ExitAuth || f.seenCreates() != 0 {
		t.Fatalf("exit=%d creates=%d stderr=%q", r.code, f.seenCreates(), r.stderr)
	}
}

func TestFlowUseNeedsPresetArg(t *testing.T) {
	f := newFlowFake(t, http.StatusCreated, `{}`)
	if r := runFlow(t, f, "flow", "use"); r.code != ExitUsage {
		t.Fatalf("exit=%d", r.code)
	}
	if r := runFlow(t, f, "flow"); r.code != ExitUsage || !strings.Contains(r.stderr, "presets") {
		t.Fatalf("exit=%d stderr=%q", r.code, r.stderr)
	}
}
