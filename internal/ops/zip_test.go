package ops

import (
	"strings"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

// ZipKind maps a kind name to the client value and the default file name (<kind>.zip).
func TestZipKindMapsNameAndFile(t *testing.T) {
	for _, tc := range []struct {
		in   string
		kind api.ZipKind
		file string
	}{
		{"originals", api.ZipOriginals, "originals.zip"},
		{"results", api.ZipResults, "results.zip"},
		{"analysis", api.ZipAnalysis, "analysis.zip"},
	} {
		kind, file, err := ZipKind(tc.in)
		if err != nil || kind != tc.kind || file != tc.file {
			t.Errorf("ZipKind(%q) = %q, %q, %v; want %q, %q", tc.in, kind, file, err, tc.kind, tc.file)
		}
	}
	for _, bad := range []string{"", "original", "Analysis"} {
		_, _, err := ZipKind(bad)
		if err == nil {
			t.Errorf("ZipKind(%q): expected an error, got nil", bad)
			continue
		}
		if !strings.Contains(err.Error(), "analysis") {
			t.Errorf("ZipKind(%q): the message does not mention analysis: %v", bad, err)
		}
	}
}

// zipTimeout must not translate to "no deadline" even with a zero-value Config.
func TestZipTimeoutFallsBackToDefault(t *testing.T) {
	if got := ZipTimeout(&config.Config{}, 0); got != defaultZipTimeout {
		t.Errorf("with both config and input empty = %v, want %v", got, defaultZipTimeout)
	}
	if got := ZipTimeout(nil, 0); got != defaultZipTimeout {
		t.Errorf("with cfg=nil = %v, want %v", got, defaultZipTimeout)
	}
	if got := ZipTimeout(&config.Config{ZipTimeout: time.Minute}, 0); got != time.Minute {
		t.Errorf("must use the config value: %v", got)
	}
	if got := ZipTimeout(&config.Config{ZipTimeout: time.Minute}, 5); got != 5*time.Second {
		t.Errorf("input must take precedence over config: %v", got)
	}
}
