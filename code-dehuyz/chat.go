package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Agents in different sessions talk by typing into each other's terminal: `<cli> sessions`
// lists the running sessions and `<cli> send <name> <text>` pastes a message, with a header
// saying who sent it and how to reply, into that session and presses Enter.
// Only processes on this machine can do it: the key is derived from the config secret
// (readable only by the server's user) and requests that came through the reverse proxy are refused.

const sendMax = 64 << 10

// sendSettle lets the agent take in the pasted text before Enter arrives.
const sendSettle = 300 * time.Millisecond

// everything below space except tab and newline; ESC could end the paste early and inject keys
var ctrlChars = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f]`)

type liveInfo struct {
	Name    string `json:"name"`
	Agent   string `json:"agent"`
	Project string `json:"project"`
	Title   string `json:"title"`
}

// cliName is how agents call this binary: "code" on Windows, "code-dehuyz" on the VPS.
func cliName() string {
	exe, _ := os.Executable()
	return strings.TrimSuffix(filepath.Base(exe), ".exe")
}

func (s *Server) localOK(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	proxied := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("CF-Connecting-IP") != ""
	return ip != nil && ip.IsLoopback() && !proxied && s.keyOK(r)
}

func (s *Server) liveSessions() []liveInfo {
	out := []liveInfo{}
	for _, p := range s.listProjects().Projects {
		for _, ses := range p.Sessions {
			if ses.Tmux != "" {
				out = append(out, liveInfo{Name: ses.Tmux, Agent: ses.Agent, Project: p.Name, Title: ses.Title})
			}
		}
	}
	return out
}

func (s *Server) handleLocalSessions(w http.ResponseWriter, r *http.Request) {
	if !s.localOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	writeJSON(w, s.liveSessions())
}

func (s *Server) handleLocalSend(w http.ResponseWriter, r *http.Request) {
	if !s.localOK(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct{ To, From, Text string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, sendMax)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(ctrlChars.ReplaceAllString(strings.ReplaceAll(req.Text, "\r\n", "\n"), ""))
	if text == "" {
		http.Error(w, "pesan kosong", http.StatusBadRequest)
		return
	}
	var to, from *liveInfo
	all := s.liveSessions()
	for i := range all {
		switch all[i].Name {
		case req.To:
			to = &all[i]
		case req.From:
			from = &all[i]
		}
	}
	if to == nil {
		http.Error(w, "tidak ada sesi aktif bernama "+req.To+"; lihat: "+cliName()+" sessions", http.StatusNotFound)
		return
	}
	head := "[pesan dari luar sesi]"
	if from != nil {
		head = fmt.Sprintf("[pesan dari sesi %q (%s, %s) di project %s — balas: %s send %s \"<teks>\" — balas hanya bila perlu]",
			from.Title, from.Name, from.Agent, from.Project, cliName(), from.Name)
	}
	if err := s.tm.Send(to.Name, head+"\n"+text); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runChatCLI implements `sessions` and `send` against the server at base.
func runChatCLI(args []string, base, secret string) error {
	call := func(path string, body any) ([]byte, error) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", base+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Local-Key", launchKey(secret))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("server tidak jalan? %w", err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		if res.StatusCode >= 300 {
			return nil, errors.New(strings.TrimSpace(string(out)))
		}
		return out, nil
	}
	me := os.Getenv("CODEDECK_SESSION")
	switch {
	case args[0] == "sessions":
		b, err := call("/api/local/sessions", nil)
		if err != nil {
			return err
		}
		var ls []liveInfo
		json.Unmarshal(b, &ls)
		for _, l := range ls {
			mark := ""
			if l.Name == me {
				mark = "  (sesi ini)"
			}
			fmt.Printf("%s\t%s\t%s\t%s%s\n", l.Name, l.Agent, l.Project, l.Title, mark)
		}
		return nil
	case args[0] == "send" && len(args) >= 3:
		text := strings.Join(args[2:], " ")
		if text == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, sendMax))
			if err != nil {
				return err
			}
			text = string(b)
		}
		_, err := call("/api/local/send", map[string]string{"to": args[1], "from": me, "text": text})
		if err == nil {
			fmt.Println("terkirim ke", args[1])
		}
		return err
	}
	return fmt.Errorf("pakai: %[1]s sessions | %[1]s send <nama-sesi> <teks...> (teks \"-\" = baca stdin)", cliName())
}
