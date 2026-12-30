package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteNotes(t *testing.T) {
	home := t.TempDir()
	own := filepath.Join(home, ".claude", "CLAUDE.md")
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("milik user"), 0o644)
	for agent, want := range map[string][2]string{
		"claude": {`.claude\rules\code-dehuyz.md`, "<!-- "},
		"omp":    {`.omp\agent\rules\code-dehuyz.md`, "---\nalwaysApply: true\n"},
		"agy":    {`.gemini\config\rules\code-dehuyz.md`, "---\ntrigger: always_on\n"},
	} {
		for range 2 { // the second start must not change or duplicate anything
			if err := writeNotes(home, agent, "code"); err != nil {
				t.Fatal(err)
			}
		}
		b, _ := os.ReadFile(filepath.Join(home, want[0]))
		s := string(b)
		if !strings.HasPrefix(s, want[1]) || strings.Count(s, "`code sessions`") != 1 || strings.Contains(s, "{cli}") {
			t.Errorf("%s: %q", agent, s)
		}
	}
	if b, _ := os.ReadFile(own); string(b) != "milik user" {
		t.Errorf("CLAUDE.md changed: %q", b)
	}
	if err := writeNotes(home, "lain", "code"); err != nil {
		t.Errorf("unknown agent: %v", err)
	}
}

// paneOutput runs cmd in a real session and returns what the terminal showed until want.
func paneOutput(t *testing.T, cmd, want string) string {
	t.Helper()
	m := testConMux(t)
	if err := m.Start("claude-ins", t.TempDir(), cmd, "", "claude", ""); err != nil {
		t.Fatal(err)
	}
	defer m.Kill("claude-ins")
	p, err := m.Attach("claude-ins")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	return readUntil(t, p, want)
}

func TestInstallWhenMissing(t *testing.T) {
	dir := t.TempDir()
	// installs a cli into a folder that is on PATH, then calls exit like the official scripts can
	ins := filepath.Join(dir, "ins.ps1")
	os.WriteFile(ins, []byte("Set-Content -Path '"+dir+`\cdfake.cmd' -Value '@echo JALAN-%1'`+"\nexit 0\n"), 0o644)
	setup := "$env:PATH += ';" + dir + "'; "
	get := "Get-Content -Raw '" + ins + "'"
	if s := paneOutput(t, setup+installFirst("cdfake", get, "cdfake satu; Start-Sleep 20"), "JALAN-satu"); !strings.Contains(s, "belum terpasang") {
		t.Errorf("no install notice: %q", s)
	}
	if s := paneOutput(t, setup+installFirst("cdfake", get, "cdfake dua; Start-Sleep 20"), "JALAN-dua"); strings.Contains(s, "belum terpasang") {
		t.Errorf("installed again: %q", s)
	}
}

func TestInstallFailureIsShown(t *testing.T) {
	s := paneOutput(t, installFirst("cdtakada", "'exit 1'", "Write-Output HARUSNYA-TIDAK"), "Tekan Enter")
	if !strings.Contains(s, "gagal") || strings.Contains(s, "HARUSNYA-TIDAK") {
		t.Errorf("%q", s)
	}
}

func TestPrepareAgent(t *testing.T) {
	home := t.TempDir()
	got := prepareAgent(home, "claude", "claude --resume x")
	if !strings.Contains(got, "https://claude.ai/install.ps1") || !strings.HasSuffix(got, "; claude --resume x") {
		t.Errorf("claude: %q", got)
	}
	if got := prepareAgent(home, "codex", "codex"); got != "codex" {
		t.Errorf("unknown agent touched: %q", got)
	}
}

func TestFindShell(t *testing.T) {
	pf := t.TempDir()
	none := func(string) (string, error) { return "", os.ErrNotExist }
	if got := findPwsh(none, pf); got != "" {
		t.Errorf("found %q on a PC without pwsh", got)
	}
	// just installed: not on this process's PATH yet
	exe := filepath.Join(pf, `PowerShell\7\pwsh.exe`)
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, nil, 0o644)
	if got := findPwsh(none, pf); got != exe {
		t.Errorf("got %q, want %q", got, exe)
	}
	if got := findPwsh(func(string) (string, error) { return `C:\x\pwsh.exe`, nil }, pf); got != `C:\x\pwsh.exe` {
		t.Errorf("PATH must win: %q", got)
	}
}
