package log

import (
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
)

func TestWarnWithFields_CallsTestHook(t *testing.T) {
	var levels, msgs []string
	var got logger.KV
	restore := SetTestLogHook(func(level, msg string, fields logger.KV) {
		levels, msgs, got = append(levels, level), append(msgs, msg), fields
	})
	defer restore()

	WarnWithFields("careful", logger.KV{"key": "value"})

	if !reflect.DeepEqual(levels, []string{"warn"}) || !reflect.DeepEqual(msgs, []string{"careful"}) {
		t.Fatalf("levels = %v, msgs = %v", levels, msgs)
	}
	if !reflect.DeepEqual(got, logger.KV{"key": "value"}) {
		t.Fatalf("fields = %v", got)
	}
}
