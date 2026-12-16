package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fsTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "build", "bin"), 0o755)
	os.Mkdir(filepath.Join(root, "Alpha"), 0o755)
	os.WriteFile(filepath.Join(root, "build", "app.exe"), []byte("MZ-fake-exe-0123456789"), 0o644)
	os.WriteFile(filepath.Join(root, "readme.md"), []byte("hi"), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("x"), 0o644)
	return root
}

func get(h http.HandlerFunc, target string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestFsListDirsFirst(t *testing.T) {
	root := fsTree(t)
	s := &Server{cfg: &Config{}}
	w := get(s.handleFsList, "/api/fs/list?path="+url.QueryEscape(root))
	if w.Code != 200 {
		t.Fatalf("code %d %s", w.Code, w.Body)
	}
	var res struct {
		Path, Parent string
		Entries      []struct {
			Name string
			Dir  bool
			Size int64
		}
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	var names []string
	for _, e := range res.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "Alpha,build,.env,readme.md" {
		t.Fatalf("order = %v (dirs first, case-insensitive)", names)
	}
	if res.Path != root || res.Parent != filepath.Dir(root) || !res.Entries[0].Dir || res.Entries[3].Size != 2 {
		t.Fatalf("res = %+v", res)
	}
}

func TestFsListRejects(t *testing.T) {
	root := fsTree(t)
	s := &Server{cfg: &Config{}}
	for _, p := range []string{"relative", filepath.Join(root, "nope"), filepath.Join(root, "readme.md")} {
		if w := get(s.handleFsList, "/api/fs/list?path="+url.QueryEscape(p)); w.Code != http.StatusBadRequest {
			t.Errorf("%q: code %d", p, w.Code)
		}
	}
}

func TestFsDownload(t *testing.T) {
	root := fsTree(t)
	s := &Server{cfg: &Config{}}
	p := filepath.Join(root, "build", "app.exe")
	w := get(s.handleFsDownload, "/api/fs/download?path="+url.QueryEscape(p))
	if w.Code != 200 || w.Body.String() != "MZ-fake-exe-0123456789" {
		t.Fatalf("code %d body %q", w.Code, w.Body)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "app.exe") {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	// resumable downloads for big build artifacts
	w = get(s.handleFsDownload, "/api/fs/download?path="+url.QueryEscape(p), "Range", "bytes=3-")
	if w.Code != http.StatusPartialContent || w.Body.String() != "fake-exe-0123456789" {
		t.Fatalf("range: code %d body %q", w.Code, w.Body)
	}
	if w := get(s.handleFsDownload, "/api/fs/download?path="+url.QueryEscape(root)); w.Code != http.StatusBadRequest {
		t.Fatalf("directory download: code %d", w.Code)
	}
}

func TestFsMkdir(t *testing.T) {
	root := fsTree(t)
	s := &Server{cfg: &Config{}}
	post := func(body string) int {
		w := httptest.NewRecorder()
		s.handleFsMkdir(w, httptest.NewRequest("POST", "/api/fs/mkdir", strings.NewReader(body)))
		return w.Code
	}
	if c := post(`{"path":"` + root + `","name":"proyek-baru"}`); c != 200 {
		t.Fatalf("mkdir: %d", c)
	}
	if st, err := os.Stat(filepath.Join(root, "proyek-baru")); err != nil || !st.IsDir() {
		t.Fatal("folder not created")
	}
	for _, body := range []string{
		`{"path":"` + root + `","name":"proyek-baru"}`, // exists
		`{"path":"` + root + `","name":"../escape"}`,
		`{"path":"` + root + `","name":".."}`,
		`{"path":"` + root + `","name":""}`,
		`{"path":"relative","name":"x"}`,
	} {
		if c := post(body); c == 200 {
			t.Errorf("%s accepted", body)
		}
	}
}
