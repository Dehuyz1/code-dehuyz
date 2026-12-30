package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// First-use setup for a PC that has none of the CLIs yet: a session of a missing agent first
// runs its official installer in the terminal, and every agent gets the chat notes as a file of
// our own in its global rules folder, so the user's CLAUDE.md / AGENTS.md / GEMINI.md stay untouched.

//go:embed notes.md
var chatNotes string

type cliSetup struct{ installer, notes, frontmatter string }

var cliSetups = map[string]cliSetup{
	"claude": {"https://claude.ai/install.ps1", `.claude\rules\code-dehuyz.md`, ""},
	"omp":    {"https://omp.sh/install.ps1", `.omp\agent\rules\code-dehuyz.md`, "---\nalwaysApply: true\ndescription: Chat antar sesi code.dehuyz\n---\n"},
	"agy":    {"https://antigravity.google/cli/install.ps1", `.gemini\config\rules\code-dehuyz.md`, "---\ntrigger: always_on\ndescription: Chat antar sesi code.dehuyz\n---\n"},
}

// prepareAgent writes the notes and returns cmd, preceded by an install step if its CLI is missing.
func prepareAgent(home, agent, cmd string) string {
	if err := writeNotes(home, agent, cliName()); err != nil {
		log.Printf("notes for %s: %v", agent, err) // the agent still works without them
	}
	c, ok := cliSetups[agent]
	if !ok {
		return cmd
	}
	return installFirst(agent, "irm "+c.installer, cmd)
}

func writeNotes(home, agent, cli string) error {
	c, ok := cliSetups[agent]
	if !ok {
		return nil
	}
	path := filepath.Join(home, c.notes)
	want := []byte(c.frontmatter + strings.ReplaceAll(strings.ReplaceAll(chatNotes, "\r\n", "\n"), "{cli}", cli))
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, want, 0o644)
}

// installFirst returns PowerShell that runs cmd, installing exe first when it is not found.
// fetch prints the installer script; it runs in its own process because installers call
// exit, and in Windows PowerShell because every PC has it.
func installFirst(exe, fetch, cmd string) string {
	child := strings.ReplaceAll("$ProgressPreference='SilentlyContinue'; "+fetch+" | iex", "'", "''")
	return fmt.Sprintf(`if (-not (Get-Command %[1]s -ErrorAction SilentlyContinue)) { `+
		`Write-Host '%[1]s belum terpasang. Memasang dari installer resmi, tunggu sampai selesai...'; `+
		`& powershell.exe -NoProfile -ExecutionPolicy Bypass -Command '%[2]s'; `+
		`if (-not (Get-Command %[1]s -ErrorAction SilentlyContinue)) { `+
		`Write-Host 'Pemasangan %[1]s gagal. Cek internet, lalu buka sesi baru untuk mencoba lagi.'; `+
		`Read-Host 'Tekan Enter untuk menutup'; exit 1 } }; %[3]s`, exe, child, cmd)
}

// cliDirs are where the installers put the CLIs. They go on a session's PATH even before they
// exist: a running process never sees the PATH change an installer makes, and Claude's makes none.
func cliDirs(home, local string) []string {
	return []string{filepath.Join(home, `.local\bin`), filepath.Join(local, "omp"), filepath.Join(home, `.bun\bin`), filepath.Join(local, `agy\bin`)}
}

// findPwsh returns PowerShell 7's path or "". Right after an install it is not on our PATH yet.
func findPwsh(look func(string) (string, error), programFiles string) string {
	if p, err := look("pwsh.exe"); err == nil {
		return p
	}
	p := filepath.Join(programFiles, `PowerShell\7\pwsh.exe`)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// offerPwsh asks once whether to install PowerShell 7. The app also works with the built-in
// 5.1, so "no" or a failed install never stops it.
func offerPwsh() {
	asked := filepath.Join(dataDir(), "pwsh-asked")
	if _, err := os.Stat(asked); err == nil || findPwsh(exec.LookPath, os.Getenv("ProgramFiles")) != "" {
		return
	}
	if os.MkdirAll(dataDir(), 0o700) == nil {
		os.WriteFile(asked, nil, 0o600)
	}
	const yesNoQuestion, yes = 0x04 | 0x20, 6 // MB_YESNO|MB_ICONQUESTION, IDYES
	if box("PowerShell 7 belum terpasang. Pasang sekarang?\n\nAplikasi tetap jalan tanpa ini, tapi PowerShell 7 lebih disarankan.", yesNoQuestion) != yes {
		return
	}
	const link = "https://github.com/PowerShell/PowerShell/releases/latest"
	winget, err := exec.LookPath("winget.exe")
	if err == nil {
		// its own console: winget shows progress and asks the user to accept its terms there
		cmd := exec.Command(winget, "install", "--id", "Microsoft.PowerShell", "--exact", "--source", "winget")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
		err = cmd.Run()
	}
	if err != nil {
		box("PowerShell 7 tidak terpasang ("+err.Error()+").\nPasang manual dari "+link+"\n\nAplikasi dilanjutkan dengan PowerShell bawaan Windows.", 0x30) // MB_ICONWARNING
	}
}
