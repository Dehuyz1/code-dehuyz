package main

import (
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type systemJSON struct {
	Host      string     `json:"host"`
	Uptime    float64    `json:"uptime"` // seconds
	Cores     int        `json:"cores"`
	CPU       float64    `json:"cpu"`  // % busy over a short sample
	Load      [3]float64 `json:"load"` // 1/5/15 min
	MemTotal  uint64     `json:"mem_total"`
	MemUsed   uint64     `json:"mem_used"` // total - available
	DiskTotal uint64     `json:"disk_total"`
	DiskUsed  uint64     `json:"disk_used"`
	Sessions  int        `json:"sessions"` // live tmux agent sessions
}

func readProc(name string) string {
	b, _ := os.ReadFile("/proc/" + name)
	return string(b)
}

// parseMeminfo returns MemTotal and MemAvailable in bytes.
func parseMeminfo(s string) (total, avail uint64) {
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			avail = n * 1024
		}
	}
	return
}

// cpuTimes returns (idle, total) jiffies from the aggregate "cpu" line of /proc/stat.
func cpuTimes(stat string) [2]uint64 {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	var idle, total uint64
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		if i >= 8 { // guest and guest_nice are already counted in user/nice
			break
		}
		total += n
		if i == 3 || i == 4 { // idle, iowait
			idle += n
		}
	}
	return [2]uint64{idle, total}
}

func cpuBusy(a, b [2]uint64) float64 {
	dt := b[1] - a[1]
	if dt == 0 {
		return 0
	}
	return float64(dt-(b[0]-a[0])) * 100 / float64(dt)
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	var out systemJSON
	out.Host, _ = os.Hostname()
	out.Cores = runtime.NumCPU()
	a := cpuTimes(readProc("stat"))
	time.Sleep(250 * time.Millisecond)
	out.CPU = cpuBusy(a, cpuTimes(readProc("stat")))
	if f := strings.Fields(readProc("loadavg")); len(f) >= 3 {
		for i := range out.Load {
			out.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	if f := strings.Fields(readProc("uptime")); len(f) > 0 {
		out.Uptime, _ = strconv.ParseFloat(f[0], 64)
	}
	total, avail := parseMeminfo(readProc("meminfo"))
	out.MemTotal, out.MemUsed = total, total-min(avail, total)
	var st syscall.Statfs_t
	if syscall.Statfs("/", &st) == nil {
		out.DiskTotal = st.Blocks * uint64(st.Bsize)
		out.DiskUsed = out.DiskTotal - st.Bavail*uint64(st.Bsize)
	}
	if ls, err := s.tm.List(); err == nil {
		out.Sessions = len(ls)
	}
	writeJSON(w, out)
}
