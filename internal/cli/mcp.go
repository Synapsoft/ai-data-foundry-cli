package cli

import (
	"context"
	"errors"
	"io"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/tools"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/update"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/useragent"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// runMCP runs the MCP server on the App's stdin/stdout. stdout is the JSON-RPC channel, so nothing else may write to it.
func runMCP(ctx context.Context, c *call) error {
	client, cfg, err := c.session()
	if err != nil {
		return err
	}
	ua := useragent.String(c.app.Version, useragent.MCP)
	client.SetUserAgent(ua)

	checker := update.New(c.app.Version, "", ua)
	if cfg.UpdateCheck {
		checker.Start(ctx)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "aidf", Version: c.app.Version}, nil)
	tools.Register(server, client, cfg, checker.Notice)

	// os.Stdin is passed through as is so Close unblocks reads on shutdown (same as StdioTransport).
	in, ok := c.app.Stdin.(io.ReadCloser)
	if !ok {
		in = io.NopCloser(c.app.Stdin)
	}
	err = server.Run(ctx, &mcp.IOTransport{Reader: in, Writer: nopWriteCloser{c.app.Stdout}})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
