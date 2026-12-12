package zito_test

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// FEAT-0001 R21: the CBOM lists every crypto package the code imports, in either direction, and each place it names does import it.
func TestTheCBOMListsEveryCryptoPackageTheCodeImportsAndOnlyThose(t *testing.T) {
	raw, err := os.ReadFile("../cbom.cdx.json")
	if err != nil {
		t.Fatal(err)
	}
	var bom struct {
		Components []struct {
			Name       string `json:"name"`
			Properties []struct{ Name, Value string }
			Evidence   struct {
				Occurrences []struct{ Location string }
			}
		}
	}
	if err := json.Unmarshal(raw, &bom); err != nil {
		t.Fatal(err)
	}
	listed := map[string][]string{} // package -> the files the CBOM names
	for _, c := range bom.Components {
		for _, p := range c.Properties {
			if p.Name == "zito:import" {
				for _, o := range c.Evidence.Occurrences {
					listed[p.Value] = append(listed[p.Value], o.Location)
				}
				if len(c.Evidence.Occurrences) == 0 {
					listed[p.Value] = nil
				}
			}
		}
	}

	imported := map[string]map[string]bool{} // package -> the files that import it
	fset := token.NewFileSet()
	err = filepath.WalkDir("../src", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			p := strings.Trim(im.Path.Value, `"`)
			if p == "crypto" || strings.HasPrefix(p, "crypto/") {
				if imported[p] == nil {
					imported[p] = map[string]bool{}
				}
				imported[p][strings.TrimPrefix(filepath.ToSlash(path), "../")] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var missing, extra []string
	for p := range imported {
		if _, ok := listed[p]; !ok {
			missing = append(missing, p)
		}
	}
	for p, files := range listed {
		if imported[p] == nil {
			extra = append(extra, p)
			continue
		}
		for _, file := range files {
			if !imported[p][file] {
				t.Errorf("cbom.cdx.json says %s is imported in %s, and that file does not import it", p, file)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("cbom.cdx.json is out of step with the code: imported and not listed %v, listed and not imported %v", missing, extra)
	}
}
