package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpSession launches aidf mcp on pipes for the App's stdin/stdout and exchanges JSON-RPC one line at a time.
type mcpSession struct {
	t      *testing.T
	stdin  *io.PipeWriter
	lines  *bufio.Scanner
	done   chan int
	nextID int
}

func startMCP(t *testing.T, dir string, args ...string) *mcpSession {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	app := &App{Version: "1.2.3", Stdin: inR, Stdout: outW, Stderr: io.Discard, ConfigDir: dir}
	s := &mcpSession{t: t, stdin: inW, lines: bufio.NewScanner(outR), done: make(chan int, 1)}
	s.lines.Buffer(nil, 4<<20)
	go func() {
		s.done <- app.Run(context.Background(), append([]string{"mcp"}, args...))
		outW.Close()
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case code := <-s.done:
			if code != ExitOK {
				t.Errorf("exit code after stdin EOF = %d, want 0", code)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("aidf mcp did not exit after stdin was closed")
		}
	})
	return s
}

func (s *mcpSession) send(method string, params any, notify bool) {
	s.t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if !notify {
		s.nextID++
		msg["id"] = s.nextID
	}
	b, _ := json.Marshal(msg)
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		s.t.Fatalf("writing stdin failed: %v", err)
	}
}

// call sends a request and returns the result of the response with the same id.
func (s *mcpSession) call(method string, params any, result any) {
	s.t.Helper()
	s.send(method, params, false)
	for s.lines.Scan() {
		var resp struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(s.lines.Bytes(), &resp); err != nil {
			s.t.Fatalf("non-JSON-RPC line on stdout: %q", s.lines.Text())
		}
		if resp.ID == nil || *resp.ID != s.nextID {
			continue
		}
		if resp.Error != nil {
			s.t.Fatalf("%s error: %s", method, resp.Error)
		}
		if err := json.Unmarshal(resp.Result, result); err != nil {
			s.t.Fatalf("parsing %s result failed: %v", method, err)
		}
		return
	}
	s.t.Fatalf("stdout closed before the %s response: %v", method, s.lines.Err())
}

func (s *mcpSession) initialize() (serverName string) {
	s.t.Helper()
	var init struct {
		ServerInfo struct{ Name string } `json:"serverInfo"`
	}
	s.call("initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "0"},
	}, &init)
	s.send("notifications/initialized", map[string]any{}, true)
	return init.ServerInfo.Name
}

// registeredTools is the tool names tools.Register currently registers, so expectations are not written by hand.
func registeredTools(t *testing.T) []string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "ref"}, nil)
	tools.Register(server, api.New("http://unused", "k", time.Second, false), &config.Config{}, nil)
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	lt, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range lt.Tools {
		names = append(names, tl.Name)
	}
	sort.Strings(names)
	return names
}

func TestMCPServesRegisteredToolsOverStdio(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	t.Setenv("AIDF_UPDATE_CHECK", "false")

	s := startMCP(t, dir)
	if name := s.initialize(); name != "aidf" {
		t.Errorf("serverInfo.name = %q, want aidf", name)
	}
	var lt struct {
		Tools []struct{ Name string } `json:"tools"`
	}
	s.call("tools/list", map[string]any{}, &lt)
	var got []string
	for _, tl := range lt.Tools {
		got = append(got, tl.Name)
	}
	sort.Strings(got)
	want := registeredTools(t)
	if len(want) == 0 || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("tools/list = %v (%d), want %v (%d)", got, len(got), want, len(want))
	}
}

func TestMCPWithoutKeyFailsBeforeWritingStdout(t *testing.T) {
	dir := isolate(t)

	r := run(t, dir, "", "mcp")
	if r.code != ExitAuth {
		t.Fatalf("exit=%d, want %d", r.code, ExitAuth)
	}
	if r.stdout != "" {
		t.Errorf("stdout is the JSON-RPC channel and must stay empty: %q", r.stdout)
	}
	if !strings.Contains(r.stderr, "aidf login") {
		t.Errorf("stderr lacks the login hint: %q", r.stderr)
	}
}

// The MCP server uses the key saved by login and the project saved by config set as is.
func TestMCPUsesStoredKeyAndDefaultProject(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_UPDATE_CHECK", "false")
	f := newFakeAIDF(t)
	if r := run(t, dir, "good-key", "login", "--base-url", f.URL); r.code != ExitOK {
		t.Fatalf("login exit=%d stderr=%s", r.code, r.stderr)
	}
	if r := run(t, dir, "", "config", "set", "project", "proj-from-config"); r.code != ExitOK {
		t.Fatalf("config set exit=%d stderr=%s", r.code, r.stderr)
	}

	var mu sync.Mutex
	var auth, path, ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth, path, ua = r.Header.Get("Authorization"), r.URL.Path, r.Header.Get("User-Agent")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"flows":[]}`))
	}))
	t.Cleanup(srv.Close)

	s := startMCP(t, dir, "--base-url", srv.URL)
	s.initialize()
	var res struct {
		IsError bool `json:"isError"`
	}
	s.call("tools/call", map[string]any{"name": "list_flows", "arguments": map[string]any{}}, &res)

	mu.Lock()
	defer mu.Unlock()
	if auth != "Bearer good-key" {
		t.Errorf("Authorization = %q, should use the saved key", auth)
	}
	if path != "/api/v1/external/projects/proj-from-config/flows" {
		t.Errorf("request path = %q, should use the project from the config file", path)
	}
	if want := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; mcp)"; ua != want {
		t.Errorf("User-Agent = %q, want %q", ua, want)
	}
}

func TestMCPToolErrorMarksUnreachableServer(t *testing.T) {
	dir := isolate(t)
	t.Setenv("AIDF_API_KEY", "good-key")
	t.Setenv("AIDF_UPDATE_CHECK", "false")
	dead := deadURL(t)

	s := startMCP(t, dir, "--base-url", dead, "--project", "P1")
	s.initialize()
	var res struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	s.call("tools/call", map[string]any{"name": "list_flows", "arguments": map[string]any{}}, &res)
	if !res.IsError || len(res.Content) == 0 {
		t.Fatalf("should be a tool error: %+v", res)
	}
	text := res.Content[0].Text
	if !strings.Contains(text, "server_unreachable") || !strings.Contains(text, dead) || strings.Contains(text, "dial tcp") {
		t.Errorf("text = %q", text)
	}
}
