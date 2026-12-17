//go:build !windows

package main

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func readProc(name string) string {
	b, _ := os.ReadFile("/proc/" + name)
	return string(b)
}

func readSystem(out *systemJSON) {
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
}
