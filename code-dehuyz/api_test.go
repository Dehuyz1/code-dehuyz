package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testServer has a projects root with one project "app", a claude dir and an omp dir.
func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "app"), 0o755)
	s := &Server{
		cfg: &Config{ProjectsRoot: root, Agents: []Agent{
			{Name: "claude", New: "sleep 30", Resume: "sleep 30 # {id}", Sessions: "claude"},
		}},
		tm:         testTmux(t),
		claudeRoot: t.TempDir(),
		ompRoot:    t.TempDir(),
	}
	return s, root
}

func postSession(s *Server, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.handleSessions(w, httptest.NewRequest("POST", "/api/sessions", strings.NewReader(body)))
	return w
}

func TestCreateSessionValidates(t *testing.T) {
	s, root := testServer(t)
	app := filepath.Join(root, "app")
	for _, body := range []string{
		`{"project":"/etc","agent":"claude"}`,
		`{"project":"` + app + `/../../etc","agent":"claude"}`,
		`{"project":"` + app + `","agent":"rm"}`,
		`{"project":"` + app + `","agent":"claude","id":"x; touch /tmp/pwned"}`,
		`{"project":"` + app + `","agent":"claude","id":"$(id)"}`,
		`not json`,
	} {
		if w := postSession(s, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: code %d", body, w.Code)
		}
	}
}

func TestCreateSessionResumeReusesLive(t *testing.T) {
	s, root := testServer(t)
	body := `{"project":"` + filepath.Join(root, "app") + `","agent":"claude","id":"1fc53c7f-0521-4440"}`
	w1 := postSession(s, body)
	w2 := postSession(s, body)
	var r1, r2 struct{ Tmux string }
	json.Unmarshal(w1.Body.Bytes(), &r1)
	json.Unmarshal(w2.Body.Bytes(), &r2)
	if w1.Code != 200 || r1.Tmux != "claude-1fc53c7f" || r2.Tmux != r1.Tmux {
		t.Fatalf("%d %q %q", w1.Code, r1.Tmux, r2.Tmux)
	}
	if ls, _ := s.tm.List(); len(ls) != 1 {
		t.Fatalf("want 1 live session, got %d", len(ls))
	}
}

func TestProjectsBindsNewSession(t *testing.T) {
	s, root := testServer(t)
	app := filepath.Join(root, "app")
	w := postSession(s, `{"project":"`+app+`","agent":"claude"}`)
	var r struct{ Tmux string }
	json.Unmarshal(w.Body.Bytes(), &r)

	// the agent writes its session file after start
	dir := filepath.Join(s.claudeRoot, ClaudeDirName(app))
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "old-session.jsonl"), nil, 0o644)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(dir, "old-session.jsonl"), past, past)
	os.WriteFile(filepath.Join(dir, "new-session.jsonl"), []byte(`{"type":"user","message":{"content":"halo"}}`), 0o644)

	pr := s.projects()
	var p *projectJSON
	for i := range pr.Projects {
		if pr.Projects[i].Path == app {
			p = &pr.Projects[i]
		}
	}
	if p == nil || p.Name != "app" || p.Active != 1 || p.Total != 2 {
		t.Fatalf("project = %+v", p)
	}
	if p.Sessions[0].ID != "new-session" || p.Sessions[0].Tmux != r.Tmux || p.Sessions[0].Title != "halo" {
		t.Fatalf("first session = %+v (tmux %q)", p.Sessions[0], r.Tmux)
	}
	if pr.Projects[0].Name != "(root)" {
		t.Fatalf("root name = %q", pr.Projects[0].Name)
	}
}
