package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemTimes   = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStat = kernel32.NewProc("GlobalMemoryStatusEx")
)

type memoryStatusEx struct {
	Length, MemoryLoad                        uint32
	TotalPhys, AvailPhys, TotalPageFile       uint64
	AvailPageFile, TotalVirtual, AvailVirtual uint64
	AvailExtendedVirtual                      uint64
}

// winCPU returns (idle, total) in 100ns ticks; kernel time already includes idle time.
func winCPU() [2]uint64 {
	var idle, kernel, user windows.Filetime
	procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	ft := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	return [2]uint64{ft(idle), ft(kernel) + ft(user)}
}

// readSystem fills what Windows has; there is no load average.
func readSystem(out *systemJSON) {
	a := winCPU()
	time.Sleep(250 * time.Millisecond)
	out.CPU = cpuBusy(a, winCPU())
	out.Uptime = windows.DurationSinceBoot().Seconds()
	m := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	if r, _, _ := procGlobalMemoryStat.Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		out.MemTotal, out.MemUsed = m.TotalPhys, m.TotalPhys-m.AvailPhys
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(`C:\`), &free, &total, &totalFree) == nil {
		out.DiskTotal, out.DiskUsed = total, total-free
	}
}
