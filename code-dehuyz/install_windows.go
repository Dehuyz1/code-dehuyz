package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

//go:embed deploy/dehuyz.ico
var appIcon []byte

func installedExe() string { return filepath.Join(installDir(), exeName) }

// offerInstall runs when the exe is double-clicked outside its install folder. It asks to install
// or update and, on yes, hands over to the installed copy (true). "No" keeps the exe portable.
func offerInstall() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	dst, declined := installedExe(), filepath.Join(dataDir(), "install-declined")
	if strings.EqualFold(filepath.Clean(exe), dst) {
		return false, nil
	}
	mine, err := os.ReadFile(exe)
	if err != nil {
		return false, err
	}
	old, err := os.ReadFile(dst)
	installed := err == nil
	// an old download must not replace a copy that has updated itself since
	if !installed || (!bytes.Equal(mine, old) && exeVersion(dst) <= myVersion()) {
		q := "Pasang dehuyz di PC ini?\n\nShortcut dibuat di Desktop dan Start Menu. Pilih No untuk memakainya tanpa memasang."
		if installed {
			q = "Perbarui dehuyz yang sudah terpasang dengan versi ini?"
		} else if _, err := os.Stat(declined); err == nil {
			return false, nil
		}
		cfg, _, err := loadLocalConfig()
		if err != nil {
			return false, err
		}
		resp, err := localPost(cfg, "/api/local/sessions", nil)
		running := err == nil
		if running {
			resp.Body.Close()
			q += "\n\nPerhatian: sesi yang sedang aktif akan ditutup."
		}
		if box(q, 0x04|0x20) != 6 { // MB_YESNO|MB_ICONQUESTION, IDYES
			if !installed {
				os.WriteFile(declined, nil, 0o600)
			}
			return false, nil
		}
		if running { // the old version would keep serving
			if resp, err := localPost(cfg, "/api/local/stop", nil); err == nil {
				resp.Body.Close()
			}
		}
		if _, err := installFiles(); err != nil {
			return false, fmt.Errorf("gagal memasang: %w", err)
		}
	}
	return true, exec.Command(dst).Start()
}

// shortcuts (re)creates the Desktop and Start Menu shortcuts; an empty target removes them.
func shortcuts(target, ico string) error {
	// values go through the environment, so no user name can break the quoting
	const script = `$ErrorActionPreference = 'Stop'
foreach ($d in 'DesktopDirectory', 'Programs') {
  $f = Join-Path ([Environment]::GetFolderPath($d)) 'dehuyz.lnk'
  if (-not $env:DZ_TARGET) { if (Test-Path -LiteralPath $f) { Remove-Item -LiteralPath $f }; continue }
  $s = (New-Object -ComObject WScript.Shell).CreateShortcut($f)
  $s.TargetPath = $env:DZ_TARGET; $s.IconLocation = $env:DZ_ICO; $s.WorkingDirectory = $env:USERPROFILE; $s.Save()
}`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "DZ_TARGET="+target, "DZ_ICO="+ico)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("shortcut: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// missingCLIs lists the agents a new session would have to install first.
func missingCLIs(agents []Agent) []string {
	var dirs []string
	for _, kv := range agentEnv("") {
		if len(kv) > 5 && strings.EqualFold(kv[:5], "PATH=") {
			dirs = filepath.SplitList(kv[5:])
		}
	}
	out := []string{}
	for _, a := range agents {
		if _, known := cliSetups[a.Name]; known && !inDirs(dirs, a.Name) {
			out = append(out, a.Name)
		}
	}
	return out
}

func inDirs(dirs []string, exe string) bool {
	for _, d := range dirs {
		for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
			if st, err := os.Stat(filepath.Join(d, exe+ext)); d != "" && err == nil && !st.IsDir() {
				return true
			}
		}
	}
	return false
}
