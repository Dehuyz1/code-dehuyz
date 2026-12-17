package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionFlags(t *testing.T) {
	app := filepath.Join(t.TempDir(), "app")
	os.MkdirAll(app, 0o700)
	store := LoadProjectStore(filepath.Join(t.TempDir(), "projects.json"))
	store.Add(app)
	fm := &fakeMux{sent: map[string]string{}}
	s := &Server{tm: fm, projects: store, cfg: &Config{Agents: []Agent{
		{Name: "claude", New: "claude --x", Resume: "claude --resume {id}", Sessions: "claude", Flags: []string{"--chrome"}},
	}}}
	post := func(body string) int {
		w := httptest.NewRecorder()
		s.handleSessions(w, httptest.NewRequest("POST", "/api/sessions", strings.NewReader(body)))
		return w.Code
	}
	pj := strings.ReplaceAll(app, `\`, `\\`)
	if c := post(`{"project":"` + pj + `","agent":"claude","flags":["--chrome","--model","opus"]}`); c != 200 {
		t.Fatalf("new: %d", c)
	}
	if c := post(`{"project":"` + pj + `","agent":"claude","id":"abc-123","flags":["--chrome"]}`); c != 200 {
		t.Fatalf("resume: %d", c)
	}
	want := []string{"claude --x --chrome --model opus", "claude --resume abc-123 --chrome"}
	if strings.Join(fm.started, "|") != strings.Join(want, "|") {
		t.Fatalf("started %q, want %q", fm.started, want)
	}
	for _, bad := range []string{`";rm -rf /"`, `"$(id)"`, "\"`id`\"", `"a b"`, `"@args"`, `"x,y"`, `"a&b"`, `""`,
		`"1","2","3","4","5","6","7","8","9","10","11","12","13"`} {
		if c := post(`{"project":"` + pj + `","agent":"claude","flags":[` + bad + `]}`); c != http.StatusBadRequest {
			t.Fatalf("flags %s: %d", bad, c)
		}
	}
	if len(fm.started) != 2 {
		t.Fatalf("a bad request started a session: %q", fm.started)
	}
	if got := s.listProjects().AgentFlags["claude"]; len(got) != 1 || got[0] != "--chrome" {
		t.Fatalf("agentFlags = %v", got)
	}
}
