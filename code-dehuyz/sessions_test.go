package main

import (
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf8"
)

func TestClaudeDirName(t *testing.T) {
	for in, want := range map[string]string{
		"/home/project/payment-amanah": "-home-project-payment-amanah",
		"/home/project":                "-home-project",
		"/home/project/my_app.v2":      "-home-project-my-app-v2",
	} {
		if got := ClaudeDirName(in); got != want {
			t.Errorf("ClaudeDirName(%q) = %q, want %q", in, got, want)
		}
	}
}

func claudeByID(t *testing.T) map[string]Session {
	t.Helper()
	m := map[string]Session{}
	for _, s := range ReadClaude("testdata/claude", "/home/project") {
		if s.Agent != "claude" {
			t.Fatalf("agent = %q", s.Agent)
		}
		m[s.ID] = s
	}
	return m
}

func TestClaudeTitleSkipsMeta(t *testing.T) {
	s := claudeByID(t)["aaaa1111-0000-0000-0000-000000000001"]
	if s.Title != "cek apikey wahub di bot axis" {
		t.Fatalf("title = %q", s.Title)
	}
	if s.Mtime.IsZero() {
		t.Fatal("mtime not set")
	}
}

func TestClaudeTitleArrayContent(t *testing.T) {
	s := claudeByID(t)["bbbb2222-0000-0000-0000-000000000002"]
	if utf8.RuneCountInString(s.Title) != 60 || s.Title[:24] != "Tolong perbaiki bug logi" {
		t.Fatalf("title = %q (%d runes)", s.Title, utf8.RuneCountInString(s.Title))
	}
}

func TestClaudeBrokenLines(t *testing.T) {
	m := claudeByID(t)
	if len(m) != 3 {
		t.Fatalf("want 3 sessions (non-jsonl ignored), got %d", len(m))
	}
	if s, ok := m["cccc3333-0000-0000-0000-000000000003"]; !ok || s.Title != "" {
		t.Fatalf("empty file: %+v ok=%v", s, ok)
	}
	if got := ReadClaude("testdata/claude", "/does/not/exist"); len(got) != 0 {
		t.Fatalf("missing dir: %v", got)
	}
}

func TestOmpGroupsByCwd(t *testing.T) {
	m := ReadOmp("testdata/omp")
	root := m["/home/project"]
	if len(root) != 1 || root[0].ID != "01a208d6-fa1b-7187-938a-93771b22c208" || root[0].Title != "ping" || root[0].Agent != "omp" {
		t.Fatalf("/home/project: %+v", root)
	}
	w := m["/home/project/wahub2"]
	if len(w) != 1 || w[0].Title != "Check prod jumbo wahub 2" {
		t.Fatalf("wahub2: %+v", w)
	}
	if len(m) != 2 {
		t.Fatalf("broken file must be skipped, got keys %v", reflect.ValueOf(m).MapKeys())
	}
}

func TestListProjects(t *testing.T) {
	root, _ := filepath.Abs("testdata/projects")
	got := ListProjects(root)
	want := []string{root, filepath.Join(root, "alpha"), filepath.Join(root, "beta")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
