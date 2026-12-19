package main

import (
	"os"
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

func appendLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		f.WriteString(l + "\n")
	}
}

// /rename writes {"type":"custom-title"} wherever the chat is, often far past the first lines.
func TestClaudeRenameAnywhere(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ClaudeDirName("/p"))
	os.MkdirAll(dir, 0o700)
	f := filepath.Join(dir, "dddd4444-0000-0000-0000-000000000004.jsonl")
	appendLines(t, f, `{"type":"user","message":{"content":"ping"}}`)
	for i := 0; i < 300; i++ {
		appendLines(t, f, `{"type":"assistant","message":{"content":"pong \"type\":\"custom-title\""}}`)
	}
	title := func() string {
		s := ReadClaude(root, "/p")
		if len(s) != 1 {
			t.Fatalf("sessions %+v", s)
		}
		return s[0].Title
	}
	if got := title(); got != "ping" {
		t.Fatalf("before rename: %q", got)
	}
	appendLines(t, f, `{"type":"custom-title","customTitle":"rea","sessionId":"x"}`)
	if got := title(); got != "rea" {
		t.Fatalf("after rename: %q", got)
	}
	appendLines(t, f, `{"type":"custom-title","customTitle":"engine","sessionId":"x"}`, `{"type":"user","message":{"content":"lagi"}}`)
	if got := title(); got != "engine" {
		t.Fatalf("after second rename: %q", got)
	}
	// a line still being written (no newline yet) waits until it is complete
	h, _ := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0)
	h.WriteString(`{"type":"custom-title","customTitle":"belum"}`)
	if got := title(); got != "engine" {
		t.Fatalf("partial line read: %q", got)
	}
	h.WriteString("\n")
	h.Close()
	if got := title(); got != "belum" {
		t.Fatalf("completed line: %q", got)
	}
}

func TestOmpLaterTitleWins(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "s"), 0o700)
	f := filepath.Join(root, "s", "a.jsonl")
	appendLines(t, f, `{"type":"session","id":"o1","cwd":"/p"}`, `{"type":"title","title":"lama"}`, `{"type":"message","message":{"role":"user","content":"hai"}}`)
	for i := 0; i < 300; i++ {
		appendLines(t, f, `{"type":"message","message":{"role":"assistant","content":"x"}}`)
	}
	appendLines(t, f, `{"type":"title","title":"baru"}`)
	if s := ReadOmp(root)["/p"]; len(s) != 1 || s[0].Title != "baru" || s[0].ID != "o1" {
		t.Fatalf("omp: %+v", s)
	}
}

// omp 19.8+ renames by rewriting the padded title line in place and appending title_change.
func TestOmpTitleChange(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "s"), 0o700)
	f := filepath.Join(root, "s", "a.jsonl")
	appendLines(t, f, `{"type":"title","v":1,"title":"auto","source":"auto"}`, `{"type":"session","id":"o2","cwd":"/q","title":"auto"}`)
	if s := ReadOmp(root)["/q"]; len(s) != 1 || s[0].Title != "auto" {
		t.Fatalf("before: %+v", s)
	}
	appendLines(t, f, `{"type":"title_change","id":"b1","title":"wasgetbro","source":"user","previousTitle":"auto"}`)
	if s := ReadOmp(root)["/q"]; len(s) != 1 || s[0].Title != "wasgetbro" {
		t.Fatalf("after rename: %+v", s)
	}
}

func TestReadAgy(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "conversations"), 0o700)
	for _, id := range []string{"aaaa-1111", "bbbb-2222"} { // cccc-3333 has no .db: deleted or in the trash
		os.WriteFile(filepath.Join(root, "conversations", id+".db"), []byte("x"), 0o600)
	}
	os.WriteFile(filepath.Join(root, "history.jsonl"), []byte(""+
		`{"display":"/config","timestamp":1,"workspace":"/p/app","conversationId":"aaaa-1111","type":"slash_command"}`+"\n"+
		`{"display":"bikin  login\npage","timestamp":2,"workspace":"/p/app","conversationId":"aaaa-1111"}`+"\n"+
		`{"display":"lagi","timestamp":3,"workspace":"/p/app","conversationId":"aaaa-1111"}`+"\n"+
		`{"display":"ping","timestamp":4,"workspace":"/p/app"}`+"\n"+
		`{"display":"ping","timestamp":4,"workspace":"/p/other","conversationId":"bbbb-2222"}`+"\n"+
		`{"display":"hilang","timestamp":5,"workspace":"/p/app","conversationId":"cccc-3333"}`+"\n"+
		`{broken`+"\n"), 0o600)
	got := ReadAgy(root)
	if len(got["/p/app"]) != 1 || len(got["/p/other"]) != 1 {
		t.Fatalf("grouping: %+v", got)
	}
	s := got["/p/app"][0]
	if s.Agent != "agy" || s.ID != "aaaa-1111" || s.Title != "bikin login page" || s.file != filepath.Join(root, "conversations", "aaaa-1111.db") || s.Mtime.IsZero() {
		t.Fatalf("session: %+v", s)
	}
	if ReadAgy(t.TempDir()) != nil {
		t.Fatal("no history file should give nil")
	}
}

// A session started by a message from another session is titled by the message, not its header.
func TestShortTitleSkipsChatHeader(t *testing.T) {
	for in, want := range map[string]string{
		"[pesan dari luar sesi]\nTes fitur chat":                                        "Tes fitur chat",
		"[pesan dari sesi \"x\" (omp-a, omp) di project p — balas: ...]\nBerapa 17+25?": "Berapa 17+25?",
		"[pesan dari luar sesi]":                                                        "",
		"[catatan] biasa\nbaris 2":                                                      "[catatan] biasa baris 2",
	} {
		if got := shortTitle(in); got != want {
			t.Errorf("shortTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadAgyRename(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "conversations"), 0o700)
	os.WriteFile(filepath.Join(root, "conversations", "aaaa-1111.db"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(root, "history.jsonl"), []byte(""+
		`{"display":"/rename engine","workspace":"/p","conversationId":"aaaa-1111","type":"slash_command"}`+"\n"+
		`{"display":"ping","workspace":"/p","conversationId":"aaaa-1111"}`+"\n"+
		`{"display":"/rename   engine2 ","workspace":"/p","conversationId":"aaaa-1111","type":"slash_command"}`+"\n"+
		`{"display":"/rename","workspace":"/p","conversationId":"aaaa-1111","type":"slash_command"}`+"\n"), 0o600)
	if s := ReadAgy(root)["/p"]; len(s) != 1 || s[0].Title != "engine2" {
		t.Fatalf("got %+v, want the last /rename with a name", s)
	}
}
