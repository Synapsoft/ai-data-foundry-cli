// Package config loads aidf settings from environment variables and the CLI config file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the runtime configuration. Environment variable names are AIDF_<NAME>.
// The comments below list only the <NAME> part.
type Config struct {
	BaseURL            string        // BASE_URL (optional, defaults to production). The client appends /api/v1
	BaseURLSource      string        // where BaseURL came from: "flag", "env", "file", "default". Used in connection-failure hints
	DefaultProjectID   string        // DEFAULT_PROJECT_ID (optional)
	OutputDir          string        // OUTPUT_DIR (optional, defaults to OS temp/aidf-mcp)
	ResultTTL          time.Duration // RESULT_TTL (seconds, default 86400 = 24h)
	PollTimeout        time.Duration // POLL_TIMEOUT (seconds, default 180)
	ZipTimeout         time.Duration // ZIP_TIMEOUT (seconds, default 1800 = 30m). Deadline for a whole bulk ZIP transfer
	PollInterval       time.Duration // POLL_INTERVAL (seconds, default 5)
	HTTPTimeout        time.Duration // HTTP_TIMEOUT (seconds, default 30)
	MaxResultBytes     int64         // MAX_RESULT_BYTES (bytes, default 1GiB). Cumulative cap for export download and extraction
	MaxRetries         int           // MAX_RETRIES (count, default 5). Cap on consecutive 5xx retries while polling
	InsecureSkipVerify bool          // INSECURE_SKIP_VERIFY (development only, default false)
	UpdateCheck        bool          // UPDATE_CHECK (default true). "false" disables the new-version check
}

// Default values.
const (
	// defaultBaseURL is the production server. Users only need an API key;
	// BASE_URL overrides it only for other deployments (staging, on-premises).
	defaultBaseURL        = "https://synapfoundry.ai"
	defaultMaxResultBytes = 1 << 30 // 1 GiB
	defaultMaxRetries     = 5
)

// Env reads the environment variable AIDF_<name>.
func Env(name string) string {
	return os.Getenv("AIDF_" + name)
}

// Settings is the content of the CLI config file (<UserConfigDir>/aidf/config.json) and also the flag overrides.
type Settings struct {
	BaseURL string `json:"base_url"`
	Project string `json:"project"`
}

// LoadCLI builds the configuration. Precedence is flags > environment > file > defaults.
// API keys are not handled here; credentials.Store finds the key.
func LoadCLI(file, flags Settings) *Config {
	cfg := fromEnv()
	cfg.BaseURL, cfg.BaseURLSource = pick(
		source{flags.BaseURL, "flag"}, source{Env("BASE_URL"), "env"}, source{file.BaseURL, "file"}, source{defaultBaseURL, "default"})
	cfg.BaseURL = normalizeBaseURL(cfg.BaseURL)
	cfg.DefaultProjectID = firstNonEmpty(flags.Project, Env("DEFAULT_PROJECT_ID"), file.Project)
	return cfg
}

// Dir is the aidf config directory (<UserConfigDir>/aidf).
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the config directory: %w", err)
	}
	return filepath.Join(base, "aidf"), nil
}

// LoadSettings reads the config file. A missing file yields empty Settings.
func LoadSettings(path string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("failed to parse config file (%s): %w", path, err)
	}
	return s, nil
}

// SaveSettings writes the config file, creating the parent directory if needed.
func SaveSettings(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func fromEnv() *Config {
	outputDir := Env("OUTPUT_DIR")
	if outputDir == "" {
		// This is the old binary name, but keep it: changing it would drop existing results from TTL cleanup.
		outputDir = filepath.Join(os.TempDir(), "aidf-mcp")
	}
	return &Config{
		BaseURL:          normalizeBaseURL(firstNonEmpty(Env("BASE_URL"), defaultBaseURL)),
		DefaultProjectID: Env("DEFAULT_PROJECT_ID"),
		OutputDir:        outputDir,
		ResultTTL:        secDuration("RESULT_TTL", 86400),
		PollTimeout:      secDuration("POLL_TIMEOUT", 180),
		// A folder-level bulk ZIP can reach several GB; tying it to PollTimeout (180s) would cut off normal transfers.
		// Hence a separate knob — its purpose is "no infinite wait", not "fail fast".
		ZipTimeout:         secDuration("ZIP_TIMEOUT", 1800),
		PollInterval:       secDuration("POLL_INTERVAL", 5),
		HTTPTimeout:        secDuration("HTTP_TIMEOUT", 30),
		MaxResultBytes:     int64Env("MAX_RESULT_BYTES", defaultMaxResultBytes),
		MaxRetries:         intEnv("MAX_RETRIES", defaultMaxRetries),
		InsecureSkipVerify: Env("INSECURE_SKIP_VERIFY") == "true",
		UpdateCheck:        Env("UPDATE_CHECK") != "false",
	}
}

func normalizeBaseURL(s string) string { return strings.TrimRight(s, "/") }

type source struct{ value, from string }

// pick returns the first non-empty candidate and its source.
func pick(cands ...source) (string, string) {
	for _, c := range cands {
		if c.value != "" {
			return c.value, c.from
		}
	}
	return "", ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// int64Env parses an integer environment variable as int64. Unset, unparsable, zero, or negative values use def.
// It is only for MaxResultBytes (a size cap), so 0 also falls back to the default: downstream treats <=0 as
// unlimited, so letting 0 through would silently disable OOM and zip-bomb protection. The cap can be
// raised to a large value but never disabled with 0.
func int64Env(name string, def int64) int64 {
	v := Env(name)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// intEnv parses an integer environment variable as int. Unset, unparsable, or negative values use def.
func intEnv(name string, def int) int {
	v := Env(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return def
	}
	return n
}

// secDuration parses an integer environment variable in seconds as a time.Duration.
// Unset, unparsable, or negative values use def (seconds).
func secDuration(name string, def int) time.Duration {
	v := Env(name)
	if v == "" {
		return time.Duration(def) * time.Second
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return time.Duration(def) * time.Second
	}
	return time.Duration(n) * time.Second
}
