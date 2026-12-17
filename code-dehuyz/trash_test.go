//go:build !windows

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trashList(s *Server) []trashItem {
	w := httptest.NewRecorder()
	s.handleTrashList(w, httptest.NewRequest("GET", "/api/trash", nil))
	var items []trashItem
	json.Unmarshal(w.Body.Bytes(), &items)
	return items
}

func restore(s *Server, key string) int {
	w := httptest.NewRecorder()
	s.handleTrashRestore(w, httptest.NewRequest("POST", "/api/trash/restore", strings.NewReader(`{"key":"`+key+`"}`)))
	return w.Code
}

// trashedApp registers the test project, writes one claude session with a tool-output folder and trashes it.
func trashedApp(t *testing.T) (s *Server, dir string) {
	s, root := testServer(t)
	s.cfg.ProjectsFile = filepath.Join(t.TempDir(), "projects.json")
	app := filepath.Join(root, "app")
	dir = filepath.Join(s.claudeRoot, ClaudeDirName(app))
	os.MkdirAll(filepath.Join(dir, "aaaa-1111"), 0o700)
	os.WriteFile(filepath.Join(dir, "aaaa-1111.jsonl"), []byte(`{"type":"user","message":{"content":"ping"}}`+"\n"), 0o600)
	if w := trashSession(s, `{"project":"`+app+`","agent":"claude","id":"aaaa-1111"}`); w.Code != http.StatusNoContent {
		t.Fatalf("trash: %d %s", w.Code, w.Body)
	}
	return s, dir
}

func TestTrashListAndRestore(t *testing.T) {
	s, dir := trashedApp(t)
	items := trashList(s)
	if len(items) != 1 || items[0].ID != "aaaa-1111" || items[0].Title != "ping" || items[0].Agent != "claude" || items[0].Name != "app" {
		t.Fatalf("list = %+v", items)
	}
	if d := time.Until(items[0].Expires); d < 23*time.Hour || d > 24*time.Hour {
		t.Errorf("expires in %v, want ~24h", d)
	}
	if code := restore(s, items[0].Key); code != http.StatusNoContent {
		t.Fatalf("restore: %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "aaaa-1111.jsonl")); err != nil {
		t.Error("transcript not restored")
	}
	if st, err := os.Stat(filepath.Join(dir, "aaaa-1111")); err != nil || !st.IsDir() {
		t.Error("tool-output folder not restored")
	}
	if len(trashList(s)) != 0 {
		t.Error("restored item still in trash")
	}
	if code := restore(s, items[0].Key); code != http.StatusNotFound {
		t.Errorf("second restore: %d", code)
	}
}

func TestTrashRestoreRefuses(t *testing.T) {
	s, dir := trashedApp(t)
	key := trashList(s)[0].Key
	for _, bad := range []string{"../x", "", "20260101-000000.000000/../.."} {
		if code := restore(s, bad); code != http.StatusBadRequest {
			t.Errorf("key %q: %d", bad, code)
		}
	}
	os.WriteFile(filepath.Join(dir, "aaaa-1111.jsonl"), []byte("baru"), 0o600) // same id written again meanwhile
	if code := restore(s, key); code != http.StatusConflict {
		t.Errorf("restore over existing file: %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "aaaa-1111.jsonl")); string(b) != "baru" {
		t.Error("existing transcript overwritten")
	}
}

func TestPurgeTrash(t *testing.T) {
	s, _ := trashedApp(t)
	trash := filepath.Join(filepath.Dir(s.cfg.ProjectsFile), "trash")
	legacy := filepath.Join(trash, "20200101-000000.000000") // trashed before meta.json existed
	os.MkdirAll(legacy, 0o700)
	old := time.Now().Add(-25 * time.Hour)
	os.Chtimes(legacy, old, old)

	s.purgeTrash(time.Now())
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Error("old legacy entry kept")
	}
	if len(trashList(s)) != 1 {
		t.Fatal("fresh entry purged")
	}
	s.purgeTrash(time.Now().Add(25 * time.Hour))
	if len(trashList(s)) != 0 {
		t.Error("expired entry kept")
	}
	if m, _ := filepath.Glob(filepath.Join(trash, "*")); len(m) != 0 {
		t.Errorf("trash not empty: %v", m)
	}
}
