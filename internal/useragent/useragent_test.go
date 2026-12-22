package useragent

import (
	"runtime"
	"testing"
)

func TestString(t *testing.T) {
	for _, surface := range []string{CLI, MCP} {
		want := "aidf/1.2.3 (" + runtime.GOOS + "/" + runtime.GOARCH + "; " + surface + ")"
		if got := String("1.2.3", surface); got != want {
			t.Errorf("String(1.2.3, %s) = %q, want %q", surface, got, want)
		}
	}
}
