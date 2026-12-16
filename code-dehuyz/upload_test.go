package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 64)...)

func uploadReq(t *testing.T, name string, body []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(body)
	mw.Close()
	r := httptest.NewRequest("POST", "/api/upload", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}

func doUpload(t *testing.T, dir, name string, body []byte) (*httptest.ResponseRecorder, string) {
	t.Helper()
	w := httptest.NewRecorder()
	(&Server{cfg: &Config{PasteDir: dir}}).handleUpload(w, uploadReq(t, name, body))
	var res struct{ Path string }
	json.Unmarshal(w.Body.Bytes(), &res)
	return w, res.Path
}

func TestUploadPNG(t *testing.T) {
	dir := t.TempDir()
	w, p := doUpload(t, dir, "shot.png", pngBytes)
	if w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body)
	}
	if filepath.Dir(p) != dir || !regexp.MustCompile(`^[0-9a-f]{32}\.png$`).MatchString(filepath.Base(p)) {
		t.Fatalf("path %q", p)
	}
	if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, pngBytes) {
		t.Fatalf("stored file wrong: %v", err)
	}
}

func TestUploadRejectsText(t *testing.T) {
	w, _ := doUpload(t, t.TempDir(), "x.png", []byte("#!/bin/sh\nrm -rf /\n"))
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("code %d", w.Code)
	}
}

func TestUploadIgnoresClientName(t *testing.T) {
	dir := t.TempDir()
	w, p := doUpload(t, dir, "../../x.png", pngBytes)
	if w.Code != 200 || filepath.Dir(p) != dir {
		t.Fatalf("code %d path %q", w.Code, p)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "..", "x.png")); err == nil {
		t.Fatal("file written outside paste dir")
	}
}

func TestUploadTooBig(t *testing.T) {
	big := append(append([]byte{}, pngBytes...), make([]byte, maxUpload+1)...)
	w, _ := doUpload(t, t.TempDir(), "big.png", big)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("code %d", w.Code)
	}
}

func TestCleanupOld(t *testing.T) {
	dir := t.TempDir()
	old, fresh := filepath.Join(dir, "old.png"), filepath.Join(dir, "fresh.png")
	os.WriteFile(old, pngBytes, 0o600)
	os.WriteFile(fresh, pngBytes, 0o600)
	os.Chtimes(old, time.Now().Add(-8*24*time.Hour), time.Now().Add(-8*24*time.Hour))
	os.Chtimes(fresh, time.Now().Add(-24*time.Hour), time.Now().Add(-24*time.Hour))
	cleanupPaste(dir, time.Now())
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old file kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh file removed")
	}
}
