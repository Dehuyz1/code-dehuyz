package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInDirs(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "claude.cmd"), nil, 0o644)
	os.Mkdir(filepath.Join(d, "omp.exe"), 0o755)
	if !inDirs([]string{"", `Z:\tidak`, d}, "claude") || inDirs([]string{d}, "omp") || inDirs(nil, "claude") {
		t.Fatal("wrong CLI detection")
	}
}

// a new PC must ask before agents change files; skipping is only offered as an option
func TestFirstConfigAsksPermission(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	cfg, _, err := loadLocalConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range cfg.Agents {
		if strings.Contains(a.New+a.Resume, "skip-permissions") {
			t.Errorf("%s skips permissions by default: %q", a.Name, a.New)
		}
	}
}
