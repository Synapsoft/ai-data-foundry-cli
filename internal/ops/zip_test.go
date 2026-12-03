package ops

import (
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/config"
)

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
