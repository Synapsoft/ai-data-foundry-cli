package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectClient connects server↔client over an in-memory transport and returns the client session.
func connectClient(t *testing.T, ctx context.Context, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	clientT, serverT := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	c := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := c.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestListProjectsTool(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"publicId":"Abc123Xyz0","name":"계약서 파싱"}]`))
	}))
	defer apiSrv.Close()

	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, api.New(apiSrv.URL, "k", 5*time.Second, false), nil, nil)

	ctx := context.Background()
	cs := connectClient(t, ctx, server)

	// list_projects must be registered in tools/list.
	lt, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	found := false
	for _, tool := range lt.Tools {
		if tool.Name == "list_projects" {
			found = true
		}
	}
	if !found {
		t.Fatalf("list_projects tool not registered (registered tools=%d)", len(lt.Tools))
	}

	// The tools/call result must carry the project.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_projects"})
	if err != nil {
		t.Fatalf("call tool: %v", err)
	}
	if res.IsError {
		t.Fatalf("tool returned an error: %+v", res.Content)
	}
	var combined string
	for _, ct := range res.Content {
		if tc, ok := ct.(*mcp.TextContent); ok {
			combined += tc.Text
		}
	}
	if !strings.Contains(combined, `"id":"Abc123Xyz0"`) {
		t.Errorf("result content id lacks the server publicId: %q", combined)
	}
}

// TestUpdateNoticeInjected checks that with a notice provider update_notice appears in a successful response,
// and that an empty notice omits the field (omitempty).
func TestUpdateNoticeInjected(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"Abc123Xyz0","name":"계약서 파싱"}]`))
	}))
	defer apiSrv.Close()

	calls := 0
	notice := func() string {
		calls++
		if calls == 1 {
			return "New version v9.9.9 is available"
		}
		return "" // mimics being consumed once per process
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: "test"}, nil)
	Register(server, api.New(apiSrv.URL, "k", 5*time.Second, false), nil, notice)

	ctx := context.Background()
	cs := connectClient(t, ctx, server)

	text := func() string {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_projects"})
		if err != nil {
			t.Fatalf("call tool: %v", err)
		}
		var combined string
		for _, ct := range res.Content {
			if tc, ok := ct.(*mcp.TextContent); ok {
				combined += tc.Text
			}
		}
		return combined
	}

	if first := text(); !strings.Contains(first, "update_notice") || !strings.Contains(first, "v9.9.9") {
		t.Errorf("first call lacks update_notice: %q", first)
	}
	if second := text(); strings.Contains(second, "update_notice") {
		t.Errorf("second call still has update_notice (expected omitempty): %q", second)
	}
}
