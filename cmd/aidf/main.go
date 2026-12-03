// Command aidf is a CLI for running AIDF document parsing workflows from scripts and cron.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/cli"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
	"golang.org/x/term"
)

// version is injected by GoReleaser via ldflags (-X main.version) in release builds.
var version = "dev"

// resolveVersion keeps the ldflags version and otherwise uses the module version that the go command records,
// so a binary built by `go install …/cmd/aidf@vX.Y.Z` reports X.Y.Z (update checks and the skill's minimum
// release check depend on it). A build with no version information stays "dev".
func resolveVersion(injected string, info *debug.BuildInfo, ok bool) string {
	if injected != "dev" || !ok || info == nil {
		return injected
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return strings.TrimPrefix(v, "v")
	}
	return injected
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	dir, _ := config.Dir() // empty on failure; only commands that need config fail, at that point
	fd := int(os.Stdin.Fd())
	info, ok := debug.ReadBuildInfo()
	app := &cli.App{
		Version:         resolveVersion(version, info, ok),
		Stdin:           os.Stdin,
		Stdout:          os.Stdout,
		Stderr:          os.Stderr,
		AutoUpdateCheck: true,
		ConfigDir:       dir,
		StdinIsTerminal: term.IsTerminal(fd),
		ReadSecret: func() (string, error) {
			b, err := term.ReadPassword(fd)
			return string(b), err
		},
	}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
