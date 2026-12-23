package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestLANHandler(t *testing.T) {
	var gotIP string
	h := lanHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { gotIP = clientIP(r) }))
	for path, want := range map[string]int{"/login": 200, "/api/projects": 200, "/auth": 403, "/api/local/launch": 403, "/api/local/stop": 403} {
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("CF-Connecting-IP", "6.6.6.6") // spoofed to dodge the login lockout
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: code %d, want %d", path, w.Code, want)
		}
	}
	if gotIP != "192.168.1.9" {
		t.Errorf("client ip %q taken from a spoofed header", gotIP)
	}
}

func TestSameOriginTLS(t *testing.T) {
	r := httptest.NewRequest("GET", "/ws/term", nil)
	r.Host = "192.168.1.5:8443"
	r.Header.Set("Origin", "https://192.168.1.5:8443")
	if sameOriginTLS(r) {
		t.Error("plain http request accepted")
	}
	r.TLS = &tls.ConnectionState{}
	if !sameOriginTLS(r) {
		t.Error("own page refused")
	}
	r.Header.Set("Origin", "https://evil.example")
	if sameOriginTLS(r) {
		t.Error("foreign page accepted")
	}
}

func TestLANCertIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lan.pem")
	a, err := lanCert(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := lanCert(path)
	if err != nil || string(a.Certificate[0]) != string(b.Certificate[0]) {
		t.Fatalf("certificate changed between starts: %v", err)
	}
	s := httptest.NewUnstartedServer(http.NotFoundHandler())
	s.TLS = &tls.Config{Certificates: []tls.Certificate{b}}
	s.StartTLS()
	defer s.Close()
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	if resp, err := c.Get(s.URL); err != nil || resp.StatusCode != 404 {
		t.Fatalf("tls: %v", err)
	}
}

func TestCookieSecureOverTLS(t *testing.T) {
	a := NewAuth(&Config{Secret: "00112233445566778899aabbccddeeff", Insecure: true})
	r := httptest.NewRequest("GET", "/", nil)
	r.TLS = &tls.ConnectionState{}
	w := httptest.NewRecorder()
	a.setCookie(w, r, time.Now())
	if !w.Result().Cookies()[0].Secure {
		t.Error("cookie sent over TLS must be Secure")
	}
}
