package config

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	"gopkg.in/yaml.v2"
)

const (
	problemMissing = "missing"
	problemEmpty   = "empty"
)

// gap is a setting without a usable value. It never holds the value: the files contain secrets.
type gap struct {
	Setting string `json:"setting"`
	File    string `json:"file"`
	Problem string `json:"problem"`
}

// absent is the value of a setting until its key is decoded. A null key replaces it with nil.
type absent struct{}

var leafType = reflect.TypeOf((*interface{})(nil)).Elem()

// LogGaps logs one warning that lists every missing or empty setting in the two config files.
// It reads the files again because the loaded structs hide missing keys and contain defaults.
func LogGaps(cfg *Config) {
	skip := func(path string) bool {
		switch {
		case strings.HasPrefix(path, "vault."): // loaded from the JSON file
			return true
		case path == "data.redis_credentials.auth_key": // optional
			return true
		case strings.HasPrefix(path, "satusehat_config."), strings.HasPrefix(path, "data.satusehat_auth."):
			return !cfg.SatuSehatConfig.Enabled
		}
		return false
	}

	var gaps []gap
	for _, source := range []struct {
		file      string
		root      interface{}
		tag       string
		unmarshal func([]byte, interface{}) error
	}{
		{configFile(), Config{}, "yaml", yaml.Unmarshal},
		{vaultFile(), VaultData{}, "json", json.Unmarshal},
	} {
		content, err := os.ReadFile(source.file)
		if err == nil {
			var found []gap
			found, err = findGaps(content, source.file, reflect.TypeOf(source.root), source.tag, source.unmarshal, skip)
			gaps = append(gaps, found...)
		}
		if err != nil {
			// The error is left out because parser errors can quote values.
			log.WarnWithFields("config check skipped: failed to read the file again", logger.KV{"file": source.file})
			return
		}
	}

	if len(gaps) > 0 {
		log.WarnWithFields("config settings are missing or empty", logger.KV{"settings": gaps})
	}
}

// CheckRequired returns an error that names every blank setting the API cannot start without.
// It checks the loaded values, so it works even when LogGaps is skipped. The error never contains a value.
func CheckRequired(cfg *Config) error {
	var blank []string
	for _, required := range []struct {
		setting string
		value   string
	}{
		{"data.journey_board.sqids_alphabet", cfg.Vault.JourneyBoard.SqidsAlphabet},
		{"data.db_master.dsn", cfg.Vault.DBMaster.DSN},
		{"data.db_slave.dsn", cfg.Vault.DBSlave.DSN},
		{"data.google_auth.client_id", cfg.Vault.GoogleAuth.ClientID},
		{"data.google_auth.client_secret", cfg.Vault.GoogleAuth.ClientSecret},
		{"data.google_auth.key", cfg.Vault.GoogleAuth.Key},
	} {
		if isEmpty(required.value) {
			blank = append(blank, required.setting)
		}
	}
	if len(blank) > 0 {
		return fmt.Errorf("missing or empty in %s: %s", vaultFile(), strings.Join(blank, ", "))
	}
	return nil
}

// findGaps decodes content with the loader's own unmarshal, so keys match exactly as they do when loading.
func findGaps(content []byte, file string, root reflect.Type, tag string, unmarshal func([]byte, interface{}) error, skip func(path string) bool) ([]gap, error) {
	settings := newSection(mirror(root, tag))
	if err := unmarshal(content, settings.Interface()); err != nil {
		return nil, err
	}

	var gaps []gap
	walk(settings, tag, "", func(path string, value reflect.Value) {
		if skip(path) {
			return
		}
		if value.Interface() == (absent{}) {
			gaps = append(gaps, gap{Setting: path, File: file, Problem: problemMissing})
		} else if isEmpty(value.Interface()) {
			gaps = append(gaps, gap{Setting: path, File: file, Problem: problemEmpty})
		}
	})
	return gaps, nil
}

// mirror returns t with only its tagged fields, every section as a pointer and every setting as an interface{}.
func mirror(t reflect.Type, tag string) reflect.Type {
	var fields []reflect.StructField
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() || tagName(field, tag) == "" {
			continue
		}
		fieldType := leafType
		if field.Type.Kind() == reflect.Struct {
			fieldType = reflect.PtrTo(mirror(field.Type, tag))
		}
		fields = append(fields, reflect.StructField{Name: field.Name, Type: fieldType, Tag: field.Tag})
	}
	return reflect.StructOf(fields)
}

// newSection returns a pointer to a mirrored struct in which every setting is absent.
func newSection(t reflect.Type) reflect.Value {
	section := reflect.New(t)
	for i := 0; i < t.NumField(); i++ {
		if field := section.Elem().Field(i); field.Kind() == reflect.Ptr {
			field.Set(newSection(field.Type().Elem()))
		} else {
			field.Set(reflect.ValueOf(absent{}))
		}
	}
	return section
}

// walk calls visit for every setting of a section, in field order. A null section has only absent settings.
func walk(section reflect.Value, tag, prefix string, visit func(path string, value reflect.Value)) {
	if section.IsNil() {
		section = newSection(section.Type().Elem())
	}
	section = section.Elem()
	for i := 0; i < section.NumField(); i++ {
		path := prefix + tagName(section.Type().Field(i), tag)
		if value := section.Field(i); value.Kind() == reflect.Ptr {
			walk(value, tag, path+".", visit)
		} else {
			visit(path, value)
		}
	}
}

func tagName(field reflect.StructField, tag string) string {
	name, _, _ := strings.Cut(field.Tag.Get(tag), ",")
	if name == "-" {
		return ""
	}
	return name
}

func isEmpty(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case int:
		return v == 0
	case float64:
		return v == 0
	}
	return false
}
