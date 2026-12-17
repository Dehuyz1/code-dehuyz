package main

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// The terminal is already a root shell, so browsing is not limited to project folders;
// these handlers only require absolute paths and the login in front of /api/.

type fsEntry struct {
	Name  string    `json:"name"`
	Dir   bool      `json:"dir"`
	Size  int64     `json:"size"`
	Mtime time.Time `json:"mtime"`
}

func absDir(p string) (string, bool) {
	if !filepath.IsAbs(p) {
		return "", false
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	return p, err == nil && st.IsDir()
}

func (s *Server) handleFsList(w http.ResponseWriter, r *http.Request) {
	dir, ok := absDir(r.URL.Query().Get("path"))
	if !ok {
		http.Error(w, "folder tidak ditemukan", http.StatusBadRequest)
		return
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	entries := []fsEntry{}
	for _, de := range des {
		info, err := de.Info()
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		if info.Mode()&os.ModeSymlink != 0 { // follow symlinks for the dir flag
			if st, err := os.Stat(filepath.Join(dir, de.Name())); err == nil {
				isDir = st.IsDir()
			}
		}
		e := fsEntry{Name: de.Name(), Dir: isDir, Mtime: info.ModTime()}
		if !isDir {
			e.Size = info.Size()
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	writeJSON(w, map[string]any{"path": dir, "parent": filepath.Dir(dir), "entries": entries})
}

func (s *Server) handleFsDownload(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if !filepath.IsAbs(p) {
		http.Error(w, "path harus absolut", http.StatusBadRequest)
		return
	}
	f, err := os.Open(filepath.Clean(p))
	if err != nil {
		http.Error(w, "file tidak ditemukan", http.StatusBadRequest)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.Error(w, "bukan file", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": st.Name()}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f) // handles Range for resumable downloads
}

func (s *Server) handleFsMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct{ Path, Name string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	dir, ok := absDir(req.Path)
	name := strings.TrimSpace(req.Name)
	if !ok || !validName(name) {
		http.Error(w, "nama folder tidak valid", http.StatusBadRequest)
		return
	}
	p := filepath.Join(dir, name)
	if err := os.Mkdir(p, 0o755); err != nil {
		msg := "gagal membuat folder"
		if os.IsExist(err) {
			msg = "folder sudah ada"
		}
		http.Error(w, msg, http.StatusConflict)
		return
	}
	writeJSON(w, map[string]string{"path": p})
}

// validName accepts a single path element: no separators, no "." or "..".
// On Windows "\\" is a separator too and ":" would write an alternate data stream.
func validName(name string) bool {
	bad := "/\x00"
	if runtime.GOOS == "windows" {
		bad += `\:`
	}
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, bad)
}

// shortcut: Cloudflare's free plan caps request bodies at 100 MB anyway; raise both together.
const maxFsUpload = 100 << 20

// handleFsUpload stores the raw request body as dir/name. An existing file is never
// overwritten: the upload gets "name (1).ext", "name (2).ext", ...
func (s *Server) handleFsUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir, ok := absDir(r.URL.Query().Get("dir"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !ok || !validName(name) {
		http.Error(w, "folder atau nama file tidak valid", http.StatusBadRequest)
		return
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		http.Error(w, "tidak bisa menulis ke folder ini", http.StatusForbidden)
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, http.MaxBytesReader(w, r.Body, maxFsUpload))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		http.Error(w, "upload gagal: "+err.Error(), http.StatusBadRequest)
		return
	}
	os.Chmod(tmp.Name(), 0o644)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		p := filepath.Join(dir, name)
		if i > 0 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		// Link fails if p exists, so a concurrent file is never clobbered.
		if err := os.Link(tmp.Name(), p); err == nil {
			writeJSON(w, map[string]string{"path": p})
			return
		} else if !os.IsExist(err) {
			http.Error(w, "gagal menyimpan file", http.StatusInternalServerError)
			return
		}
	}
	http.Error(w, "terlalu banyak file dengan nama sama", http.StatusConflict)
}
