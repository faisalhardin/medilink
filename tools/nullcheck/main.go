// Command nullcheck enforces the model nullability rule from backend/CLAUDE.md:
//
//   - Xorm/DB row fields whose column is `null` must use database/sql types
//     (sql.NullInt64, sql.NullString, sql.NullTime, sql.NullFloat64, sql.NullBool).
//     Pointers (*T) and null.* types are rejected.
//     Exceptions: soft-delete `deleted` fields (*time.Time) and json.RawMessage
//     columns are allowed.
//   - Fields that are visible in JSON (json tag not "-") must not use sql.Null*;
//     they must use github.com/volatiletech/null/v8 so they marshal as a plain
//     value or null.
//
// Existing violations are listed in tools/nullcheck/baseline.txt and do not fail
// the check. Any violation not in the baseline fails it, so new code is held to
// the rule while the old fields are migrated.
//
// Usage (from backend/):
//
//	go run ./tools/nullcheck [flags] [dir ...]   (default dir: internal/entity/model)
//	  -baseline path        baseline file (default tools/nullcheck/baseline.txt)
//	  -update-baseline      rewrite the baseline with the current violations
//
// Exit status 1 if a violation not in the baseline is found.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type violation struct {
	key string // "<file>|<Struct>.<Field>", stable across line moves
	pos token.Position
	msg string
}

func main() {
	baselinePath := flag.String("baseline", "tools/nullcheck/baseline.txt", "baseline file of accepted existing violations")
	update := flag.Bool("update-baseline", false, "rewrite the baseline with the current violations")
	flag.Parse()

	dirs := flag.Args()
	if len(dirs) == 0 {
		dirs = []string{"internal/entity/model"}
	}

	var files []string
	for _, d := range dirs {
		err := filepath.Walk(d, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				files = append(files, filepath.ToSlash(path))
			}
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	sort.Strings(files)

	fset := token.NewFileSet()
	var all []violation
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, parser.ParseComments)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		all = append(all, check(fset, f, file)...)
	}

	if *update {
		if err := writeBaseline(*baselinePath, all); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Printf("nullcheck: wrote %d baseline entries to %s\n", len(all), *baselinePath)
		return
	}

	baseline, err := readBaseline(*baselinePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	var fresh []violation
	for _, v := range all {
		if !baseline[v.key] {
			fresh = append(fresh, v)
		}
	}
	for _, v := range fresh {
		fmt.Printf("%s: %s [%s]\n", v.pos, v.msg, v.key)
	}
	if len(fresh) > 0 {
		fmt.Fprintf(os.Stderr, "nullcheck: %d new violation(s). See backend/CLAUDE.md \"Model nullability\".\n", len(fresh))
		os.Exit(1)
	}
	fmt.Printf("nullcheck: ok (%d existing violations in baseline)\n", len(all))
}

func check(fset *token.FileSet, path string, file *ast.File) []violation {
	var out []violation
	ast.Inspect(file, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			if len(field.Names) == 0 {
				continue // embedded field
			}
			tag := tagOf(field)
			xormTag, hasXorm := lookup(tag, "xorm")
			jsonTag, hasJSON := lookup(tag, "json")
			typ := typeString(field.Type)
			pos := fset.Position(field.Pos())
			name := field.Names[0].Name
			key := path + "|" + ts.Name.Name + "." + name

			if hasXorm && isNullColumn(xormTag) && !dbNullTypeOK(typ, xormTag) {
				out = append(out, violation{key, pos, fmt.Sprintf(
					"nullable DB column must use a database/sql Null type, found %s (xorm:%q)",
					typ, xormTag)})
			}

			if hasJSON && jsonTag != "-" && !strings.HasPrefix(jsonTag, "-,") && strings.HasPrefix(typ, "sql.Null") {
				out = append(out, violation{key, pos, fmt.Sprintf(
					"JSON-visible field must use github.com/volatiletech/null/v8, found %s (json:%q)",
					typ, jsonTag)})
			}
		}
		return true
	})
	return out
}

func readBaseline(path string) (map[string]bool, error) {
	set := map[string]bool{}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return set, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		set[line] = true
	}
	return set, sc.Err()
}

func writeBaseline(path string, vs []violation) error {
	keys := map[string]bool{}
	for _, v := range vs {
		keys[v.key] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	var b strings.Builder
	b.WriteString("# nullcheck baseline: existing violations of the model nullability rule.\n")
	b.WriteString("# Migrate a field to the correct type, then regenerate with:\n")
	b.WriteString("#   go run ./tools/nullcheck -update-baseline\n")
	for _, k := range sorted {
		b.WriteString(k + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func tagOf(f *ast.Field) string {
	if f.Tag == nil {
		return ""
	}
	s, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return ""
	}
	return s
}

// lookup returns the value of a struct tag key.
func lookup(tag, key string) (string, bool) {
	return reflect.StructTag(tag).Lookup(key)
}

// isNullColumn reports whether the xorm tag marks the column nullable:
// a `null` option that is not part of `not null`.
func isNullColumn(xorm string) bool {
	prev := ""
	for _, o := range strings.Fields(xorm) {
		if strings.EqualFold(o, "null") && !strings.EqualFold(prev, "not") {
			return true
		}
		prev = o
	}
	return false
}

func dbNullTypeOK(typ, xorm string) bool {
	if strings.HasPrefix(typ, "sql.Null") || typ == "json.RawMessage" {
		return true
	}
	return hasOption(xorm, "deleted") && typ == "*time.Time"
}

func hasOption(xorm, opt string) bool {
	for _, o := range strings.Fields(xorm) {
		if strings.EqualFold(o, opt) {
			return true
		}
	}
	return false
}

// typeString renders field types as written in source, e.g. "*float64",
// "sql.NullFloat64", "null.String", "json.RawMessage", "*time.Time".
func typeString(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + typeString(t.X)
	case *ast.SelectorExpr:
		return typeString(t.X) + "." + t.Sel.Name
	case *ast.ArrayType:
		return "[]" + typeString(t.Elt)
	case *ast.MapType:
		return "map[" + typeString(t.Key) + "]" + typeString(t.Value)
	default:
		return fmt.Sprintf("%T", e)
	}
}
