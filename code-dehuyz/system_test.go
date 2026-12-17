//go:build !windows

package main

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestParseMeminfo(t *testing.T) {
	total, avail := parseMeminfo("MemTotal:        8000000 kB\nMemFree:  100 kB\nMemAvailable:    6000000 kB\n")
	if total != 8000000*1024 || avail != 6000000*1024 {
		t.Fatalf("got %d %d", total, avail)
	}
}

func TestCPUBusy(t *testing.T) {
	// cpu user nice system idle iowait irq softirq steal
	a := cpuTimes("cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 1 2 3")
	b := cpuTimes("cpu  150 0 150 900 0 0 0 0 0 0\n")
	if got := cpuBusy(a, b); got != 50 {
		t.Fatalf("busy %v, want 50", got)
	}
	if got := cpuBusy(a, a); got != 0 {
		t.Fatalf("no ticks: %v", got)
	}
}

func TestSystemEndpoint(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	s, _ := testServer(t)
	w := httptest.NewRecorder()
	s.handleSystem(w, httptest.NewRequest("GET", "/api/system", nil))
	var r systemJSON
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
		t.Fatalf("code %d body %s", w.Code, w.Body)
	}
	if r.Cores < 1 || r.CPU < 0 || r.CPU > 100 || r.MemTotal == 0 || r.MemUsed > r.MemTotal ||
		r.DiskTotal == 0 || r.DiskUsed > r.DiskTotal || r.Uptime <= 0 || r.Host == "" {
		t.Fatalf("implausible: %+v", r)
	}
}
