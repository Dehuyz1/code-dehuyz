package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func testAuth(t *testing.T, insecure bool) *Auth {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte("rahasia-benar"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	a := NewAuth(&Config{PasswordHash: string(h), Secret: "00112233445566778899aabbccddeeff", Insecure: insecure})
	a.failDelay = 0
	return a
}

func TestCookieValid(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	if !a.Valid(a.Sign(now.Add(time.Hour)), now) {
		t.Fatal("fresh cookie should be valid")
	}
}

func TestCookieExpired(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	if a.Valid(a.Sign(now.Add(-time.Second)), now) {
		t.Fatal("expired cookie must be invalid")
	}
}

func TestCookieTampered(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	c := []byte(a.Sign(now.Add(time.Hour)))
	last := len(c) - 1
	if c[last] == '0' {
		c[last] = '1'
	} else {
		c[last] = '0'
	}
	if a.Valid(string(c), now) {
		t.Fatal("tampered signature must be invalid")
	}
	// extending the expiry without re-signing must fail too
	parts := strings.SplitN(a.Sign(now.Add(time.Hour)), ".", 2)
	if a.Valid("9999999999."+parts[1], now) {
		t.Fatal("changed expiry must be invalid")
	}
}

func TestCookieMissingOrGarbage(t *testing.T) {
	a := testAuth(t, false)
	for _, c := range []string{"", "abc", "1.2.3", ".", "x.y"} {
		if a.Valid(c, time.Now()) {
			t.Fatalf("%q must be invalid", c)
		}
	}
}

func postLogin(a *Auth, pw, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/login", strings.NewReader(url.Values{"password": {pw}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("CF-Connecting-IP", ip)
	w := httptest.NewRecorder()
	a.HandleLogin(w, r)
	return w
}

func TestLoginRateLimit(t *testing.T) {
	a := testAuth(t, false)
	for i := 0; i < 10; i++ {
		if w := postLogin(a, "salah", "1.1.1.1"); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d want 401", i+1, w.Code)
		}
	}
	if w := postLogin(a, "rahasia-benar", "1.1.1.1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt: got %d want 429", w.Code)
	}
	if w := postLogin(a, "rahasia-benar", "2.2.2.2"); w.Code != http.StatusSeeOther {
		t.Fatalf("other IP: got %d want 303", w.Code)
	}
}

func TestLoginSuccessSetsCookie(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		a := testAuth(t, insecure)
		w := postLogin(a, "rahasia-benar", "3.3.3.3")
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
			t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
		}
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Name != "cd_session" {
			t.Fatalf("cookies: %v", cs)
		}
		c := cs[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure == insecure {
			t.Fatalf("cookie flags wrong: %+v", c)
		}
		if !a.Valid(c.Value, time.Now()) || a.Valid(c.Value, time.Now().Add(31*24*time.Hour)) {
			t.Fatal("cookie should last 30 days")
		}
	}
}

func TestMiddlewareBlocks(t *testing.T) {
	a := testAuth(t, false)
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	h := a.Middleware(ok)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/projects", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("api without cookie: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Fatalf("page without cookie: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if w.Code != 200 {
		t.Fatalf("/login must be exempt: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/api/projects", nil)
	r.AddCookie(&http.Cookie{Name: "cd_session", Value: a.Sign(time.Now().Add(time.Hour))})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("api with cookie: %d", w.Code)
	}
}
