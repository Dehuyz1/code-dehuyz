package main

import (
	"strings"
	"testing"
	"unsafe"
)

func TestTray(t *testing.T) {
	// Windows silently ignores the icon if this does not match NOTIFYICONDATAW on x64
	if n := unsafe.Sizeof(notifyIconData{}); n != 976 {
		t.Errorf("notifyIconData is %d bytes, want 976", n)
	}
	if n := unsafe.Sizeof(wndClassEx{}); n != 80 {
		t.Errorf("wndClassEx is %d bytes, want 80", n)
	}
	if quitQuestion(0) != "" || !strings.Contains(quitQuestion(3), "3 sesi aktif") {
		t.Error("must ask only when sessions run")
	}
}
