package main

import (
	"go/parser"
	"go/token"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := []struct {
		name  string
		field string
		want  bool
	}{
		{"pointer on null column", "F *string `xorm:\"'f' null\"`", true},
		{"uppercase NULL", "F *string `xorm:\"'f' NULL\"`", true},
		{"volatiletech type on null column", "F null.String `xorm:\"'f' null\"`", true},
		{"not null", "F string `xorm:\"'f' not null\"`", false},
		{"notnull", "F string `xorm:\"'f' notnull\"`", false},
		{"sql.Null on null column", "F sql.NullString `xorm:\"'f' null\" json:\"-\"`", false},
		{"soft delete", "F *time.Time `xorm:\"'f' null deleted\"`", false},
		{"raw message", "F json.RawMessage `xorm:\"'f' null\"`", false},
		{"sql.Null visible in JSON", "F sql.NullString `json:\"f\"`", true},
		{"payload without xorm tag", "F null.String `json:\"f\"`", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "x.go", "package p\ntype T struct {\n"+tt.field+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(check(fset, "x.go", file)) > 0; got != tt.want {
				t.Errorf("violation = %v, want %v", got, tt.want)
			}
		})
	}
}
