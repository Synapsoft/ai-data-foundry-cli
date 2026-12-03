package config

import (
	"testing"
	"time"
)

func load() *Config { return LoadCLI(Settings{}, Settings{}) }

func TestLoadDefaults(t *testing.T) {
	// Optional variables are left empty so the default path is taken.
	t.Setenv("AIDF_MAX_RESULT_BYTES", "")
	t.Setenv("AIDF_MAX_RETRIES", "")
	t.Setenv("AIDF_RESULT_TTL", "")

	cfg := load()
	if cfg.MaxResultBytes != defaultMaxResultBytes {
		t.Errorf("MaxResultBytes default = %d, want %d", cfg.MaxResultBytes, int64(defaultMaxResultBytes))
	}
	if cfg.MaxRetries != defaultMaxRetries {
		t.Errorf("MaxRetries default = %d, want %d", cfg.MaxRetries, defaultMaxRetries)
	}
	if cfg.ResultTTL != 86400*time.Second {
		t.Errorf("ResultTTL default = %v, want 24h", cfg.ResultTTL)
	}
}

func TestLoadMaxValuesParsed(t *testing.T) {
	t.Setenv("AIDF_MAX_RESULT_BYTES", "1234567")
	t.Setenv("AIDF_MAX_RETRIES", "9")

	cfg := load()
	if cfg.MaxResultBytes != 1234567 {
		t.Errorf("MaxResultBytes = %d, want 1234567", cfg.MaxResultBytes)
	}
	if cfg.MaxRetries != 9 {
		t.Errorf("MaxRetries = %d, want 9", cfg.MaxRetries)
	}
}

func TestLoadMaxValuesInvalidFallsBackToDefault(t *testing.T) {
	t.Setenv("AIDF_MAX_RESULT_BYTES", "not-a-number")
	t.Setenv("AIDF_MAX_RETRIES", "-3") // negative falls back to the default

	cfg := load()
	if cfg.MaxResultBytes != defaultMaxResultBytes {
		t.Errorf("invalid MaxResultBytes must be the default, got %d", cfg.MaxResultBytes)
	}
	if cfg.MaxRetries != defaultMaxRetries {
		t.Errorf("negative MaxRetries must be the default, got %d", cfg.MaxRetries)
	}
}

func TestLoadMaxResultBytesZeroFallsBackToDefault(t *testing.T) {
	// 0 must fall back to the default, not mean unlimited, so OOM and zip-bomb protection is never silently disabled.
	t.Setenv("AIDF_MAX_RESULT_BYTES", "0")

	cfg := load()
	if cfg.MaxResultBytes != defaultMaxResultBytes {
		t.Errorf("AIDF_MAX_RESULT_BYTES=0 must be the default (prevents disabling the cap), got %d", cfg.MaxResultBytes)
	}
}

func TestLoadBaseURLDefaultsToProduction(t *testing.T) {
	t.Setenv("AIDF_BASE_URL", "")
	cfg := load()
	if cfg.BaseURL != "https://synapfoundry.ai" {
		t.Errorf("default BaseURL mismatch: %q", cfg.BaseURL)
	}
}

func TestLoadBaseURLOverride(t *testing.T) {
	t.Setenv("AIDF_BASE_URL", "https://api.custom.example.com/")
	cfg := load()
	if cfg.BaseURL != "https://api.custom.example.com" { // trailing / removed
		t.Errorf("custom BaseURL mismatch: %q", cfg.BaseURL)
	}
}

// The bulk ZIP transfer deadline is a knob separate from PollTimeout: a folder ZIP can reach several GB,
// so it cannot be assumed to finish within 180 seconds. Pin both the default and the override.
func TestLoadZipTimeout(t *testing.T) {
	t.Setenv("AIDF_ZIP_TIMEOUT", "")

	cfg := load()
	if cfg.ZipTimeout != 1800*time.Second {
		t.Errorf("ZipTimeout default = %v, want 30m", cfg.ZipTimeout)
	}
	if cfg.ZipTimeout == cfg.PollTimeout {
		t.Errorf("ZipTimeout equals PollTimeout (%v) — it must be a separate knob", cfg.PollTimeout)
	}
}

func TestLoadZipTimeoutOverride(t *testing.T) {
	t.Setenv("AIDF_ZIP_TIMEOUT", "60")

	cfg := load()
	if cfg.ZipTimeout != 60*time.Second {
		t.Errorf("ZipTimeout = %v, want 1m", cfg.ZipTimeout)
	}
}
