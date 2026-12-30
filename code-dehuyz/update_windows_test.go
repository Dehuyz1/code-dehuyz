package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func signed(key ed25519.PrivateKey, payload string) []byte {
	b, _ := json.Marshal(map[string]string{
		"payload": payload,
		"sig":     base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte("dehuyz-update\n"+payload))),
	})
	return b
}

func TestParseManifest(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	p64 := base64.StdEncoding.EncodeToString(pub)
	good := `{"version":7,"sha256":"ab","size":9}`
	if m, err := parseManifest(signed(key, good), p64); err != nil || m.Version != 7 || m.Size != 9 {
		t.Fatalf("good manifest: %+v %v", m, err)
	}
	changed, _ := json.Marshal(map[string]string{"payload": `{"version":8,"sha256":"ab","size":9}`,
		"sig": base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte("dehuyz-update\n"+good)))})
	for name, b := range map[string][]byte{
		"other key": signed(other, good), "changed payload": changed, "unsigned": []byte(good), "not json": []byte("<html>"),
		"too big": signed(key, fmt.Sprintf(`{"version":7,"size":%d}`, updateMax+1)), "no version": signed(key, `{"size":9}`),
	} {
		if _, err := parseManifest(b, p64); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A signed manifest with a swapped exe, an old version, or one that failed before must not be staged.
func TestCheckRefuses(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	exe, downloads := []byte("not the signed exe"), 0
	sum := sha256.Sum256([]byte("the signed one"))
	payload := func(v int) string {
		return fmt.Sprintf(`{"version":%d,"sha256":"%s","size":%d}`, v, hex.EncodeToString(sum[:]), len(exe))
	}
	offer := 5
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest/download/latest.json" {
			w.Write(signed(key, payload(offer)))
			return
		}
		downloads++
		w.Write(exe)
	}))
	defer srv.Close()
	defer func(a, b, c string) { updateURL, updateKey, version = a, b, c }(updateURL, updateKey, version)
	updateURL, updateKey, version = srv.URL, base64.StdEncoding.EncodeToString(pub), "5"
	u := &updater{dir: filepath.Join(t.TempDir(), "update")}
	if err := u.check(); err != nil || downloads != 0 {
		t.Errorf("same version: err %v, %d downloads", err, downloads)
	}
	offer = 6
	if err := u.check(); err == nil || u.pending() != 0 {
		t.Error("swapped exe was accepted")
	}
	os.MkdirAll(u.dir, 0o700)
	os.WriteFile(filepath.Join(u.dir, "failed"), []byte("6"), 0o600)
	downloads = 0
	if err := u.check(); err != nil || downloads != 0 {
		t.Errorf("failed version tried again: err %v, %d downloads", err, downloads)
	}
}
