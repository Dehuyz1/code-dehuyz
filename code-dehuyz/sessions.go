package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Session struct {
	Agent string    `json:"agent"`
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Mtime time.Time `json:"mtime"`
	Tmux  string    `json:"tmux"`
	file  string    // transcript path on disk
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// ClaudeDirName mirrors how Claude Code names its per-project folder.
func ClaudeDirName(projectPath string) string {
	return nonAlnum.ReplaceAllString(projectPath, "-")
}

const titleRunes = 60

func shortTitle(s string) string {
	if strings.HasPrefix(s, "[pesan dari ") { // header added by chat between sessions (chat.go)
		_, s, _ = strings.Cut(s, "\n")
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > titleRunes {
		return string(r[:titleRunes])
	}
	return s
}

// Transcripts are append-only, so each file is parsed once and then only from where the
// previous refresh stopped: a /rename can land anywhere in a long chat and must still show.
type transcriptMeta struct{ ID, Cwd, First, Title string }

type scanState struct {
	off  int64 // bytes of complete lines already parsed
	meta transcriptMeta
}

// shortcut: entries of deleted transcripts stay in memory (a few dozen bytes each) until restart.
var scanCache = struct {
	sync.Mutex
	m map[string]*scanState
}{m: map[string]*scanState{}}

// scanNew passes each complete line added since the last call to fn and returns the updated meta.
func scanNew(path string, size int64, fn func(line []byte, m *transcriptMeta)) transcriptMeta {
	scanCache.Lock()
	defer scanCache.Unlock()
	st := scanCache.m[path]
	if st == nil || size < st.off { // new, or rewritten shorter
		st = &scanState{}
		scanCache.m[path] = st
	}
	if size == st.off {
		return st.meta
	}
	f, err := os.Open(path)
	if err != nil {
		return st.meta
	}
	defer f.Close()
	if _, err := f.Seek(st.off, io.SeekStart); err != nil {
		return st.meta
	}
	r := bufio.NewReaderSize(f, 256*1024)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil { // EOF, or a line still being written: picked up next time
			return st.meta
		}
		st.off += int64(len(line))
		fn(line, &st.meta)
	}
}

func hasType(line []byte, typ string) bool { return bytes.Contains(line, []byte(`"type":"`+typ+`"`)) }

// messageText extracts plain text from a string or [{type:"text",text:...}] content.
func messageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				return p.Text
			}
		}
	}
	return ""
}

func ReadClaude(claudeRoot, projectPath string) []Session {
	dir := filepath.Join(claudeRoot, ClaudeDirName(projectPath))
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	var out []Session
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		s := Session{Agent: "claude", ID: strings.TrimSuffix(filepath.Base(f), ".jsonl"), Mtime: st.ModTime(), file: f}
		m := scanNew(f, st.Size(), func(line []byte, m *transcriptMeta) {
			if hasType(line, "custom-title") { // written by /rename; the last one wins
				var l struct{ Type, CustomTitle string }
				if json.Unmarshal(line, &l) == nil && l.Type == "custom-title" && l.CustomTitle != "" {
					m.Title = l.CustomTitle
				}
				return
			}
			if m.First != "" || !hasType(line, "user") {
				return
			}
			var l struct {
				Type    string
				IsMeta  bool
				Message struct{ Content json.RawMessage }
			}
			if json.Unmarshal(line, &l) != nil || l.Type != "user" || l.IsMeta {
				return
			}
			if t := strings.TrimSpace(messageText(l.Message.Content)); t != "" && !strings.HasPrefix(t, "<") {
				m.First = t
			}
		})
		s.Title = shortTitle(m.Title)
		if s.Title == "" {
			s.Title = shortTitle(m.First)
		}
		out = append(out, s)
	}
	return out
}

// ReadOmp returns omp sessions grouped by their working directory.
func ReadOmp(ompRoot string) map[string][]Session {
	files, _ := filepath.Glob(filepath.Join(ompRoot, "*", "*.jsonl"))
	out := map[string][]Session{}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		s := Session{Agent: "omp", Mtime: st.ModTime(), file: f}
		m := scanNew(f, st.Size(), func(line []byte, m *transcriptMeta) {
			isMsg := hasType(line, "message")
			if !hasType(line, "title") && !hasType(line, "title_change") && !hasType(line, "session") && !(isMsg && m.First == "") {
				return
			}
			var l struct {
				Type, Title, ID, Cwd string
				Message              struct {
					Role    string
					Content json.RawMessage
				}
			}
			if json.Unmarshal(line, &l) != nil {
				return
			}
			switch {
			// later titles (renames) win; omp 19.8+ appends title_change and rewrites line 1 in place
			case (l.Type == "title" || l.Type == "title_change") && l.Title != "":
				m.Title = l.Title
			case l.Type == "session":
				m.ID, m.Cwd = l.ID, l.Cwd
			case l.Type == "message" && l.Message.Role == "user" && m.First == "":
				m.First = messageText(l.Message.Content)
			}
		})
		if m.Cwd == "" || m.ID == "" {
			continue
		}
		s.ID, s.Title = m.ID, shortTitle(m.Title)
		if s.Title == "" {
			s.Title = shortTitle(m.First)
		}
		cwd := m.Cwd
		out[cwd] = append(out[cwd], s)
	}
	return out
}

// ReadAgy returns Antigravity CLI conversations grouped by working directory. agy keeps each
// conversation in conversations/<id>.db (SQLite); its prompt log history.jsonl links ids to
// folders, first prompts and /rename commands, so no SQLite reader is needed. A missing .db means deleted/trashed.
func ReadAgy(root string) map[string][]Session {
	f, err := os.Open(filepath.Join(root, "history.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	type conv struct{ cwd, first, title string }
	convs := map[string]*conv{}
	// shortcut: the whole prompt log is parsed on every refresh (a few KB per hundred prompts); cache by offset like scanNew if it grows to MBs.
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var l struct {
			Display, Workspace, ConversationID, Type string
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.ConversationID == "" || l.Workspace == "" {
			continue
		}
		c := convs[l.ConversationID]
		if c == nil {
			c = &conv{cwd: l.Workspace}
			convs[l.ConversationID] = c
		}
		if l.Type != "slash_command" {
			if c.first == "" {
				c.first = l.Display
			}
		} else if name, ok := strings.CutPrefix(l.Display, "/rename "); ok && strings.TrimSpace(name) != "" {
			c.title = name // later renames win
		}
	}
	out := map[string][]Session{}
	for id, c := range convs {
		db := filepath.Join(root, "conversations", id+".db")
		st, err := os.Stat(db)
		if err != nil {
			continue
		}
		title := c.title
		if strings.TrimSpace(title) == "" {
			title = c.first
		}
		out[c.cwd] = append(out[c.cwd], Session{Agent: "agy", ID: id, Title: shortTitle(title), Mtime: st.ModTime(), file: db})
	}
	return out
}
