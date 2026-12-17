//go:build !windows

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestTermEcho(t *testing.T) {
	s, root := testServer(t)
	s.cfg.Origin = "http://example.test"
	if err := s.tm.Start("claude-echo", root, "cat", root, "claude", "x"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(s.handleTerm))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/term?tmux=claude-echo"

	// wrong Origin is refused
	if _, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.test"}}}); err == nil {
		t.Fatal("foreign origin accepted")
	}

	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.cfg.Origin}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	c.Write(ctx, websocket.MessageText, []byte(`{"t":"resize","cols":100,"rows":30}`))
	c.Write(ctx, websocket.MessageBinary, []byte("halo-dari-test\r"))
	var got strings.Builder
	for !strings.Contains(got.String(), "halo-dari-test") {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v; got so far %q", err, got.String())
		}
		got.Write(b)
	}
}

func TestTermUnknownSession(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.Origin = "http://example.test"
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/ws/term?tmux=nope", nil)
	r.Header.Set("Origin", s.cfg.Origin)
	s.handleTerm(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("code %d", w.Code)
	}
}

// "Keluarkan browser lain" must also cut terminals that are already open.
func TestTermClosedOnRevoke(t *testing.T) {
	s, root := testServer(t)
	s.cfg.Origin = "http://example.test"
	s.auth = testAuth(t, false)
	if err := s.tm.Start("claude-rev", root, "cat", root, "claude", "x"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(s.handleTerm))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/term?tmux=claude-rev",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.cfg.Origin}, "Cookie": {cookieName + "=" + s.auth.Sign(time.Now().Add(time.Hour))}}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := s.auth.rotate(nil); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("want policy-violation close, got %v", err)
			}
			return
		}
	}
}
