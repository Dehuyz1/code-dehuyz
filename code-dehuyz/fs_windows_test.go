package main

import "testing"

func TestValidNameWindows(t *testing.T) {
	for name, want := range map[string]bool{"app.exe": true, `..\x`: false, `a\b`: false, "f:stream": false, "a/b": false} {
		if got := validName(name); got != want {
			t.Errorf("validName(%q) = %v, want %v", name, got, want)
		}
	}
}
