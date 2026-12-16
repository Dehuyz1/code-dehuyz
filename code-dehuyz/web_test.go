package main

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// app.js decodes data-key with JSON.parse('"' + key + '"'); \x escapes are not valid JSON.
func TestInputKeysDecode(t *testing.T) {
	html, err := webFiles.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Esc": "\x1b", "Tab": "\t", "↑": "\x1b[A", "↓": "\x1b[B", "^C": "\x03", "/": "/", "⏎": "\r"}
	ms := regexp.MustCompile(`data-key="([^"]*)"[^>]*>([^<]*)<`).FindAllStringSubmatch(string(html), -1)
	if len(ms) != len(want) {
		t.Fatalf("found %d keys, want %d", len(ms), len(want))
	}
	for _, m := range ms {
		var got string
		if err := json.Unmarshal([]byte(`"`+m[1]+`"`), &got); err != nil || got != want[m[2]] {
			t.Errorf("key %s: data-key %q decodes to %q (%v)", m[2], m[1], got, err)
		}
	}
}

// Cloudflare rewrites Cache-Control on .css/.js to a 4h browser TTL, so asset URLs
// must change whenever their content changes.
func TestVersionAssets(t *testing.T) {
	fsys := fstest.MapFS{"app.css": {Data: []byte("a{}")}, "vendor/x.js": {Data: []byte("1")}}
	in := []byte(`<link href="/app.css"><script src="/vendor/x.js"></script><a href="/missing.css">`)
	out := string(versionAssets(fsys, in))
	for _, want := range []string{`href="/app.css?v=`, `src="/vendor/x.js?v=`, `href="/missing.css"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	fsys["app.css"] = &fstest.MapFile{Data: []byte("b{}")}
	if string(versionAssets(fsys, in)) == out {
		t.Fatal("version did not change with content")
	}
}

func TestIndexServedWithVersionedAssets(t *testing.T) {
	webFS, _ := fs.Sub(webFiles, "web")
	rec := httptest.NewRecorder()
	staticHandler(webFS).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `/app.css?v=`) || !strings.Contains(body, `/app.js?v=`) {
		t.Fatalf("code %d, body lacks versioned assets", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control %q", cc)
	}
}
