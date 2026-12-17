package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// accountAuth is testAuth backed by a real config file, so persistence is checked too.
func accountAuth(t *testing.T) (*Auth, string) {
	t.Helper()
	a := testAuth(t, false)
	a.cfgPath = filepath.Join(t.TempDir(), "config.json")
	cfg := `{"listen":"127.0.0.1:1","password_hash":"` + string(a.hash) + `","secret":"` + string(a.secret) + `","agents":[{"name":"claude"}]}`
	if err := os.WriteFile(a.cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return a, a.cfgPath
}

func account(a *Auth, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	a.HandleAccount(w, r)
	return w
}

func newCookie(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			return c.Value
		}
	}
	t.Fatal("no new session cookie")
	return ""
}

func TestChangePassword(t *testing.T) {
	a, path := accountAuth(t)
	old := a.Sign(time.Now().Add(time.Hour))
	revoked := a.Revoked()

	w := account(a, "/api/account/password", `{"old":"rahasia-benar","new":"password-baru-123"}`)
	if w.Code != 200 {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	if a.Valid(old, time.Now()) {
		t.Error("cookies issued before the change must stop working")
	}
	if !a.Valid(newCookie(t, w), time.Now()) {
		t.Error("this browser must get a fresh valid cookie")
	}
	select {
	case <-revoked:
	default:
		t.Error("open terminals were not told to disconnect")
	}
	var cfg map[string]any
	b, _ := os.ReadFile(path)
	json.Unmarshal(b, &cfg)
	if bcrypt.CompareHashAndPassword([]byte(cfg["password_hash"].(string)), []byte("password-baru-123")) != nil {
		t.Error("new hash not saved to config")
	}
	if cfg["secret"] == "00112233445566778899aabbccddeeff" || len(cfg["secret"].(string)) < 32 {
		t.Error("secret not rotated in config")
	}
	if cfg["listen"] != "127.0.0.1:1" || cfg["agents"] == nil {
		t.Error("other config keys were lost")
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows has ACLs, not modes
		t.Errorf("config mode %v", st.Mode().Perm())
	}
	if _, err := LoadConfig(path); err != nil && !strings.Contains(err.Error(), "origin") {
		t.Errorf("config no longer loads: %v", err)
	}
}

func TestChangePasswordRejects(t *testing.T) {
	a, path := accountAuth(t)
	before, _ := os.ReadFile(path)
	for body, want := range map[string]int{
		`{"old":"salah","new":"password-baru-123"}`: http.StatusForbidden,
		`{"old":"rahasia-benar","new":"pendek"}`:    http.StatusBadRequest,
		`not json`:                                  http.StatusBadRequest,
	} {
		if w := account(a, "/api/account/password", body); w.Code != want {
			t.Errorf("%s: got %d want %d", body, w.Code, want)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("rejected change modified the config")
	}
	if w := httptest.NewRecorder(); true {
		a.HandleAccount(w, httptest.NewRequest("GET", "/api/account/password", nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET: %d", w.Code)
		}
	}
}

func TestWrongOldPasswordIsRateLimited(t *testing.T) {
	a, _ := accountAuth(t)
	for i := 0; i < maxFails; i++ {
		account(a, "/api/account/password", `{"old":"salah","new":"password-baru-123"}`)
	}
	if w := account(a, "/api/account/password", `{"old":"rahasia-benar","new":"password-baru-123"}`); w.Code != http.StatusTooManyRequests {
		t.Fatalf("got %d, want 429", w.Code)
	}
}

func TestLogoutOthers(t *testing.T) {
	a, _ := accountAuth(t)
	hash := string(a.hash)
	old := a.Sign(time.Now().Add(time.Hour))
	revoked := a.Revoked()
	w := account(a, "/api/account/logout-others", ``)
	if w.Code != 200 {
		t.Fatalf("logout-others: %d", w.Code)
	}
	if a.Valid(old, time.Now()) || !a.Valid(newCookie(t, w), time.Now()) {
		t.Error("old cookie must die, new one must work")
	}
	select {
	case <-revoked:
	default:
		t.Error("open terminals were not told to disconnect")
	}
	if string(a.hash) != hash {
		t.Error("password changed")
	}
}
