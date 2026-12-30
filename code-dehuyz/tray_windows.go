package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The tray icon shows that the server runs even with no window open: click it to open the app,
// right-click for the menu.

const (
	wmTray                                             = 0x8000 + 1 // WM_APP+1: our icon's mouse events
	trayOpen, trayQuit, trayUpdate, trayAuto, trayInfo = 1, 2, 3, 4, 5
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")
	procRegClass      = user32.NewProc("RegisterClassExW")
	procCreateWindow  = user32.NewProc("CreateWindowExW")
	procDefWindow     = user32.NewProc("DefWindowProcW")
	procGetMessage    = user32.NewProc("GetMessageW")
	procDispatch      = user32.NewProc("DispatchMessageW")
	procRegMessage    = user32.NewProc("RegisterWindowMessageW")
	procLoadImage     = user32.NewProc("LoadImageW")
	procCreateMenu    = user32.NewProc("CreatePopupMenu")
	procAppendMenu    = user32.NewProc("AppendMenuW")
	procTrackMenu     = user32.NewProc("TrackPopupMenu")
	procDestroyMenu   = user32.NewProc("DestroyMenu")
	procSetForeground = user32.NewProc("SetForegroundWindow")
	procCursorPos     = user32.NewProc("GetCursorPos")
)

type notifyIconData struct { // NOTIFYICONDATAW
	size           uint32
	hwnd           uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	infoTitle      [64]uint16
	infoFlags      uint32
	guid           windows.GUID
	balloonIcon    uintptr
}

type wndClassEx struct { // WNDCLASSEXW
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type point struct{ x, y int32 }

type winMsg struct { // MSG
	hwnd           uintptr
	message        uint32
	wparam, lparam uintptr
	time           uint32
	pt             point
	private        uint32
}

type tray struct {
	icon     notifyIconData
	active   func() int // running sessions
	open     func()
	quit     func()
	update   func() int // downloaded version waiting to be installed, or 0
	install  func()
	recreate uint32 // Explorer restarted and lost every icon
}

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// quitQuestion is what to ask before "Keluar" when n sessions run; "" means just quit.
func quitQuestion(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("Masih ada %d sesi aktif. Keluar akan menutup semuanya.\n\nTetap keluar?", n)
}

// run shows the icon and handles its events until the process ends. It needs its own thread.
func (t *tray) run() {
	runtime.LockOSThread()
	ico := filepath.Join(dataDir(), "dehuyz.ico")
	if err := os.WriteFile(ico, appIcon, 0o644); err != nil {
		log.Printf("tray: %v", err)
		return
	}
	class := u16("dehuyz-tray")
	wc := wndClassEx{proc: syscall.NewCallback(t.event), className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		log.Printf("tray: class: %v", err)
		return
	}
	// a normal hidden window, not a message-only one: those never get TaskbarCreated
	hwnd, _, err := procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		log.Printf("tray: window: %v", err)
		return
	}
	r, _, _ := procRegMessage.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	t.recreate = uint32(r)
	const imageIcon, loadFromFile = 1, 0x10
	size, _, _ := user32.NewProc("GetSystemMetrics").Call(49) // SM_CXSMICON
	hico, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(u16(ico))), imageIcon, size, size, loadFromFile)
	t.icon = notifyIconData{hwnd: hwnd, id: 1, flags: 0x1 | 0x2 | 0x4, msg: wmTray, icon: hico} // NIF_MESSAGE|ICON|TIP
	t.icon.size = uint32(unsafe.Sizeof(t.icon))
	copy(t.icon.tip[:], windows.StringToUTF16("dehuyz sedang berjalan"))
	t.add()
	t.greet()
	var m winMsg
	for {
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		procDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (t *tray) add() bool {
	r, _, err := procNotifyIcon.Call(0, uintptr(unsafe.Pointer(&t.icon))) // NIM_ADD
	if r == 0 {
		log.Printf("tray: icon: %v", err)
	}
	return r != 0
}

// remove takes the icon away at once; otherwise a dead one stays until the mouse passes over it.
func (t *tray) remove() { procNotifyIcon.Call(2, uintptr(unsafe.Pointer(&t.icon))) } // NIM_DELETE

// greet says once where to find the app, because Windows hides new icons behind the ^ arrow.
func (t *tray) greet() {
	mark := filepath.Join(dataDir(), "tray-greeted")
	if _, err := os.Stat(mark); err == nil {
		return
	}
	os.WriteFile(mark, nil, 0o600)
	n := t.icon
	n.flags, n.infoFlags = 0x10, 0x1 // NIF_INFO, NIIF_INFO
	copy(n.infoTitle[:], windows.StringToUTF16("dehuyz sedang berjalan"))
	copy(n.info[:], windows.StringToUTF16("Jendela boleh ditutup, sesi tetap jalan. Klik ikon ini untuk membukanya lagi."))
	procNotifyIcon.Call(1, uintptr(unsafe.Pointer(&n))) // NIM_MODIFY
}

func (t *tray) event(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	switch {
	case msg == wmTray && lparam == 0x202: // WM_LBUTTONUP
		go t.open()
	case msg == wmTray && lparam == 0x205: // WM_RBUTTONUP
		t.menu(hwnd)
	case msg == t.recreate && msg != 0:
		t.add()
	default:
		r, _, _ := procDefWindow.Call(hwnd, uintptr(msg), wparam, lparam)
		return r
	}
	return 0
}

func (t *tray) menu(hwnd uintptr) {
	n := t.active()
	m, _, _ := procCreateMenu.Call()
	defer procDestroyMenu.Call(m)
	item := func(flags, id uintptr, s string) {
		procAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(u16(s))))
	}
	item(0x1, 0, fmt.Sprintf("%d sesi aktif", n)) // MF_GRAYED
	item(0x800, 0, "")                            // MF_SEPARATOR
	item(0, trayOpen, "Buka dehuyz")
	if t.update() != 0 {
		item(0, trayUpdate, "Pasang versi baru")
	}
	var on uintptr
	if autostart() {
		on = 0x8 // MF_CHECKED
	}
	item(on, trayAuto, "Nyalakan bersama Windows")
	item(0, trayInfo, "Salin info masalah")
	item(0x800, 0, "")
	item(0, trayQuit, "Keluar")
	var p point
	procCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	procSetForeground.Call(hwnd)                                                          // or the menu would not close on a click elsewhere
	cmd, _, _ := procTrackMenu.Call(m, 0x100|0x2, uintptr(p.x), uintptr(p.y), 0, hwnd, 0) // TPM_RETURNCMD|RIGHTBUTTON
	switch cmd {
	case trayOpen:
		go t.open()
	case trayUpdate:
		go func() {
			n := t.active()
			if n == 0 || box(fmt.Sprintf("Masih ada %d sesi aktif. Memasang versi baru akan menutup semuanya.\n\nPasang sekarang?", n), 0x04|0x30) == 6 {
				t.install()
			}
		}()
	case trayAuto:
		if err := setAutostart(!autostart()); err != nil {
			log.Printf("autostart: %v", err)
		}
	case trayInfo:
		go func() {
			if err := copyText(troubleInfo()); err != nil {
				box("Gagal menyalin: "+err.Error(), 0x10) // MB_ICONERROR
				return
			}
			box("Info masalah sudah disalin.\n\nTempel (Ctrl+V) di chat ke orang yang memberimu aplikasi ini. Isinya versi aplikasi, versi Windows, dan catatan error; tidak ada password atau isi percakapan.", 0x40) // MB_ICONINFORMATION
		}()
	case trayQuit:
		go func() { // a box here would block the icon's own thread
			if q := quitQuestion(t.active()); q == "" || box(q, 0x04|0x30) == 6 { // MB_YESNO|MB_ICONWARNING
				t.quit()
			}
		}()
	}
}
