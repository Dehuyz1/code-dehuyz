package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookieName = "cd_session"
	cookieTTL  = 30 * 24 * time.Hour
	maxFails   = 10
	failWindow = 15 * time.Minute
)

type Auth struct {
	keyMu   sync.RWMutex // guards hash, secret, revoked; they change on password change / logout-others
	hash    []byte
	secret  []byte
	revoked chan struct{} // closed when every issued cookie is invalidated
	cfgPath string        // where hash and secret are persisted; "" = memory only

	insecure  bool
	failDelay time.Duration

	mu    sync.Mutex
	fails map[string][]time.Time
}

func NewAuth(c *Config) *Auth {
	return &Auth{
		hash:      []byte(c.PasswordHash),
		secret:    []byte(c.Secret),
		revoked:   make(chan struct{}),
		insecure:  c.Insecure,
		failDelay: time.Second,
		fails:     map[string][]time.Time{},
	}
}

func (a *Auth) mac(exp string) string {
	a.keyMu.RLock()
	defer a.keyMu.RUnlock()
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(exp))
	return hex.EncodeToString(m.Sum(nil))
}

// Sign returns "<unix-exp>.<hex hmac>".
func (a *Auth) Sign(exp time.Time) string {
	e := strconv.FormatInt(exp.Unix(), 10)
	return e + "." + a.mac(e)
}

func (a *Auth) Valid(cookie string, now time.Time) bool {
	e, sig, ok := strings.Cut(cookie, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(e, 10, 64)
	if err != nil || now.Unix() >= exp {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(a.mac(e)))
}

func (a *Auth) authed(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && a.Valid(c.Value, time.Now())
}

func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /auth and /api/local/ check their own one-time token or local key (launch.go)
		if r.URL.Path == "/login" || r.URL.Path == "/login.css" || r.URL.Path == "/icon.png" || r.URL.Path == "/auth" || strings.HasPrefix(r.URL.Path, "/api/local/") || a.authed(r) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// tooMany prunes old failures and reports whether ip is locked out.
func (a *Auth) tooMany(ip string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	keep := a.fails[ip][:0]
	for _, t := range a.fails[ip] {
		if now.Sub(t) < failWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(a.fails, ip)
	} else {
		a.fails[ip] = keep
	}
	return len(keep) >= maxFails
}

func (a *Auth) fail(ip string, now time.Time) {
	a.mu.Lock()
	a.fails[ip] = append(a.fails[ip], now)
	a.mu.Unlock()
}

// loginHTML is set by main from the embedded web/login.html; "{{ERR}}" marks the error slot.
var loginHTML = []byte("<form method=post><input type=password name=password>{{ERR}}</form>")

func renderLogin(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write([]byte(strings.Replace(string(loginHTML), "{{ERR}}", msg, 1)))
}

func (a *Auth) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		renderLogin(w, http.StatusOK, "")
		return
	}
	ip, now := clientIP(r), time.Now()
	if a.tooMany(ip, now) {
		renderLogin(w, http.StatusTooManyRequests, `<p class="err">Terlalu banyak percobaan. Coba lagi 15 menit lagi.</p>`)
		return
	}
	if !a.checkPassword(r.PostFormValue("password")) {
		a.fail(ip, now)
		time.Sleep(a.failDelay)
		renderLogin(w, http.StatusUnauthorized, `<p class="err">Password salah.</p>`)
		return
	}
	a.setCookie(w, r, now)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *Auth) setCookie(w http.ResponseWriter, r *http.Request, now time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: a.Sign(now.Add(cookieTTL)), Path: "/",
		MaxAge: int(cookieTTL.Seconds()), HttpOnly: true, Secure: !a.insecure || r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func (a *Auth) checkPassword(pw string) bool {
	a.keyMu.RLock()
	h := a.hash
	a.keyMu.RUnlock()
	return bcrypt.CompareHashAndPassword(h, []byte(pw)) == nil
}
