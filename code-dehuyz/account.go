package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const minPassword = 10

// Revoked is closed when every issued cookie is invalidated; open terminals watch it.
func (a *Auth) Revoked() <-chan struct{} {
	a.keyMu.RLock()
	defer a.keyMu.RUnlock()
	return a.revoked
}

// rotate replaces the cookie secret (and the password hash when newHash != nil), which
// logs out every browser. The config file is written first so memory never runs ahead of disk.
func (a *Auth) rotate(newHash []byte) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	secret := []byte(hex.EncodeToString(b))
	a.keyMu.Lock()
	defer a.keyMu.Unlock()
	hash := a.hash
	if newHash != nil {
		hash = newHash
	}
	if err := a.persist(hash, secret); err != nil {
		return err
	}
	a.hash, a.secret = hash, secret
	close(a.revoked)
	a.revoked = make(chan struct{})
	return nil
}

// persist rewrites password_hash and secret in the config file, keeping every other key.
func (a *Auth) persist(hash, secret []byte) error {
	if a.cfgPath == "" {
		return nil
	}
	b, err := os.ReadFile(a.cfgPath)
	if err != nil {
		return err
	}
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(b, &cfg); err != nil {
		return errors.New("config tidak bisa dibaca: " + err.Error())
	}
	cfg["password_hash"], _ = json.Marshal(string(hash))
	cfg["secret"], _ = json.Marshal(string(secret))
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.cfgPath + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.cfgPath)
}

// HandleAccount serves POST /api/account/password {old,new} and POST /api/account/logout-others.
// Both log out every other browser and hand this one a fresh cookie.
func (a *Auth) HandleAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var newHash []byte
	switch r.URL.Path {
	case "/api/account/password":
		var req struct{ Old, New string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		ip, now := clientIP(r), time.Now()
		if a.tooMany(ip, now) {
			http.Error(w, "terlalu banyak percobaan, coba lagi 15 menit lagi", http.StatusTooManyRequests)
			return
		}
		if !a.checkPassword(req.Old) {
			a.fail(ip, now)
			time.Sleep(a.failDelay)
			http.Error(w, "password lama salah", http.StatusForbidden)
			return
		}
		if len([]rune(req.New)) < minPassword {
			http.Error(w, "password baru minimal 10 karakter", http.StatusBadRequest)
			return
		}
		h, err := bcrypt.GenerateFromPassword([]byte(req.New), bcrypt.DefaultCost)
		if err != nil { // e.g. longer than bcrypt's 72-byte limit
			http.Error(w, "password baru tidak bisa dipakai: "+err.Error(), http.StatusBadRequest)
			return
		}
		newHash = h
	case "/api/account/logout-others":
	default:
		http.NotFound(w, r)
		return
	}
	if err := a.rotate(newHash); err != nil {
		http.Error(w, "gagal menyimpan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	a.setCookie(w, r, time.Now())
	writeJSON(w, map[string]bool{"ok": true})
}

// handleLocalPassword serves POST /api/local/password {"password"} for `code password`:
// local mode has no known password, so only a command on this machine may set one.
func (s *Server) handleLocalPassword(w http.ResponseWriter, r *http.Request) {
	if !s.localOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct{ Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if len([]rune(req.Password)) < minPassword {
		http.Error(w, "password minimal 10 karakter", http.StatusBadRequest)
		return
	}
	h, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "password tidak bisa dipakai: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.auth.rotate(h); err != nil {
		http.Error(w, "gagal menyimpan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
