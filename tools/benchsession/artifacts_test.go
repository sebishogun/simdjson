package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pinnedPlan(t *testing.T) (plan, string) {
	t.Helper()
	p := testPlan(t)
	root := t.TempDir()
	p.Root = "."
	files := map[string][]byte{"input.json": []byte(`{"x":1}`), "other.json": []byte(`{"y":2}`)}
	p.ExpectedArtifacts = map[string]string{}
	for name, data := range files {
		if e := os.WriteFile(filepath.Join(root, name), data, 0600); e != nil {
			t.Fatal(e)
		}
		p.ExpectedArtifacts[name] = hashBytes(data)
	}
	for i := range p.Groups[0].Jobs {
		p.Groups[0].Jobs[i].Inputs = []string{"input.json"}
	}
	path := filepath.Join(root, "plan.json")
	if e := saveJSON(path, p); e != nil {
		t.Fatal(e)
	}
	return p, path
}
func changeKeepingStat(t *testing.T, path string) {
	t.Helper()
	old, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	data[len(data)-2] ^= 1
	if e = os.WriteFile(path, data, old.Mode().Perm()); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path, old.ModTime(), old.ModTime()); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	if old.Size() != st.Size() || !old.ModTime().Equal(st.ModTime()) {
		t.Fatal("mutation did not preserve size and mtime")
	}
}
func TestArtifactPinsResolveAndRejectUnexpectedContents(t *testing.T) {
	_, path := pinnedPlan(t)
	p, h, e := loadPlan(path)
	if e != nil {
		t.Fatal(e)
	}
	input := filepath.Join(p.Root, "input.json")
	if p.ExpectedArtifacts[input] == "" || p.Groups[0].Jobs[0].Inputs[0] != input {
		t.Fatalf("relative pins/inputs not resolved: %+v", p)
	}
	if _, e = collectProvenance(p, h); e != nil {
		t.Fatal(e)
	}
	changeKeepingStat(t, input)
	if _, e = collectProvenance(p, h); e == nil || !strings.Contains(e.Error(), "SHA256 mismatch") {
		t.Fatalf("bad expected artifact accepted: %v", e)
	}
}
func TestArtifactContentVerificationAndInputSelection(t *testing.T) {
	_, path := pinnedPlan(t)
	p, h, e := loadPlan(path)
	if e != nil {
		t.Fatal(e)
	}
	prov, e := collectProvenance(p, h)
	if e != nil {
		t.Fatal(e)
	}
	j := p.Groups[0].Jobs[0]
	changeKeepingStat(t, filepath.Join(p.Root, "other.json"))
	if e = unchanged(p, j, prov.Artifacts); e != nil {
		t.Fatalf("unrelated input was rechecked despite explicit inputs: %v", e)
	}
	all := j
	all.Inputs = nil
	if e = unchanged(p, all, prov.Artifacts); e == nil || !strings.Contains(e.Error(), "contents changed") {
		t.Fatalf("omitted inputs did not verify every pin: %v", e)
	}
	changeKeepingStat(t, j.Inputs[0])
	if e = unchanged(p, j, prov.Artifacts); e == nil || !strings.Contains(e.Error(), "contents changed") {
		t.Fatalf("same-size/mtime input edit was missed: %v", e)
	}
	none := j
	none.Inputs = []string{}
	if e = unchanged(p, none, prov.Artifacts); e != nil {
		t.Fatalf("explicit empty inputs was treated as omitted: %v", e)
	}
}
func TestInputsRequirePinsAndMalformedPinsFail(t *testing.T) {
	for _, which := range []string{"missing", "malformed", "duplicate"} {
		t.Run(which, func(t *testing.T) {
			p, path := pinnedPlan(t)
			switch which {
			case "missing":
				delete(p.ExpectedArtifacts, "input.json")
			case "malformed":
				p.ExpectedArtifacts["input.json"] = "123"
			case "duplicate":
				p.ExpectedArtifacts["./input.json"] = p.ExpectedArtifacts["input.json"]
			}
			if e := saveJSON(path, p); e != nil {
				t.Fatal(e)
			}
			if _, _, e := loadPlan(path); e == nil {
				t.Fatalf("accepted %s pin configuration", which)
			}
		})
	}
}
