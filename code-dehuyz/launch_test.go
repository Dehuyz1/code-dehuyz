package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func launchServer(t *testing.T) (*Server, http.Handler, chan struct{}) {
	stopped := make(chan struct{})
	s := &Server{
		auth:     testAuth(t, true),
		projects: LoadProjectStore(filepath.Join(t.TempDir(), "projects.json")),
		launch:   newLauncher(func() { close(stopped) }),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth", s.handleAuthLink)
	mux.HandleFunc("/api/local/launch", s.handleLaunch)
	mux.HandleFunc("/api/local/stop", s.handleStop)
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	return s, s.auth.Middleware(mux), stopped
}

func do(h http.Handler, method, url, key, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if key != "" {
		r.Header.Set("X-Local-Key", key)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLaunchFlow(t *testing.T) {
	s, h, _ := launchServer(t)
	dir := t.TempDir()
	key := launchKey("00112233445566778899aabbccddeeff")

	for _, k := range []string{"", "wrong", launchKey("00112233445566778899aabbccddeeff") + "x"} {
		if w := do(h, "POST", "/api/local/launch", k, `{"open":""}`); w.Code != http.StatusForbidden {
			t.Fatalf("key %q: code %d", k, w.Code)
		}
	}
	if w := do(h, "GET", "/api/local/launch", key, ""); w.Code != http.StatusForbidden {
		t.Fatalf("GET launch: code %d", w.Code)
	}

	w := do(h, "POST", "/api/local/launch", key, `{"open":`+quote(dir)+`}`)
	if w.Code != 200 || !s.projects.Has(dir) {
		t.Fatalf("launch: code %d body %q, project added %v", w.Code, w.Body, s.projects.Has(dir))
	}
	url := strings.TrimSuffix(strings.Split(w.Body.String(), `"url":"`)[1], "\"}\n")

	a := do(h, "GET", url, "", "")
	if a.Code != http.StatusSeeOther || len(a.Result().Cookies()) != 1 {
		t.Fatalf("auth link: code %d cookies %d", a.Code, len(a.Result().Cookies()))
	}
	if w := do(h, "GET", "/api/projects", "", "", a.Result().Cookies()[0]); w.Code != 299 {
		t.Fatalf("cookie from link not accepted: %d", w.Code)
	}
	if w := do(h, "GET", url, "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("token reused: code %d", w.Code)
	}
	if w := do(h, "GET", "/auth?t=", "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("empty token: code %d", w.Code)
	}
	if w := do(h, "POST", "/api/local/launch", key, `{"open":"relative/dir"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("relative folder: code %d", w.Code)
	}

	// after "logout other browsers" the old key stops working and the new one works
	if err := s.auth.rotate(nil); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "POST", "/api/local/launch", key, `{}`); w.Code != http.StatusForbidden {
		t.Fatalf("old key after rotate: code %d", w.Code)
	}
	if w := do(h, "POST", "/api/local/launch", launchKey(string(s.auth.secret)), `{}`); w.Code != 200 {
		t.Fatalf("new key after rotate: code %d", w.Code)
	}
}

func TestLaunchStop(t *testing.T) {
	_, h, stopped := launchServer(t)
	if w := do(h, "POST", "/api/local/stop", "nope", ""); w.Code != http.StatusForbidden {
		t.Fatalf("stop without key: code %d", w.Code)
	}
	if w := do(h, "POST", "/api/local/stop", launchKey("00112233445566778899aabbccddeeff"), ""); w.Code != http.StatusNoContent {
		t.Fatalf("code %d", w.Code)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop not called")
	}
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }
