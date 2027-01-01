package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/faisalhardin/medilink/internal/library/util/boardid"
	"gopkg.in/yaml.v2"
)

// inConfigDir runs fn in a temporary directory that holds only the given development config file.
func inConfigDir(t *testing.T, name, content string, fn func()) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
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
	fn()
}

func newFromYAML(t *testing.T, content string) (cfg *Config) {
	t.Helper()
	inConfigDir(t, "files/etc/medilink/medilink.development.yaml", content, func() {
		var err error
		if cfg, err = New("medilink"); err != nil {
			t.Fatalf("New: %v", err)
		}
	})
	return cfg
}

func vaultFromJSON(t *testing.T, content string) (vault VaultData) {
	t.Helper()
	inConfigDir(t, "files/etc/configuration/medilink.development.json", content, func() {
		var err error
		if vault, err = NewVault(); err != nil {
			t.Fatalf("NewVault: %v", err)
		}
	})
	return vault
}

func TestNew_MaxPerClinic(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		want int
	}{
		"missing section": {"server:\n  name: medilink\n", 3},
		"missing key":     {"journey_board: {}\n", 3},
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

func TestNewVault_SqidsAlphabet(t *testing.T) {
	// The secrets file is the only source.
	t.Setenv("JOURNEY_BOARD_SQIDS_ALPHABET", "env-test-value")
	for name, tc := range map[string]struct{ json, want string }{
		"set":             {`{"data": {"journey_board": {"sqids_alphabet": "json-test-value"}}}`, "json-test-value"},
		"missing is fine": {`{"data": {}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := vaultFromJSON(t, tc.json).Data.JourneyBoard.SqidsAlphabet; got != tc.want {
				t.Fatalf("SqidsAlphabet = %q, want %q", got, tc.want)
			}
		})
	}
}

func readExample(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("../..", path))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestExampleConfig_MaxPerClinic(t *testing.T) {
	content := readExample(t, "files/etc/medilink/medilink.development.yaml.example")
	var cfg Config
	if err := yaml.Unmarshal([]byte(content), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.JourneyBoard.MaxPerClinic != 3 {
		t.Fatalf("max_per_clinic = %d, want 3", cfg.JourneyBoard.MaxPerClinic)
	}
	if strings.Contains(content, "sqids_alphabet") {
		t.Fatal("the alphabet is a secret and belongs in the JSON file")
	}
}

func TestExampleSecrets_PlaceholderAlphabetIsRejected(t *testing.T) {
	content := readExample(t, "files/etc/configuration/medilink.development.json.example")
	alphabet := vaultFromJSON(t, content).Data.JourneyBoard.SqidsAlphabet
	if alphabet == "" {
		t.Fatal("data.journey_board.sqids_alphabet is missing")
	}
	if _, err := boardid.New(alphabet); err == nil {
		t.Fatal("the placeholder alphabet was accepted")
	}
}
