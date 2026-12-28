package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/faisalhardin/medilink/internal/library/util/boardid"
	"gopkg.in/yaml.v2"
)

// newFromYAML runs New in a temporary directory that holds only the given config file.
func newFromYAML(t *testing.T, content string) *Config {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "files/etc/medilink"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files/etc/medilink/medilink.development.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(wd); err != nil {
			t.Fatal(err)
		}
	}()
	t.Setenv("ENVIRONMENT", "development")

	cfg, err := New("medilink")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return cfg
}

func TestNew_MaxPerClinic(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		want int
	}{
		"missing section": {"server:\n  name: medilink\n", 3},
		"missing key":     {"journey_board:\n  sqids_alphabet: yaml-test-value\n", 3},
		"zero":            {"journey_board:\n  max_per_clinic: 0\n", 3},
		"negative":        {"journey_board:\n  max_per_clinic: -1\n", 3},
		"set":             {"journey_board:\n  max_per_clinic: 5\n", 5},
	} {
		t.Run(name, func(t *testing.T) {
			if got := newFromYAML(t, tc.yaml).JourneyBoard.MaxPerClinic; got != tc.want {
				t.Fatalf("MaxPerClinic = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestNew_SqidsAlphabet(t *testing.T) {
	const withAlphabet = "journey_board:\n  sqids_alphabet: yaml-test-value\n"
	for name, tc := range map[string]struct{ yaml, env, want string }{
		"yaml only":       {withAlphabet, "", "yaml-test-value"},
		"env overrides":   {withAlphabet, "env-test-value", "env-test-value"},
		"env only":        {"server:\n  name: medilink\n", "env-test-value", "env-test-value"},
		"missing is fine": {"server:\n  name: medilink\n", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("JOURNEY_BOARD_SQIDS_ALPHABET", tc.env)
			if got := newFromYAML(t, tc.yaml).JourneyBoard.SqidsAlphabet; got != tc.want {
				t.Fatalf("SqidsAlphabet = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExampleConfig_PlaceholderAlphabetIsRejected(t *testing.T) {
	content, err := os.ReadFile("../../files/etc/medilink/medilink.development.yaml.example")
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.JourneyBoard.MaxPerClinic != 3 {
		t.Fatalf("max_per_clinic = %d, want 3", cfg.JourneyBoard.MaxPerClinic)
	}
	if cfg.JourneyBoard.SqidsAlphabet == "" {
		t.Fatal("sqids_alphabet is missing")
	}
	if _, err := boardid.New(cfg.JourneyBoard.SqidsAlphabet); err == nil {
		t.Fatal("the placeholder alphabet was accepted")
	}
}
