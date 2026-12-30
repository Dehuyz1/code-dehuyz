package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"sync"
	"time"
)

// Local (Windows) mode has no password: the `code` command proves it runs as this user by
// sending a key derived from the config secret (readable only by this user), and gets a
// one-time link that sets the normal login cookie. Websites can neither read the key nor
// use the cookie (SameSite=Strict), so another page cannot drive the local server.

const launchTTL = time.Minute

type launcher struct {
	ready   func(net.Listener)             // optional: runs once the server accepts connections
	stop    func()                         // shuts the server down (code stop)
	prep    func(agent, cmd string) string // optional: last changes to a session's command
	update  func() (current, ready int)    // optional: this version, and a downloaded one or 0
	install func()                         // installs the ready update now, closing every session
	missing func() []string                // optional: agents whose CLI is not installed yet
	mu      sync.Mutex
	tokens  map[string]time.Time
}

func launchKey(secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("local-launch"))
	return hex.EncodeToString(m.Sum(nil))
}

func newLauncher(stop func()) *launcher {
	return &launcher{stop: stop, tokens: map[string]time.Time{}}
}

// keyOK uses the current secret: "logout other browsers" rotates it, and the CLI reads the new one from config.
func (s *Server) keyOK(r *http.Request) bool {
	s.auth.keyMu.RLock()
	key := launchKey(string(s.auth.secret))
	s.auth.keyMu.RUnlock()
	return r.Method == http.MethodPost && hmac.Equal([]byte(r.Header.Get("X-Local-Key")), []byte(key))
}

// handleLaunch: POST {"open": "<folder>"} -> {"url": "/auth?t=..."}; the folder becomes a project.
func (s *Server) handleLaunch(w http.ResponseWriter, r *http.Request) {
	if !s.keyOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct{ Open string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if req.Open != "" {
		if err := s.projects.Add(req.Open); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	b := make([]byte, 32)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	now := time.Now()
	s.launch.mu.Lock()
	for t, exp := range s.launch.tokens {
		if now.After(exp) {
			delete(s.launch.tokens, t)
		}
	}
	s.launch.tokens[tok] = now.Add(launchTTL)
	s.launch.mu.Unlock()
	writeJSON(w, map[string]string{"url": "/auth?t=" + tok})
}

// handleAuthLink spends a one-time token and logs this browser in.
func (s *Server) handleAuthLink(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("t")
	s.launch.mu.Lock()
	exp, ok := s.launch.tokens[tok]
	delete(s.launch.tokens, tok)
	s.launch.mu.Unlock()
	now := time.Now()
	if !ok || now.After(exp) {
		http.Error(w, "Link sudah dipakai atau kedaluwarsa. Buka lagi aplikasinya di PC.", http.StatusForbidden)
		return
	}
	s.auth.setCookie(w, r, now)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleUpdate: POST installs the downloaded update now; the page asked about open sessions first.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.launch.update == nil {
		http.Error(w, "tidak ada update", http.StatusConflict)
		return
	}
	if _, ready := s.launch.update(); ready == 0 {
		http.Error(w, "tidak ada update", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go s.launch.install()
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if !s.keyOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go s.launch.stop()
}
