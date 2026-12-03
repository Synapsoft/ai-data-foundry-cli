package main

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	info := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	cases := []struct {
		name     string
		injected string
		info     *debug.BuildInfo
		ok       bool
		want     string
	}{
		{"ldflags wins", "0.4.5", info("v9.9.9"), true, "0.4.5"},
		{"go install tag", "dev", info("v0.4.5"), true, "0.4.5"},
		{"go install pseudo-version", "dev", info("v0.4.6-0.20261202000000-abcdef123456"), true, "0.4.6-0.20261202000000-abcdef123456"},
		{"local build", "dev", info("(devel)"), true, "dev"},
		{"empty module version", "dev", info(""), true, "dev"},
		{"no build info", "dev", nil, false, "dev"},
	}
	for _, c := range cases {
		if got := resolveVersion(c.injected, c.info, c.ok); got != c.want {
			t.Errorf("%s: resolveVersion = %q, want %q", c.name, got, c.want)
		}
	}
}
