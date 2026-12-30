package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	appsKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\dehuyz`
)

// autostart says whether this exe starts with Windows.
func autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("dehuyz")
	return err == nil && v == autostartCommand()
}

func autostartCommand() string {
	exe, _ := os.Executable()
	return `"` + exe + `" serve`
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue("dehuyz", autostartCommand())
	}
	if err := k.DeleteValue("dehuyz"); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// listInApps puts dehuyz in Windows Settings > Apps, where people look to uninstall.
func listInApps(exe, ico string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, v := range map[string]string{
		"DisplayName": "dehuyz", "DisplayIcon": ico, "Publisher": "Dehuyz1",
		"InstallLocation": filepath.Dir(exe), "UninstallString": `"` + exe + `" uninstall`,
	} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	k.SetDWordValue("NoModify", 1)
	return k.SetDWordValue("NoRepair", 1)
}

// troubleInfo is what a user sends when something is wrong. No chats, passwords or keys: the log
// never holds them.
func troubleInfo() string {
	v := windows.RtlGetVersion()
	shell := findPwsh(exec.LookPath, os.Getenv("ProgramFiles"))
	if shell == "" {
		shell = "PowerShell bawaan"
	}
	missing := strings.Join(missingCLIs([]Agent{{Name: "claude", New: "claude"}, {Name: "omp", New: "omp"}, {Name: "agy", New: "agy"}}), ", ")
	if missing == "" {
		missing = "-"
	}
	b, _ := os.ReadFile(filepath.Join(dataDir(), "server.log"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return fmt.Sprintf("dehuyz versi %s\r\nWindows %d.%d.%d\r\nShell: %s\r\nBelum terpasang: %s\r\n\r\n%s\r\n",
		version, v.MajorVersion, v.MinorVersion, v.BuildNumber, shell, missing, strings.Join(lines, "\r\n"))
}

func copyText(s string) error {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, append([]uint16{0xFEFF}, utf16.Encode([]rune(s))...)) // clip.exe wants UTF-16 with BOM
	cmd := exec.Command("clip.exe")
	cmd.Stdin = &b
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
