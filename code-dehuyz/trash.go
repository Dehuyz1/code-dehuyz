package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const trashTTL = 24 * time.Hour

var validTrashKey = regexp.MustCompile(`^\d{8}-\d{6}\.\d{6}$`)

// trashMeta is written as meta.json next to the moved files so the entry can be listed and restored.
type trashMeta struct {
	Project, Agent, ID, Title string
	Trashed                   time.Time
	Files                     []string // original paths, moved into the entry dir under their base name
}

type trashItem struct {
	Key     string    `json:"key"`
	Project string    `json:"project"`
	Name    string    `json:"name"`
	Agent   string    `json:"agent"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Expires time.Time `json:"expires"`
}

func (s *Server) trashDir() string { return filepath.Join(filepath.Dir(s.cfg.ProjectsFile), "trash") }

func readTrashMeta(dir string) (m trashMeta, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return m, err
}

// handleTrash moves a closed session's transcript (and Claude's same-named tool-output
// folder) into <data dir>/trash/<timestamp>/; it can be restored until purgeTrash deletes it.
func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct{ Project, Agent, ID string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if s.cfg.Agent(req.Agent) == nil || !s.projects.Has(req.Project) || !validID.MatchString(req.ID) {
		http.Error(w, "project, agent atau id tidak valid", http.StatusBadRequest)
		return
	}
	live, _ := s.tm.List()
	for _, l := range live {
		if l.Agent == req.Agent && l.SID == req.ID {
			http.Error(w, "sesi masih jalan; tutup dulu", http.StatusConflict)
			return
		}
	}
	var omp map[string][]Session
	if s.cfg.Agent(req.Agent).Sessions == "omp" {
		omp = ReadOmp(s.ompRoot)
	}
	var file, title string
	for _, ses := range s.readSessions(req.Project, omp) {
		if ses.Agent == req.Agent && ses.ID == req.ID {
			file, title = ses.file, ses.Title
		}
	}
	if file == "" {
		http.Error(w, "sesi tidak ditemukan", http.StatusNotFound)
		return
	}
	now := time.Now()
	dst := filepath.Join(s.trashDir(), now.Format("20060102-150405.000000"))
	if err := os.MkdirAll(dst, 0o700); err != nil {
		http.Error(w, "gagal membuat folder sampah", http.StatusInternalServerError)
		return
	}
	if err := os.Rename(file, filepath.Join(dst, filepath.Base(file))); err != nil {
		http.Error(w, "gagal memindahkan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	meta := trashMeta{Project: req.Project, Agent: req.Agent, ID: req.ID, Title: title, Trashed: now, Files: []string{file}}
	if extra := strings.TrimSuffix(file, ".jsonl"); s.cfg.Agent(req.Agent).Sessions == "claude" {
		if st, err := os.Stat(extra); err == nil && st.IsDir() && os.Rename(extra, filepath.Join(dst, filepath.Base(extra))) == nil {
			meta.Files = append(meta.Files, extra)
		}
	}
	// without meta.json the entry can't be restored, but purgeTrash still expires it by mtime
	if b, err := json.Marshal(meta); err == nil {
		os.WriteFile(filepath.Join(dst, "meta.json"), b, 0o600)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTrashList(w http.ResponseWriter, r *http.Request) {
	entries, _ := os.ReadDir(s.trashDir())
	items := []trashItem{}
	for _, e := range entries {
		m, err := readTrashMeta(filepath.Join(s.trashDir(), e.Name()))
		if err != nil {
			continue
		}
		items = append(items, trashItem{Key: e.Name(), Project: m.Project, Name: filepath.Base(m.Project),
			Agent: m.Agent, ID: m.ID, Title: m.Title, Expires: m.Trashed.Add(trashTTL)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Expires.After(items[j].Expires) })
	writeJSON(w, items)
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct{ Key string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) != nil || !validTrashKey.MatchString(req.Key) {
		http.Error(w, "key tidak valid", http.StatusBadRequest)
		return
	}
	dir := filepath.Join(s.trashDir(), req.Key)
	m, err := readTrashMeta(dir)
	if err != nil {
		http.Error(w, "tidak ada di sampah", http.StatusNotFound)
		return
	}
	for _, f := range m.Files {
		if _, err := os.Lstat(f); err == nil {
			http.Error(w, "sesi dengan id yang sama sudah ada", http.StatusConflict)
			return
		}
	}
	for _, f := range m.Files {
		os.MkdirAll(filepath.Dir(f), 0o700)
		if err := os.Rename(filepath.Join(dir, filepath.Base(f)), f); err != nil {
			http.Error(w, "gagal memulihkan: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	os.RemoveAll(dir)
	w.WriteHeader(http.StatusNoContent)
}

// purgeTrash permanently deletes entries older than trashTTL; entries without meta.json go by mtime.
func (s *Server) purgeTrash(now time.Time) {
	entries, _ := os.ReadDir(s.trashDir())
	for _, e := range entries {
		dir := filepath.Join(s.trashDir(), e.Name())
		at := time.Time{}
		if m, err := readTrashMeta(dir); err == nil {
			at = m.Trashed
		} else if info, err := e.Info(); err == nil {
			at = info.ModTime()
		}
		if now.Sub(at) > trashTTL {
			os.RemoveAll(dir)
		}
	}
}
