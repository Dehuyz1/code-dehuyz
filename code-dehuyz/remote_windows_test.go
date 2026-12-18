package main

import (
	"regexp"
	"testing"
)

func TestRandomPassword(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		p := randomPassword()
		if !regexp.MustCompile(`^[a-hjkmnp-z1-9]{4}(-[a-hjkmnp-z1-9]{4}){3}$`).MatchString(p) || len([]rune(p)) < minPassword {
			t.Fatalf("bad password %q", p)
		}
		if seen[p] {
			t.Fatalf("repeated %q", p)
		}
		seen[p] = true
	}
}
