package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var requiredSettings = []string{
	"data.journey_board.sqids_alphabet",
	"data.db_master.dsn",
	"data.db_slave.dsn",
	"data.google_auth.client_id",
	"data.google_auth.client_secret",
	"data.google_auth.key",
}

// checkRequired loads both files as the API does and returns the result of CheckRequired.
func checkRequired(t *testing.T, yamlRoot, jsonRoot object) (err error) {
	t.Helper()
	y, j := encode(t, yamlRoot, jsonRoot)
	inConfigDir(t, testYAMLFile, y, func() {
		if err := os.MkdirAll(filepath.Dir(testJSONFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(testJSONFile, []byte(j), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, loadErr := New("medilink")
		if loadErr != nil {
			t.Fatalf("New: %v", loadErr)
		}
		vault, loadErr := NewVault()
		if loadErr != nil {
			t.Fatalf("NewVault: %v", loadErr)
		}
		cfg.Vault = vault.Data
		err = CheckRequired(cfg)
	})
	return err
}

// wantNamed checks that err names exactly the settings in want, and the file.
func wantNamed(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want one that names %v", want)
	}
	wanted := map[string]bool{}
	for _, setting := range want {
		wanted[setting] = true
	}
	for _, setting := range requiredSettings {
		if named := strings.Contains(err.Error(), setting); named != wanted[setting] {
			t.Errorf("%s named = %t, want %t: %v", setting, named, wanted[setting], err)
		}
	}
	if !strings.Contains(err.Error(), testJSONFile) {
		t.Errorf("the error does not name %s: %v", testJSONFile, err)
	}
}

func TestCheckRequired_CompleteConfig(t *testing.T) {
	if err := checkRequired(t, completeYAML(), completeJSON()); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

func TestCheckRequired_EachSetting(t *testing.T) {
	for _, path := range requiredSettings {
		t.Run(path+" removed", func(t *testing.T) {
			jsonRoot := completeJSON()
			parent, key := parentOf(jsonRoot, path)
			delete(parent, key)
			wantNamed(t, checkRequired(t, completeYAML(), jsonRoot), path)
		})
		for _, empty := range []interface{}{nil, "", " \t "} {
			t.Run(fmt.Sprintf("%s=%#v", path, empty), func(t *testing.T) {
				jsonRoot := completeJSON()
				parent, key := parentOf(jsonRoot, path)
				parent[key] = empty
				wantNamed(t, checkRequired(t, completeYAML(), jsonRoot), path)
			})
		}
	}
}

func TestCheckRequired_NothingSet(t *testing.T) {
	for name, jsonRoot := range map[string]object{"no data": {}, "null data": {"data": nil}} {
		t.Run(name, func(t *testing.T) {
			first := checkRequired(t, completeYAML(), jsonRoot)
			wantNamed(t, first, requiredSettings...)
			if second := checkRequired(t, completeYAML(), jsonRoot); second == nil || second.Error() != first.Error() {
				t.Fatalf("the error changed:\n%v\n%v", first, second)
			}
		})
	}
}

func TestCheckRequired_OtherSettingsAbsent(t *testing.T) {
	jsonRoot := object{"data": object{}}
	for _, path := range requiredSettings {
		from, key := parentOf(completeJSON(), path)
		section := strings.Split(path, ".")[1]
		data := jsonRoot["data"].(object)
		if data[section] == nil {
			data[section] = object{}
		}
		data[section].(object)[key] = from[key]
	}
	if err := checkRequired(t, object{}, jsonRoot); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

func TestCheckRequired_NeverContainsValues(t *testing.T) {
	jsonRoot := completeJSON()
	blank := []string{"data.db_master.dsn", "data.google_auth.key"}
	for _, path := range blank {
		parent, key := parentOf(jsonRoot, path)
		parent[key] = ""
	}
	err := checkRequired(t, completeYAML(), jsonRoot)
	wantNamed(t, err, blank...)
	if strings.Contains(err.Error(), "marker") {
		t.Fatalf("the error contains a config value: %v", err)
	}
}
