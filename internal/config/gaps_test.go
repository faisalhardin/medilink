package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	"gopkg.in/yaml.v2"
)

const (
	testYAMLFile = "files/etc/medilink/medilink.development.yaml"
	testJSONFile = "files/etc/configuration/medilink.development.json"
)

type object = map[string]interface{}

func completeYAML() object {
	return object{
		"server":              object{"name": "marker-name", "host": "marker-host", "port": "8080", "base_url": "marker-base"},
		"google_auth_config":  object{"max_age": 5, "is_prod": true, "callback_url": "marker-callback", "http_only": true, "cookie_path": "marker-cookie", "homepage_redirect": "marker-home"},
		"jwt_config":          object{"duration_in_minutes": 15, "refresh_token_duration_in_hours": 7},
		"redis":               object{"address": "marker-redis", "max_idle": 8, "max_active": 8, "time_out_in_second": 60},
		"auth_session_config": object{"session_key": "marker-session", "path": "marker-path", "domain": "marker-domain", "web_url": "marker-web"},
		"web_config":          object{"host": "marker-webhost"},
		"satusehat_config":    object{"base_url": "marker-fhir", "oauth2_url": "marker-oauth", "organization_id": "marker-org", "enabled": true},
		"idempotency_config":  object{"ttl_in_seconds": 1, "poll_wait_in_ms": 2, "poll_max_in_ms": 3},
		"journey_board":       object{"max_per_clinic": 4},
	}
}

func completeJSON() object {
	return object{"data": object{
		"google_auth":       object{"client_id": "marker-id", "client_secret": "marker-secret", "key": "marker-key"},
		"db_master":         object{"dsn": "marker-master"},
		"db_slave":          object{"dsn": "marker-slave"},
		"jwt_credential":    object{"secret": "marker-jwt"},
		"redis_credentials": object{"auth_key": "marker-redis-key"},
		"satusehat_auth":    object{"client_id": "marker-ss-id", "client_secret": "marker-ss-secret"},
		"journey_board":     object{"sqids_alphabet": "marker-alphabet"},
	}}
}

// parentOf returns the section that holds path, and the last key of path.
func parentOf(root object, path string) (object, string) {
	keys := strings.Split(path, ".")
	for _, key := range keys[:len(keys)-1] {
		root = root[key].(object)
	}
	return root, keys[len(keys)-1]
}

func settingPaths(root object, prefix string) []string {
	var paths []string
	for key, value := range root {
		if section, ok := value.(object); ok {
			paths = append(paths, settingPaths(section, prefix+key+".")...)
		} else {
			paths = append(paths, prefix+key)
		}
	}
	return paths
}

type logEntry struct {
	level, msg string
	fields     logger.KV
}

// logGaps loads both files as the API does and returns the config and what LogGaps logged.
func logGaps(t *testing.T, yamlContent, jsonContent string) (cfg *Config, entries []logEntry) {
	t.Helper()
	inConfigDir(t, testYAMLFile, yamlContent, func() {
		if err := os.MkdirAll(filepath.Dir(testJSONFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(testJSONFile, []byte(jsonContent), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if cfg, err = New("medilink"); err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err = NewVault(); err != nil {
			t.Fatalf("NewVault: %v", err)
		}
		defer log.SetTestLogHook(func(level, msg string, fields logger.KV) {
			entries = append(entries, logEntry{level, msg, fields})
		})()
		LogGaps(cfg)
	})
	return cfg, entries
}

// reported returns the logged problems as setting -> problem, after checking the entry and the files.
func reported(t *testing.T, yamlContent, jsonContent string) map[string]string {
	t.Helper()
	_, entries := logGaps(t, yamlContent, jsonContent)
	got := map[string]string{}
	if len(entries) == 0 {
		return got
	}
	if len(entries) != 1 || entries[0].level != "warn" {
		t.Fatalf("entries = %v, want one warning", entries)
	}
	for _, g := range entries[0].fields["settings"].([]gap) {
		want := testYAMLFile
		if strings.HasPrefix(g.Setting, "data.") {
			want = testJSONFile
		}
		if g.File != want {
			t.Errorf("%s: file = %q, want %q", g.Setting, g.File, want)
		}
		if _, dup := got[g.Setting]; dup {
			t.Errorf("%s is reported twice", g.Setting)
		}
		got[g.Setting] = g.Problem
	}
	return got
}

func encode(t *testing.T, yamlRoot, jsonRoot object) (string, string) {
	t.Helper()
	y, err := yaml.Marshal(yamlRoot)
	if err != nil {
		t.Fatal(err)
	}
	j, err := json.Marshal(jsonRoot)
	if err != nil {
		t.Fatal(err)
	}
	return string(y), string(j)
}

// reportedAfter changes the complete config and returns what is reported.
func reportedAfter(t *testing.T, change func(yamlRoot, jsonRoot object)) map[string]string {
	t.Helper()
	yamlRoot, jsonRoot := completeYAML(), completeJSON()
	change(yamlRoot, jsonRoot)
	y, j := encode(t, yamlRoot, jsonRoot)
	return reported(t, y, j)
}

func wantReported(t *testing.T, got, want map[string]string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reported = %v, want %v", got, want)
	}
}

func rootOf(path string, yamlRoot, jsonRoot object) object {
	if strings.HasPrefix(path, "data") {
		return jsonRoot
	}
	return yamlRoot
}

func TestLogGaps_NothingSet(t *testing.T) {
	want := map[string]string{}
	yamlCount, jsonCount := 0, 0
	for _, path := range settingPaths(completeYAML(), "") {
		if !strings.HasPrefix(path, "satusehat_config.") {
			want[path] = problemMissing
			yamlCount++
		}
	}
	for _, path := range settingPaths(completeJSON(), "") {
		if !strings.HasPrefix(path, "data.satusehat_auth.") && path != "data.redis_credentials.auth_key" {
			want[path] = problemMissing
			jsonCount++
		}
	}
	if yamlCount != 25 || jsonCount != 7 {
		t.Fatalf("expected settings: %d YAML and %d JSON, want 25 and 7", yamlCount, jsonCount)
	}
	wantReported(t, reported(t, "{}", "{}"), want)
}

func TestLogGaps_CompleteConfigLogsNothing(t *testing.T) {
	y, j := encode(t, completeYAML(), completeJSON())
	if _, entries := logGaps(t, y, j); len(entries) != 0 {
		t.Fatalf("entries = %v, want none", entries)
	}
}

func TestLogGaps_SameOrderEveryRun(t *testing.T) {
	_, first := logGaps(t, "{}", "{}")
	_, second := logGaps(t, "{}", "{}")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("order changed:\n%v\n%v", first, second)
	}
}

func TestLogGaps_EachSetting(t *testing.T) {
	for _, path := range append(settingPaths(completeYAML(), ""), settingPaths(completeJSON(), "")...) {
		if path == "satusehat_config.enabled" || path == "data.redis_credentials.auth_key" {
			continue // exceptions, tested below
		}
		parent, key := parentOf(rootOf(path, completeYAML(), completeJSON()), path)
		empties := []interface{}{nil}
		switch parent[key].(type) {
		case string:
			empties = append(empties, "", "   ")
		case int:
			empties = append(empties, 0)
		}
		for _, empty := range empties {
			t.Run(fmt.Sprintf("%s=%#v", path, empty), func(t *testing.T) {
				got := reportedAfter(t, func(y, j object) {
					parent, key := parentOf(rootOf(path, y, j), path)
					parent[key] = empty
				})
				wantReported(t, got, map[string]string{path: problemEmpty})
			})
		}
		t.Run(path+" removed", func(t *testing.T) {
			got := reportedAfter(t, func(y, j object) {
				parent, key := parentOf(rootOf(path, y, j), path)
				delete(parent, key)
			})
			wantReported(t, got, map[string]string{path: problemMissing})
		})
	}
}

func TestLogGaps_SectionRemovedOrNull(t *testing.T) {
	for _, path := range []string{"server", "google_auth_config", "redis", "data.google_auth", "data.satusehat_auth"} {
		parent, key := parentOf(rootOf(path, completeYAML(), completeJSON()), path)
		want := map[string]string{}
		for _, setting := range settingPaths(parent[key].(object), path+".") {
			want[setting] = problemMissing
		}
		t.Run(path+" removed", func(t *testing.T) {
			wantReported(t, reportedAfter(t, func(y, j object) {
				parent, key := parentOf(rootOf(path, y, j), path)
				delete(parent, key)
			}), want)
		})
		t.Run(path+" null", func(t *testing.T) {
			wantReported(t, reportedAfter(t, func(y, j object) {
				parent, key := parentOf(rootOf(path, y, j), path)
				parent[key] = nil
			}), want)
		})
	}
}

func TestLogGaps_FalseIsNotEmpty(t *testing.T) {
	wantReported(t, reportedAfter(t, func(y, _ object) {
		y["google_auth_config"].(object)["is_prod"] = false
	}), map[string]string{})
}

func TestLogGaps_MaxPerClinicBeforeDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		section object
		want    string
	}{
		"missing": {object{}, problemMissing},
		"zero":    {object{"max_per_clinic": 0}, problemEmpty},
	} {
		t.Run(name, func(t *testing.T) {
			yamlRoot := completeYAML()
			yamlRoot["journey_board"] = tc.section
			y, j := encode(t, yamlRoot, completeJSON())
			wantReported(t, reported(t, y, j), map[string]string{"journey_board.max_per_clinic": tc.want})
			if cfg, _ := logGaps(t, y, j); cfg.JourneyBoard.MaxPerClinic != 3 {
				t.Fatalf("MaxPerClinic = %d, want 3", cfg.JourneyBoard.MaxPerClinic)
			}
		})
	}
}

func TestLogGaps_SatuSehat(t *testing.T) {
	for name, section := range map[string]object{
		"false":  {"enabled": false},
		"null":   {"enabled": nil},
		"absent": {},
	} {
		t.Run(name, func(t *testing.T) {
			wantReported(t, reportedAfter(t, func(y, j object) {
				y["satusehat_config"] = section
				delete(j["data"].(object), "satusehat_auth")
			}), map[string]string{})
		})
	}
	t.Run("true", func(t *testing.T) {
		wantReported(t, reportedAfter(t, func(y, j object) {
			y["satusehat_config"] = object{"enabled": true}
			delete(j["data"].(object), "satusehat_auth")
		}), map[string]string{
			"satusehat_config.base_url":         problemMissing,
			"satusehat_config.oauth2_url":       problemMissing,
			"satusehat_config.organization_id":  problemMissing,
			"data.satusehat_auth.client_id":     problemMissing,
			"data.satusehat_auth.client_secret": problemMissing,
		})
	})
}

func TestLogGaps_RedisAuthKeyIsOptional(t *testing.T) {
	for name, section := range map[string]interface{}{
		"null section": nil,
		"missing":      object{},
		"null":         object{"auth_key": nil},
		"blank":        object{"auth_key": "  "},
	} {
		t.Run(name, func(t *testing.T) {
			wantReported(t, reportedAfter(t, func(_, j object) {
				j["data"].(object)["redis_credentials"] = section
			}), map[string]string{})
		})
	}
	t.Run("missing section", func(t *testing.T) {
		wantReported(t, reportedAfter(t, func(_, j object) {
			delete(j["data"].(object), "redis_credentials")
		}), map[string]string{})
	})
}

func TestLogGaps_KeyCaseFollowsLoader(t *testing.T) {
	wantReported(t, reportedAfter(t, func(y, j object) {
		j["data"].(object)["db_master"] = object{"DSN": "marker-master"}
		y["web_config"] = object{"Host": "marker-webhost"}
	}), map[string]string{"web_config.host": problemMissing})
}

func TestFindGaps_NewStructNeedsNoRegistration(t *testing.T) {
	type root struct {
		Title  string `yaml:"title"`
		Nested struct {
			Count int `yaml:"count"`
			Inner struct {
				Flag bool `yaml:"flag"`
			} `yaml:"inner"`
		} `yaml:"nested"`
	}
	got, err := findGaps([]byte("nested:\n  count: 0\n"), "test.yaml", reflect.TypeOf(root{}), "yaml", yaml.Unmarshal,
		func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	want := []gap{
		{"title", "test.yaml", problemMissing},
		{"nested.count", "test.yaml", problemEmpty},
		{"nested.inner.flag", "test.yaml", problemMissing},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gaps = %v, want %v", got, want)
	}
}

func TestLogGaps_NeverLogsValues(t *testing.T) {
	yamlRoot, jsonRoot := completeYAML(), completeJSON()
	yamlRoot["server"].(object)["host"] = ""
	delete(yamlRoot["redis"].(object), "address")
	jsonRoot["data"].(object)["db_master"] = object{"dsn": nil}
	y, j := encode(t, yamlRoot, jsonRoot)

	wantReported(t, reported(t, y, j), map[string]string{
		"server.host":        problemEmpty,
		"redis.address":      problemMissing,
		"data.db_master.dsn": problemEmpty,
	})
	_, entries := logGaps(t, y, j)
	if logged := fmt.Sprintf("%+v", entries); strings.Contains(logged, "marker") {
		t.Fatalf("the entry contains a config value: %s", logged)
	}
}

func TestLogGaps_UnreadableFileLogsNoParserError(t *testing.T) {
	inConfigDir(t, testYAMLFile, "server: [marker-value", func() {
		var entries []logEntry
		defer log.SetTestLogHook(func(level, msg string, fields logger.KV) {
			entries = append(entries, logEntry{level, msg, fields})
		})()
		LogGaps(&Config{})
		if len(entries) != 1 || entries[0].level != "warn" || !reflect.DeepEqual(entries[0].fields, logger.KV{"file": testYAMLFile}) {
			t.Fatalf("entries = %v, want one warning that only names the file", entries)
		}
	})
}
