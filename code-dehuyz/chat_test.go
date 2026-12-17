package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeMux records what Send typed into each session.
type fakeMux struct {
	live    []Live
	sent    map[string]string
	started []string // commands passed to Start
}

func (f *fakeMux) List() ([]Live, error) { return f.live, nil }
func (f *fakeMux) Start(_, _, cmd, _, _, _ string) error {
	f.started = append(f.started, cmd)
	return nil
}
func (f *fakeMux) SetSID(_, _ string) error      { return nil }
func (f *fakeMux) Kill(_ string) error           { return nil }
func (f *fakeMux) Attach(_ string) (Pane, error) { return nil, errors.New("not in fake") }
func (f *fakeMux) Send(name, text string) error  { f.sent[name] += text; return nil }

func chatServer(t *testing.T) (*fakeMux, http.Handler) {
	app := filepath.Join(t.TempDir(), "app")
	store := LoadProjectStore(filepath.Join(t.TempDir(), "projects.json"))
	os.MkdirAll(app, 0o700)
	if err := store.Add(app); err != nil {
		t.Fatal(err)
	}
	fm := &fakeMux{sent: map[string]string{}, live: []Live{
		{Name: "claude-aaaa1111", Project: app, Agent: "claude", Created: time.Now()},
		{Name: "omp-bbbb2222", Project: app, Agent: "omp", Created: time.Now()},
	}}
	s := &Server{
		auth: testAuth(t, true), tm: fm, projects: store,
		cfg:        &Config{Agents: []Agent{{Name: "claude", Sessions: "claude"}, {Name: "omp", Sessions: "omp"}}},
		claudeRoot: t.TempDir(), ompRoot: t.TempDir(), agyRoot: t.TempDir(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/local/sessions", s.handleLocalSessions)
	mux.HandleFunc("/api/local/send", s.handleLocalSend)
	return fm, s.auth.Middleware(mux)
}

func localReq(h http.Handler, url, key, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", url, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("X-Local-Key", key)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLocalSessionsList(t *testing.T) {
	_, h := chatServer(t)
	key := launchKey("00112233445566778899aabbccddeeff")
	if w := localReq(h, "/api/local/sessions", "salah", ""); w.Code != http.StatusForbidden {
		t.Fatalf("wrong key: %d", w.Code)
	}
	// through the reverse proxy (internet) the key alone is not enough
	if w := localReq(h, "/api/local/sessions", key, "", "X-Forwarded-For", "1.2.3.4"); w.Code != http.StatusForbidden {
		t.Fatalf("proxied: %d", w.Code)
	}
	w := localReq(h, "/api/local/sessions", key, "")
	var got []liveInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != 2 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if got[0].Agent == "" || got[0].Project != "app" || got[0].Title != "sesi baru" {
		t.Fatalf("entry: %+v", got[0])
	}
}

func TestLocalSend(t *testing.T) {
	fm, h := chatServer(t)
	key := launchKey("00112233445566778899aabbccddeeff")
	if w := localReq(h, "/api/local/send", key, `{"to":"omp-xxxx","from":"claude-aaaa1111","text":"halo"}`); w.Code != http.StatusNotFound {
		t.Fatalf("unknown target: %d", w.Code)
	}
	if w := localReq(h, "/api/local/send", key, `{"to":"omp-bbbb2222","text":"  "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("empty text: %d", w.Code)
	}
	w := localReq(h, "/api/local/send", key, `{"to":"omp-bbbb2222","from":"claude-aaaa1111","text":"cek\u001b[201~ ini\r\nbaris 2\u0007"}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	got := fm.sent["omp-bbbb2222"]
	for _, want := range []string{`dari sesi "sesi baru" (claude-aaaa1111, claude)`, "send claude-aaaa1111", "cek[201~ ini\nbaris 2"} {
		if !strings.Contains(got, want) {
			t.Fatalf("message %q lacks %q", got, want)
		}
	}
	if strings.ContainsAny(got, "\x1b\r\x07") {
		t.Fatalf("control characters reached the agent: %q", got)
	}
	// sent from a terminal that is not one of the sessions
	localReq(h, "/api/local/send", key, `{"to":"claude-aaaa1111","text":"dari luar"}`)
	if got := fm.sent["claude-aaaa1111"]; !strings.Contains(got, "dari luar sesi") || strings.Contains(got, "balas:") {
		t.Fatalf("outside message: %q", got)
	}
}
