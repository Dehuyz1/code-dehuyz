package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Session struct {
	Agent string    `json:"agent"`
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Mtime time.Time `json:"mtime"`
	Tmux  string    `json:"tmux"`
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// ClaudeDirName mirrors how Claude Code names its per-project folder.
func ClaudeDirName(projectPath string) string {
	return nonAlnum.ReplaceAllString(projectPath, "-")
}

const titleRunes = 60

func shortTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > titleRunes {
		return string(r[:titleRunes])
	}
	return s
}

// scanLines calls fn for each JSON line of a file (first 200 lines) until fn returns true.
func scanLines(path string, fn func(line []byte) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 10*1024*1024)
	for i := 0; i < 200 && sc.Scan(); i++ {
		if fn(sc.Bytes()) {
			return
		}
	}
}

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
		s := Session{Agent: "claude", ID: strings.TrimSuffix(filepath.Base(f), ".jsonl"), Mtime: st.ModTime()}
		scanLines(f, func(line []byte) bool {
			var l struct {
				Type    string
				IsMeta  bool
				Message struct{ Content json.RawMessage }
			}
			if json.Unmarshal(line, &l) != nil || l.Type != "user" || l.IsMeta {
				return false
			}
			t := strings.TrimSpace(messageText(l.Message.Content))
			if t == "" || strings.HasPrefix(t, "<") {
				return false
			}
			s.Title = shortTitle(t)
			return true
		})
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
		var cwd, title, firstUser string
		s := Session{Agent: "omp", Mtime: st.ModTime()}
		scanLines(f, func(line []byte) bool {
			var l struct {
				Type, Title, ID, Cwd string
				Message              struct {
					Role    string
					Content json.RawMessage
				}
			}
			if json.Unmarshal(line, &l) != nil {
				return false
			}
			switch {
			case l.Type == "title":
				title = l.Title
			case l.Type == "session":
				s.ID, cwd = l.ID, l.Cwd
			case l.Type == "message" && l.Message.Role == "user" && firstUser == "":
				firstUser = messageText(l.Message.Content)
			}
			return cwd != "" && (title != "" || firstUser != "")
		})
		if cwd == "" || s.ID == "" {
			continue
		}
		s.Title = shortTitle(title)
		if s.Title == "" {
			s.Title = shortTitle(firstUser)
		}
		out[cwd] = append(out[cwd], s)
	}
	return out
}

// ListProjects returns root itself plus its non-hidden subdirectories, sorted by name.
func ListProjects(root string) []string {
	out := []string{root}
	entries, _ := os.ReadDir(root)
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, filepath.Join(root, n))
	}
	return out
}
