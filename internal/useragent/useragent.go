// Package useragent builds the User-Agent that every aidf HTTP request sends:
// AIDF REST calls, the release check against latest.json, and the binary download in aidf update.
package useragent

import (
	"fmt"
	"runtime"
)

// Surfaces name the entry point a request comes from.
const (
	CLI = "cli"
	MCP = "mcp"
)

// String returns "aidf/<version> (<os>/<arch>; <surface>)" so servers can tell callers apart.
func String(version, surface string) string {
	return fmt.Sprintf("aidf/%s (%s/%s; %s)", version, runtime.GOOS, runtime.GOARCH, surface)
}
