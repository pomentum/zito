package zito_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

// FEAT-0001 R21: the maker of the CBOM writes a CycloneDX 1.6 file that lists the crypto packages the code imports, and the file it
// writes is not one that git keeps.
func TestTheCBOMIsMadeFromTheImportsAndIsNotKeptInGit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; the checks of the repository need it too")
	}
	out := filepath.Join(t.TempDir(), "cbom.cdx.json")
	cmd := exec.Command(node, "tools/cbom.mjs", "--out", out)
	cmd.Dir = ".."
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tools/cbom.mjs failed: %v\n%s", err, b)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var bom struct {
		BOMFormat   string `json:"bomFormat"`
		SpecVersion string `json:"specVersion"`
		Components  []struct {
			Type       string `json:"type"`
			Properties []struct{ Name, Value string }
		}
	}
	if err := json.Unmarshal(raw, &bom); err != nil {
		t.Fatal(err)
	}
	if bom.BOMFormat != "CycloneDX" || bom.SpecVersion != "1.6" {
		t.Fatalf("not a CycloneDX 1.6 file: %s %s", bom.BOMFormat, bom.SpecVersion)
	}
	var got []string
	for _, c := range bom.Components {
		if c.Type != "cryptographic-asset" {
			t.Errorf("component of type %q, want cryptographic-asset", c.Type)
		}
		for _, p := range c.Properties {
			if p.Name == "zito:import" {
				got = append(got, p.Value)
			}
		}
	}
	sort.Strings(got)
	want := []string{"crypto/md5", "crypto/rand"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("the CBOM lists %v, want %v", got, want)
	}
	if _, err := os.Stat("../cbom.cdx.json"); err == nil {
		t.Error("cbom.cdx.json is in the working tree: the file is made, not kept")
	}
}
