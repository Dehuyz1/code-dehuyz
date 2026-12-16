package main

import (
	"encoding/json"
	"regexp"
	"testing"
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
