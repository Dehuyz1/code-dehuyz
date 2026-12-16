package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// handleTrash moves a closed session's transcript (and Claude's same-named tool-output
// folder) into <data dir>/trash/<timestamp>/, so it leaves the list but can be restored by hand.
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
	var file string
	for _, ses := range s.readSessions(req.Project, omp) {
		if ses.Agent == req.Agent && ses.ID == req.ID {
			file = ses.file
		}
	}
	if file == "" {
		http.Error(w, "sesi tidak ditemukan", http.StatusNotFound)
		return
	}
	dst := filepath.Join(filepath.Dir(s.cfg.ProjectsFile), "trash", time.Now().Format("20060102-150405.000000"))
	if err := os.MkdirAll(dst, 0o700); err != nil {
		http.Error(w, "gagal membuat folder sampah", http.StatusInternalServerError)
		return
	}
	if err := os.Rename(file, filepath.Join(dst, filepath.Base(file))); err != nil {
		http.Error(w, "gagal memindahkan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if extra := strings.TrimSuffix(file, ".jsonl"); s.cfg.Agent(req.Agent).Sessions == "claude" {
		if st, err := os.Stat(extra); err == nil && st.IsDir() {
			os.Rename(extra, filepath.Join(dst, filepath.Base(extra)))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
