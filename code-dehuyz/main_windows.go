package main

// Windows local mode: `dehuyz [folder]` starts a background server on 127.0.0.1 (if needed),
// adds the folder as a project and opens it in a Chrome/Edge app window.
// Built with -H windowsgui so Explorer's "Buka di code" flashes no console window.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	localAddr = "127.0.0.1:8170"
	appName   = "code-dehuyz"
	menuLabel = "Buka di dehuyz"
	exeName   = "dehuyz.exe" // not "code": that is VS Code's command
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procMessageBox  = user32.NewProc("MessageBoxW")
	procSendTimeout = user32.NewProc("SendMessageTimeoutW")
	procAttachCons  = kernel32.NewProc("AttachConsole")
	hasConsole      bool
)

func main() {
	// sharp dialogs, menu and tray icon on scaled displays; missing before Windows 10 1703
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	}
	hasConsole = attachParentConsole()
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	var err error
	switch cmd {
	case "serve":
		err = runServer()
	case "version":
		fmt.Println(version)
	case "stop":
		err = stopServer()
	case "install":
		err = install()
	case "uninstall":
		err = uninstall()
	case "sessions", "send":
		var cfg *Config
		if cfg, _, err = loadLocalConfig(); err == nil {
			err = runChatCLI(args, "http://"+localAddr, cfg.Secret)
		}
	case "password":
		var cfg *Config
		if cfg, _, err = loadLocalConfig(); err == nil {
			err = setPassword(cfg)
		}
	case "help", "-h", "--help", "/?":
		say(strings.ReplaceAll("Pakai:\n  {cli} [folder]    buka folder (default: folder sekarang)\n  {cli} stop        matikan server lokal (semua sesi ikut berhenti)\n  {cli} install     pasang: shortcut, PATH dan menu klik kanan Explorer\n  {cli} uninstall   lepas shortcut, PATH dan menu Explorer\n  {cli} sessions    daftar sesi aktif\n  {cli} send <sesi> <teks>   kirim pesan ke sesi aktif (teks \"-\" = dari stdin)\n  {cli} password    buat password login (untuk buka dari HP)\n", "{cli}", cliName()))
	case "":
		if hasConsole {
			err = openFolder(".")
			break
		}
		// double-clicked: offer to install, then open without turning the exe's folder into a project
		var moved bool
		if moved, err = offerInstall(); err == nil && !moved {
			err = openApp("")
		}
	default:
		err = openFolder(cmd)
	}
	if err != nil {
		fail(err)
	}
}

// attachParentConsole lets a GUI-subsystem exe print into the pwsh/cmd window that started it.
func attachParentConsole() bool {
	// already redirected (an agent capturing `code sessions`): keep writing there
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 {
		if t, _ := windows.GetFileType(h); t == windows.FILE_TYPE_PIPE || t == windows.FILE_TYPE_DISK {
			return true
		}
	}
	if r, _, _ := procAttachCons.Call(uintptr(^uint32(0))); r == 0 { // ATTACH_PARENT_PROCESS
		return false
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	return true
}

func say(msg string) {
	if hasConsole {
		fmt.Print("\n" + msg)
		return
	}
	box(msg, 0x40) // MB_ICONINFORMATION
}

func fail(err error) {
	if hasConsole {
		fmt.Fprintf(os.Stderr, "\n%s: %v\n", cliName(), err)
	} else {
		box(err.Error(), 0x10) // MB_ICONERROR
	}
	os.Exit(1)
}

func box(msg string, flags uintptr) uintptr {
	t, _ := windows.UTF16PtrFromString("dehuyz")
	m, _ := windows.UTF16PtrFromString(msg)
	r, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r
}

func dataDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), appName) }

// loadLocalConfig creates the config on first run. Its secret is the only credential, so it
// lives in %LOCALAPPDATA%, which only this Windows user can read.
func loadLocalConfig() (*Config, string, error) {
	path := filepath.Join(dataDir(), "config.json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		home, _ := os.UserHomeDir()
		b := make([]byte, 32)
		rand.Read(b)
		pw := make([]byte, 32)
		rand.Read(pw)
		// no password login in local mode: the hash is of a random value nobody knows
		h, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(pw)), bcrypt.DefaultCost)
		if err != nil {
			return nil, "", err
		}
		cfg := Config{
			Listen: localAddr, Origin: "http://" + localAddr, Insecure: true,
			ProjectsRoot: home, ProjectsFile: filepath.Join(dataDir(), "projects.json"),
			PasteDir:     filepath.Join(os.TempDir(), appName+"-paste"),
			PasswordHash: string(h), Secret: hex.EncodeToString(b),
			Agents: []Agent{
				// new PCs start with permission prompts on; skipping them is a checkbox in "opsi…"
				{Name: "claude", New: "claude", Resume: "claude --resume {id}", Sessions: "claude", Flags: []string{"--chrome", "--dangerously-skip-permissions"}},
				{Name: "omp", New: "omp", Resume: "omp --resume {id}", Sessions: "omp"},
				{Name: "agy", New: "agy", Resume: "agy --conversation {id}", Sessions: "agy", Flags: []string{"--dangerously-skip-permissions"}},
			},
		}
		data, _ := json.MarshalIndent(cfg, "", "  ")
		if err := os.MkdirAll(dataDir(), 0o700); err != nil {
			return nil, "", err
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return nil, "", err
		}
	}
	cfg, err := LoadConfig(path)
	return cfg, path, err
}

func runServer() error {
	cfg, path, err := loadLocalConfig()
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(dataDir(), "server.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0o600)
	if err == nil {
		log.SetOutput(logf)
	}
	shell := findPwsh(exec.LookPath, os.Getenv("ProgramFiles"))
	if shell == "" {
		if shell, err = exec.LookPath("powershell.exe"); err != nil {
			return errors.New("PowerShell tidak ditemukan")
		}
	}
	auth := NewAuth(cfg)
	auth.cfgPath = path
	// the agent command goes through PowerShell so npm .ps1/.cmd shims (claude) resolve like in a terminal
	// Bypass: a fresh Windows blocks the .ps1 shims npm makes for the agents
	mux := NewConMux(shell, "-NoLogo", "-ExecutionPolicy", "Bypass", "-Command")
	t := &tray{
		active: func() int { ls, _ := mux.List(); return len(ls) },
		open: func() {
			if err := openApp(""); err != nil {
				box(err.Error(), 0x10) // MB_ICONERROR
			}
		},
	}
	t.quit = func() {
		log.Print("stopped")
		t.remove()
		os.Exit(0) // the jobs close with the process and take every agent with them
	}
	l := newLauncher(t.quit)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u := &updater{exe: exe, dir: filepath.Join(dataDir(), "update"), mux: mux, addr: cfg.Listen}
	l.ready = func(ln net.Listener) {
		u.stop = func() { ln.Close(); t.remove() }
		if myVersion() > 0 && !cfg.NoUpdate {
			go u.loop()
		}
		t.run()
	}
	l.update = func() (int, int) { return myVersion(), u.pending() }
	l.install = func() {
		if err := u.apply(true); err != nil {
			log.Printf("update: %v", err)
			box("Update gagal dipasang: "+err.Error(), 0x10) // MB_ICONERROR
		}
	}
	t.update, t.install = u.pending, l.install
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	l.missing = func() []string { return missingCLIs(cfg.Agents) }
	l.prep = func(agent, cmd string) string { return prepareAgent(home, agent, cmd) }
	err = serve(cfg, auth, mux, l)
	if errors.Is(err, net.ErrClosed) { // the updater closed the listener and ends this process itself
		select {}
	}
	return err
}

// realPath returns the folder with its on-disk letter case, so "d:\proj" and "D:\Proj"
// are one project and match Claude's transcript folder name.
func realPath(dir string) string {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return dir
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return dir
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || int(n) >= len(buf) {
		return dir
	}
	s := windows.UTF16ToString(buf[:n])
	if strings.HasPrefix(s, `\\?\UNC\`) {
		return `\\` + s[len(`\\?\UNC\`):]
	}
	return strings.TrimPrefix(s, `\\?\`)
}

func openFolder(arg string) error {
	dir, err := filepath.Abs(arg)
	if err != nil {
		return err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("folder tidak ditemukan: %s", dir)
	}
	if !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	return openApp(realPath(dir))
}

// openApp shows the app window, starting the server if needed; dir, if any, becomes a project.
func openApp(dir string) error {
	cfg, _, err := loadLocalConfig()
	if err != nil {
		return err
	}
	link, err := requestLaunch(cfg, dir)
	if err != nil && isConnRefused(err) {
		offerPwsh() // before the server starts, because it picks its shell then
		if err = startServer(); err != nil {
			return err
		}
		for i := 0; i < 100; i++ { // up to 10 s for the first start
			time.Sleep(100 * time.Millisecond)
			if link, err = requestLaunch(cfg, dir); err == nil || !isConnRefused(err) {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	return openAppWindow("http://" + cfg.Listen + link)
}

func isConnRefused(err error) bool { return errors.Is(err, syscall.Errno(10061)) } // WSAECONNREFUSED

func localPost(cfg *Config, path string, body []byte) (*http.Response, error) {
	req, _ := http.NewRequest("POST", "http://"+cfg.Listen+path, bytes.NewReader(body))
	req.Header.Set("X-Local-Key", launchKey(cfg.Secret))
	return (&http.Client{Timeout: 10 * time.Second}).Do(req)
}

func requestLaunch(cfg *Config, dir string) (string, error) {
	body, _ := json.Marshal(map[string]string{"open": dir})
	resp, err := localPost(cfg, "/api/local/launch", body)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("server menolak (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var r struct{ URL string }
	if err := json.Unmarshal(data, &r); err != nil || !strings.HasPrefix(r.URL, "/auth?t=") {
		return "", errors.New("jawaban server tidak dikenal; apakah port 8170 dipakai program lain?")
	}
	return r.URL, nil
}

// startServer runs `code serve` detached, so closing the terminal that typed `code` keeps it alive.
func startServer() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	p, err := spawnServer(exe)
	if err != nil {
		return err
	}
	return p.Release()
}

func spawnServer(exe string) (p *os.Process, err error) {
	const breakaway = 0x01000000 // CREATE_BREAKAWAY_FROM_JOB: survive terminals that kill their job on close
	for _, extra := range []uint32{breakaway, 0} {
		cmd := exec.Command(exe, "serve")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS | extra}
		if err = cmd.Start(); err == nil {
			return cmd.Process, nil
		}
	}
	return nil, err
}

func stopServer() error {
	cfg, _, err := loadLocalConfig()
	if err != nil {
		return err
	}
	resp, err := localPost(cfg, "/api/local/stop", nil)
	if err != nil {
		if isConnRefused(err) {
			say("Server lokal memang tidak jalan.\n")
			return nil
		}
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("server menolak stop (%d)", resp.StatusCode)
	}
	say("Server lokal dimatikan.\n")
	return nil
}

// openAppWindow prefers a Chrome/Edge app window (no tabs or address bar).
func openAppWindow(url string) error {
	pf, pf86, local := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")
	for _, b := range []string{
		filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(local, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(pf, `Microsoft\Edge\Application\msedge.exe`),
	} {
		if _, err := os.Stat(b); err == nil {
			return exec.Command(b, "--app="+url).Start()
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func installDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName) }

var menuKeys = []string{`Software\Classes\Directory\shell\` + appName, `Software\Classes\Directory\Background\shell\` + appName}

func install() error {
	dst, err := installFiles()
	if err != nil {
		return err
	}
	say("Terpasang di " + dst + "\n" +
		"- Shortcut dehuyz ada di Desktop dan Start Menu\n" +
		"- Terminal baru: dehuyz .\n" +
		"- Explorer: klik kanan folder > " + menuLabel + " (Windows 11: Show more options)\n" +
		"Kalau server lama masih jalan, jalankan `" + cliName() + " stop` dulu agar versi baru dipakai.\n")
	return nil
}

// installFiles copies this exe to installDir and adds PATH, the Explorer menu and shortcuts.
func installFiles() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := installedExe()
	if !strings.EqualFold(filepath.Clean(exe), dst) {
		if err := os.MkdirAll(installDir(), 0o755); err != nil {
			return "", err
		}
		// a running server locks code.exe, but Windows lets us rename it out of the way
		os.Remove(dst + ".old")
		os.Rename(dst, dst+".old")
		if err := copyFile(exe, dst); err != nil {
			return "", err
		}
	}
	if err := editUserPath(func(parts []string) []string {
		for _, p := range parts {
			if strings.EqualFold(filepath.Clean(p), installDir()) {
				return parts
			}
		}
		return append(parts, installDir())
	}); err != nil {
		return "", err
	}
	ico := filepath.Join(installDir(), "dehuyz.ico")
	if err := os.WriteFile(ico, appIcon, 0o644); err != nil {
		return "", err
	}
	for _, base := range menuKeys {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.SET_VALUE)
		if err != nil {
			return "", err
		}
		k.SetStringValue("", menuLabel)
		k.SetStringValue("Icon", ico)
		k.Close()
		c, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\command`, registry.SET_VALUE)
		if err != nil {
			return "", err
		}
		c.SetStringValue("", `"`+dst+`" "%V"`)
		c.Close()
	}
	if err := listInApps(dst, ico); err != nil {
		return "", err
	}
	return dst, shortcuts(dst, ico)
}

func uninstall() error {
	if !hasConsole && box("Lepas dehuyz dari PC ini?\n\nSesi yang sedang aktif akan ditutup.", 0x04|0x30) != 6 { // MB_YESNO|MB_ICONWARNING, IDYES
		return nil
	}
	if cfg, _, err := loadLocalConfig(); err == nil {
		if resp, err := localPost(cfg, "/api/local/stop", nil); err == nil {
			resp.Body.Close()
		}
	}
	setAutostart(false)
	registry.DeleteKey(registry.CURRENT_USER, appsKey)
	for _, base := range menuKeys {
		registry.DeleteKey(registry.CURRENT_USER, base+`\command`)
		registry.DeleteKey(registry.CURRENT_USER, base)
	}
	if err := editUserPath(func(parts []string) []string {
		keep := parts[:0]
		for _, p := range parts {
			if !strings.EqualFold(filepath.Clean(p), installDir()) {
				keep = append(keep, p)
			}
		}
		return keep
	}); err != nil {
		return err
	}
	if err := shortcuts("", ""); err != nil {
		return err
	}
	say("Shortcut, PATH dan menu Explorer sudah dilepas.\nFile program (" + installDir() + ") dan data (" + dataDir() + ") tidak dihapus.\n")
	return nil
}

// editUserPath rewrites HKCU\Environment\Path (keeping its value type) and tells Windows it changed.
func editUserPath(edit func([]string) []string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	old, typ, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	var parts []string
	for _, p := range strings.Split(old, ";") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	val := strings.Join(edit(parts), ";")
	if val == old {
		return nil
	}
	if typ == registry.SZ {
		err = k.SetStringValue("Path", val)
	} else {
		err = k.SetExpandStringValue("Path", val)
	}
	if err != nil {
		return err
	}
	env, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	// HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG: new terminals pick up the PATH
	procSendTimeout.Call(0xffff, 0x1A, 0, uintptr(unsafe.Pointer(env)), 2, 5000, uintptr(unsafe.Pointer(&res)))
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// setPassword sets the login password used from other devices (e.g. the phone over
// tailscale serve). A piped line is used as is; otherwise a random one is printed once.
// It never reads the keyboard: PowerShell does not wait for this GUI-subsystem exe.
func setPassword(cfg *Config) error {
	pw, generated := "", false
	if h, err := windows.GetStdHandle(windows.STD_INPUT_HANDLE); err == nil && h != 0 {
		if t, _ := windows.GetFileType(h); t == windows.FILE_TYPE_PIPE || t == windows.FILE_TYPE_DISK {
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			pw = strings.TrimRight(line, "\r\n")
		}
	}
	if pw == "" {
		pw, generated = randomPassword(), true
	}
	body, _ := json.Marshal(map[string]string{"password": pw})
	resp, err := localPost(cfg, "/api/local/password", body)
	if err != nil {
		if isConnRefused(err) {
			return errors.New("server lokal tidak jalan; buka dulu dengan `" + cliName() + "`")
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("server menolak (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	msg := "Password login sudah diganti. Semua browser ter-logout; buka lagi di PC dengan `" + cliName() + "`.\n"
	if generated {
		msg = "Password login baru (simpan, hanya ditampilkan sekali):\n\n    " + pw + "\n\n" + msg
	}
	say(msg)
	return nil
}

// randomPassword: 16 characters from an alphabet without look-alikes (80 bits), grouped for typing on a phone.
func randomPassword() string {
	const abc = "abcdefghjkmnpqrstuvwxyz123456789" // 32: no i, l, o, 0
	b := make([]byte, 16)
	rand.Read(b)
	var out strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(abc[int(c)%32])
	}
	return out.String()
}
