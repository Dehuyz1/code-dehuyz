package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestProjectStoreAddRemovePersist(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "state", "projects.json")
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.Mkdir(a, 0o755)
	os.Mkdir(b, 0o755)

	ps := LoadProjectStore(file)
	if len(ps.List()) != 0 {
		t.Fatal("new store must start empty (projects are added manually)")
	}
	for _, p := range []string{b, a, a + "/"} { // trailing slash is the same project
		if err := ps.Add(p); err != nil {
			t.Fatalf("Add(%q): %v", p, err)
		}
	}
	if got := ps.List(); !reflect.DeepEqual(got, []string{a, b}) {
		t.Fatalf("List = %v (want sorted, deduplicated)", got)
	}
	if got := LoadProjectStore(file).List(); !reflect.DeepEqual(got, []string{a, b}) {
		t.Fatalf("reloaded = %v", got)
	}
	ps.Remove(a)
	if got := LoadProjectStore(file).List(); !reflect.DeepEqual(got, []string{b}) {
		t.Fatalf("after Remove = %v", got)
	}
	if !ps.Has(b) || ps.Has(a) {
		t.Fatal("Has wrong")
	}
}

func TestProjectStoreRejects(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "file.txt")
	os.WriteFile(f, nil, 0o644)
	ps := LoadProjectStore(filepath.Join(dir, "projects.json"))
	for _, p := range []string{"", "relative/dir", filepath.Join(dir, "missing"), f} {
		if err := ps.Add(p); err == nil {
			t.Errorf("Add(%q) accepted", p)
		}
	}
}
