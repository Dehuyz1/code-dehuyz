package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// handleTerm bridges a WebSocket to `tmux attach` in a PTY.
// Binary frames carry raw terminal bytes both ways; text frames are control JSON.
func (s *Server) handleTerm(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != s.cfg.Origin {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	name := r.URL.Query().Get("tmux")
	if s.liveByName(name) == nil {
		http.Error(w, "no such session", http.StatusNotFound)
		return
	}
	// Take the revoke signal first, then re-check the cookie: a logout that lands between the
	// middleware's check and here is then caught by one or the other.
	var revoked <-chan struct{}
	if s.auth != nil {
		revoked = s.auth.Revoked()
		if !s.auth.authed(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	// Origin was checked against config above; behind Caddy the Host header is the public one anyway.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	cmd := s.tm.AttachCmd(name)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		c.Close(websocket.StatusInternalError, "attach failed")
		return
	}
	defer func() {
		cmd.Process.Kill() // only the attach client; the tmux session keeps running
		cmd.Wait()
		ptmx.Close()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if revoked != nil {
		go func() {
			select {
			case <-revoked: // password changed or other browsers logged out
				c.Close(websocket.StatusPolicyViolation, "logged out")
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	go func() {
		defer cancel()
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if c.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
					return
				}
			}
			if err != nil { // attach ended: session killed or agent exited
				c.Close(websocket.StatusNormalClosure, "session ended")
				return
			}
		}
	}()
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageBinary {
			ptmx.Write(data)
			continue
		}
		var m struct {
			T          string
			Cols, Rows uint16
		}
		if json.Unmarshal(data, &m) == nil && m.T == "resize" && m.Cols > 0 && m.Rows > 0 {
			pty.Setsize(ptmx, &pty.Winsize{Cols: m.Cols, Rows: m.Rows})
		}
	}
}
