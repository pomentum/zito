package zito_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// exported is every top-level name the files exported, methods left out.
func exported(t *testing.T, pattern string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("no files at %s", pattern)
	}
	names := map[string]bool{}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					names[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							names[s.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if n.IsExported() {
								names[n.Name] = true
							}
						}
					}
				}
			}
		}
	}
	return names
}

// FEAT-0001 R20.
func TestEachPublicPackageForwardsEveryNameItsCodeExports(t *testing.T) {
	// programs import zito, zito/proto and zito/share, the code lives in src/ (ADR-0001): go generate at the root writes them again
	for _, c := range []struct{ code, public string }{
		{"../src/*.go", "../zito.go"},
		{"../src/proto/*.go", "../proto/proto.go"},
		{"../src/share/*.go", "../share/share.go"},
	} {
		code, public := exported(t, c.code), exported(t, c.public)
		var missing, extra []string
		for name := range code {
			if !public[name] {
				missing = append(missing, name)
			}
		}
		for name := range public {
			if !code[name] {
				extra = append(extra, name)
			}
		}
		sort.Strings(missing)
		sort.Strings(extra)
		if len(missing) > 0 || len(extra) > 0 {
			t.Errorf("%s is out of step with %s (run go generate at the root): missing %v, not in the code %v", c.public, c.code, missing, extra)
		}
	}
}
