package main

import (
	"net/http"
	"testing"
)

func TestOriginOK(t *testing.T) {
	c := &Config{Origin: "http://127.0.0.1:8170", Origins: []string{"https://dehuyz.tail7f8a7e.ts.net"}}
	for o, want := range map[string]bool{
		"http://127.0.0.1:8170":             true,
		"https://dehuyz.tail7f8a7e.ts.net":  true,
		"https://evil.example":              false,
		"":                                  false,
		"https://dehuyz.tail7f8a7e.ts.net.": false,
	} {
		if got := c.originOK(o); got != want {
			t.Errorf("originOK(%q) = %v, want %v", o, got, want)
		}
	}
}

func TestLocalPassword(t *testing.T) {
	a, _ := accountAuth(t)
	s := &Server{auth: a, cfg: &Config{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/local/password", s.handleLocalPassword)
	h := a.Middleware(mux)
	key := launchKey("00112233445566778899aabbccddeeff")
	if w := localReq(h, "/api/local/password", "salah", `{"password":"password-baru-123"}`); w.Code != http.StatusForbidden {
		t.Fatalf("wrong key: %d", w.Code)
	}
	if w := localReq(h, "/api/local/password", key, `{"password":"password-baru-123"}`, "X-Forwarded-For", "100.90.177.43"); w.Code != http.StatusForbidden {
		t.Fatalf("proxied (e.g. tailscale serve from the phone): %d", w.Code)
	}
	if w := localReq(h, "/api/local/password", key, `{"password":"pendek"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("short: %d", w.Code)
	}
	if w := localReq(h, "/api/local/password", key, `{"password":"password-baru-123"}`); w.Code != http.StatusNoContent {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if !a.checkPassword("password-baru-123") || a.checkPassword("rahasia-benar") {
		t.Fatal("password not replaced")
	}
}
