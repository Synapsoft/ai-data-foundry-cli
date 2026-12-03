package config

import (
	"path/filepath"
	"testing"
)

func clearEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		t.Setenv("AIDF_"+n, "")
	}
}

func TestLoadCLIDefaults(t *testing.T) {
	clearEnv(t, "BASE_URL", "DEFAULT_PROJECT_ID")
	cfg := LoadCLI(Settings{}, Settings{})
	if cfg.BaseURL != defaultBaseURL || cfg.DefaultProjectID != "" {
		t.Errorf("default mismatch: %+v", cfg)
	}
}

func TestLoadCLIPrecedence(t *testing.T) {
	file := Settings{BaseURL: "https://file.example/", Project: "fileProj"}
	cases := []struct {
		name               string
		env                map[string]string
		flags              Settings
		wantBase, wantProj string
	}{
		{"file only", nil, Settings{}, "https://file.example", "fileProj"},
		{"env beats file", map[string]string{"AIDF_BASE_URL": "https://env.example", "AIDF_DEFAULT_PROJECT_ID": "envProj"}, Settings{}, "https://env.example", "envProj"},
		{"flag beats env", map[string]string{"AIDF_BASE_URL": "https://env.example", "AIDF_DEFAULT_PROJECT_ID": "envProj"}, Settings{BaseURL: "https://flag.example", Project: "flagProj"}, "https://flag.example", "flagProj"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t, "BASE_URL", "DEFAULT_PROJECT_ID")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg := LoadCLI(file, tc.flags)
			if cfg.BaseURL != tc.wantBase || cfg.DefaultProjectID != tc.wantProj {
				t.Errorf("got base=%q proj=%q, want base=%q proj=%q", cfg.BaseURL, cfg.DefaultProjectID, tc.wantBase, tc.wantProj)
			}
		})
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aidf", "config.json")
	if s, err := LoadSettings(path); err != nil || s != (Settings{}) {
		t.Fatalf("a missing file must give empty settings: %+v, %v", s, err)
	}
	want := Settings{BaseURL: "https://x.example", Project: "P1"}
	if err := SaveSettings(path, want); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	got, err := LoadSettings(path)
	if err != nil || got != want {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestLoadCLIBaseURLSource(t *testing.T) {
	cases := []struct {
		name  string
		env   string
		file  Settings
		flags Settings
		want  string
	}{
		{"default", "", Settings{}, Settings{}, "default"},
		{"config file", "", Settings{BaseURL: "http://file"}, Settings{}, "file"},
		{"environment", "http://env", Settings{BaseURL: "http://file"}, Settings{}, "env"},
		{"flag", "http://env", Settings{BaseURL: "http://file"}, Settings{BaseURL: "http://flag"}, "flag"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AIDF_BASE_URL", tc.env)
			if got := LoadCLI(tc.file, tc.flags).BaseURLSource; got != tc.want {
				t.Errorf("BaseURLSource = %q, want %q", got, tc.want)
			}
		})
	}
}
