package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	maxUpload   = 20 << 20
	pasteMaxAge = 7 * 24 * time.Hour
)

var imageExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20) // + room for multipart headers
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "expected multipart form", http.StatusBadRequest)
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "missing file field", http.StatusBadRequest)
			}
			return
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, maxUpload+1))
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) || len(data) > maxUpload {
			http.Error(w, "file too large (max 20 MB)", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		ext, ok := imageExt[http.DetectContentType(data)]
		if !ok {
			http.Error(w, "only png, jpeg, webp or gif images", http.StatusUnsupportedMediaType)
			return
		}
		if err := os.MkdirAll(s.cfg.PasteDir, 0o700); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		b := make([]byte, 16)
		rand.Read(b)
		path := filepath.Join(s.cfg.PasteDir, hex.EncodeToString(b)+ext)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]string{"path": path})
		return
	}
}

func cleanupPaste(dir string, now time.Time) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && now.Sub(info.ModTime()) > pasteMaxAge {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
