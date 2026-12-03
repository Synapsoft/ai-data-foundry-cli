package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/ops"
)

const outputsPath = "/api/v1/external/flows/3f0c-flow/runs/7c1d/outputs"

func outputJSON(node, name, status string) string {
	return fmt.Sprintf(`{"nodeId":%q,"outputName":%q,"kind":"value","status":%q,"sizeBytes":12,"contentType":"application/json","fileName":null,"storedAt":null,"expiresAt":"2026-11-23T01:00:00.000Z"}`, node, name, status)
}

func TestListNodeOutputsToolThroughServer(t *testing.T) {
	_, cs := specServer(t, map[string]opsRoute{
		route("GET", outputsPath): {body: `{"runId":"7c1d","flowId":"3f0c-flow","canDownload":true,"outputs":[` +
			outputJSON("Chunker-c", "chunks", "stored") + "," + outputJSON("Parse-p", "text", "expired") + "," + outputJSON("Zip-z", "zip_file", "pending") + `]}`},
	})
	res, out := callToolJSON(t, cs, "list_node_outputs", map[string]any{"flow_id": "3f0c-flow", "run_id": "7c1d"})
	if res.IsError {
		t.Fatalf("list_node_outputs: %s", toolText(res))
	}
	for _, want := range []string{`"node_id":"Chunker-c"`, `"output_name":"chunks"`, `"status":"stored"`, `"size_bytes":12`,
		`"expires_at":"2026-11-23T01:00:00.000Z"`, `"can_download":true`, `"count":3`, "download_node_output", "Run test_run again", "still uploading"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %s: %s", want, out)
		}
	}
	if strings.Contains(out, `"file_name"`) || strings.Contains(out, `"truncated"`) {
		t.Errorf("empty values must be omitted: %s", out)
	}
}

func TestListNodeOutputsCapsItems(t *testing.T) {
	items := make([]string, maxToolItems+5)
	for i := range items {
		items[i] = outputJSON(fmt.Sprintf("n%03d", i), "out", "stored")
	}
	_, client, _ := opsFake(t, map[string]opsRoute{
		route("GET", outputsPath): {body: `{"runId":"7c1d","flowId":"3f0c-flow","canDownload":false,"outputs":[` + strings.Join(items, ",") + `]}`},
	})
	_, out, err := listNodeOutputsHandler(client)(context.Background(), nil, ListNodeOutputsInput{FlowID: "3f0c-flow", RunID: "7c1d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Outputs) != maxToolItems || out.Count != maxToolItems+5 || !out.Truncated || !strings.Contains(out.Message, "not a project admin") {
		t.Errorf("truncation: len=%d count=%d truncated=%v msg=%s", len(out.Outputs), out.Count, out.Truncated, out.Message)
	}
}

func TestDownloadNodeOutputToolSavesUnderResultDir(t *testing.T) {
	f, cs := specServer(t, map[string]opsRoute{
		route("GET", outputsPath+"/Chunker-c/chunks"): {body: `{"chunks":["a","b"]}`},
	})
	outDir := t.TempDir()
	res, out := callTool(t, cs, "download_node_output", map[string]any{
		"flow_id": "3f0c-flow", "run_id": "7c1d", "node_id": "Chunker-c", "output_name": "chunks", "output_dir": outDir,
	})
	if res.IsError {
		t.Fatalf("download_node_output: %s", toolText(res))
	}
	path, _ := out["path"].(string)
	rel, err := filepath.Rel(outDir, path)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if err != nil || len(parts) != 4 || !ops.IsResultDirName(parts[0]) || parts[1] != "Chunker-c" || parts[2] != "chunks" || parts[3] != "chunks" {
		t.Fatalf("path must be output_dir/<uuid>/<node>/<output>/: %s", path)
	}
	// The stub sends no Content-Disposition or Content-Type, so the file name is the output name.
	if b, _ := os.ReadFile(path); string(b) != `{"chunks":["a","b"]}` {
		t.Errorf("content: %q", b)
	}
	if strings.Contains(toolText(res), `\"chunks\":[`) {
		t.Errorf("content must not be inlined: %s", toolText(res))
	}
	if f.seen(route("GET", outputsPath+"/Chunker-c/chunks")) == nil {
		t.Error("no download request")
	}
}

func TestDownloadNodeOutputToolErrors(t *testing.T) {
	_, cs := specServer(t, map[string]opsRoute{
		route("GET", outputsPath+"/Old-o/text"):     {status: 410, body: `{"code":"NODE_OUTPUT_EXPIRED","expiredAt":"2026-11-23T01:00:00.000Z"}`},
		route("GET", outputsPath+"/Zip-z/zip_file"): {status: 409, body: `{"code":"NODE_OUTPUT_PENDING"}`},
	})
	outDir := t.TempDir()
	for _, c := range []struct {
		node, name, want string
	}{
		{"Old-o", "text", "Run the flow again"},
		{"Zip-z", "zip_file", "Try again shortly"},
		{"..", "text", "invalid node_id"},
		{"Old-o", ".x", "invalid output_name"},
	} {
		res, _ := callTool(t, cs, "download_node_output", map[string]any{
			"flow_id": "3f0c-flow", "run_id": "7c1d", "node_id": c.node, "output_name": c.name, "output_dir": outDir,
		})
		if !res.IsError || !strings.Contains(toolText(res), c.want) {
			t.Errorf("%s/%s: isError=%v %s", c.node, c.name, res.IsError, toolText(res))
		}
	}
	if entries, _ := os.ReadDir(outDir); len(entries) != 0 {
		t.Errorf("a failed download must not leave a directory: %v", entries)
	}
}
