package main

import (
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func testConMux(t *testing.T) *ConMux {
	pwsh, err := exec.LookPath("pwsh.exe")
	if err != nil {
		t.Skip("pwsh not installed")
	}
	m := NewConMux(pwsh, "-NoLogo", "-NoProfile", "-Command")
	t.Cleanup(func() {
		ls, _ := m.List()
		for _, l := range ls {
			m.Kill(l.Name)
		}
	})
	return m
}

// readUntil reads p until want shows up; it fails after 20s.
func readUntil(t *testing.T, p Pane, want string) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		var sb strings.Builder
		b := make([]byte, 4096)
		for !strings.Contains(sb.String(), want) {
			n, err := p.Read(b)
			sb.Write(b[:n])
			if err != nil {
				break
			}
		}
		got <- sb.String()
	}()
	select {
	case s := <-got:
		if !strings.Contains(s, want) {
			t.Fatalf("pane ended without %q; got %q", want, s)
		}
		return s
	case <-time.After(20 * time.Second):
		t.Fatalf("timeout waiting for %q", want)
	}
	return ""
}

func TestConMuxSession(t *testing.T) {
	m := testConMux(t)
	dir := t.TempDir()
	if err := m.Start("claude-t1", dir, `$x = Read-Host 'tanya'; Write-Output "dapat-$x"; Write-Output (Get-Location).Path; Start-Sleep 60`, `D:\proj`, "claude", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Start("claude-t1", dir, "exit", "", "claude", ""); err == nil {
		t.Fatal("duplicate name accepted")
	}
	ls, _ := m.List()
	if len(ls) != 1 || ls[0].Name != "claude-t1" || ls[0].Project != `D:\proj` || ls[0].Agent != "claude" {
		t.Fatalf("list %+v", ls)
	}
	m.SetSID("claude-t1", "abc-123")
	if ls, _ = m.List(); ls[0].SID != "abc-123" {
		t.Fatalf("sid not set: %+v", ls)
	}

	p, err := m.Attach("claude-t1")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "tanya")
	p.Write([]byte("halo\r"))
	readUntil(t, p, dir) // the agent runs in the project folder
	p.Close()
	if _, err := p.Read(make([]byte, 8)); err != io.EOF {
		t.Fatalf("read after close: %v", err)
	}

	// a browser that reconnects gets the recent screen replayed
	p2, err := m.Attach("claude-t1")
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, p2, "dapat-halo")

	if err := m.Kill("claude-t1"); err != nil {
		t.Fatal(err)
	}
	if ls, _ := m.List(); len(ls) != 0 {
		t.Fatalf("still listed after kill: %+v", ls)
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.ReadAll(p2)
		done <- err
	}()
	select {
	case <-done: // attached browser sees the end
	case <-time.After(10 * time.Second):
		t.Fatal("attached pane not ended by kill")
	}
	if _, err := m.Attach("claude-t1"); err == nil {
		t.Fatal("attach to killed session")
	}
}

func TestConMuxAgentExits(t *testing.T) {
	m := testConMux(t)
	if err := m.Start("omp-t2", t.TempDir(), "Write-Output selesai", "", "omp", ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if ls, _ := m.List(); len(ls) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("session still listed after its agent exited")
}

// The server may be started from another tool's shell (a Claude Code session sets NO_COLOR and
// CLAUDECODE); agents must get the user's normal environment instead.
func TestConMuxFreshEnv(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("CLAUDECODE", "1")
	dir := t.TempDir() // before testConMux, so the session is killed before the folder is removed
	m := testConMux(t)
	if err := m.Start("claude-t4", dir, `Write-Output "nc=[$env:NO_COLOR] cc=[$env:CLAUDECODE] home=[$env:USERPROFILE] <end>"; Start-Sleep 30`, "", "claude", ""); err != nil {
		t.Fatal(err)
	}
	p, err := m.Attach("claude-t4")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	out := readUntil(t, p, "end>")
	if !strings.Contains(out, "nc=[] cc=[]") || strings.Contains(out, "home=[]") {
		t.Fatalf("agent env not fresh: %q", out)
	}
}

func TestConMuxBadDir(t *testing.T) {
	m := testConMux(t)
	if err := m.Start("claude-t3", `Z:\tidak\ada`, "exit", "", "claude", ""); err == nil {
		t.Fatal("start in a missing folder succeeded")
	}
	if ls, _ := m.List(); len(ls) != 0 {
		t.Fatalf("failed start left a session: %+v", ls)
	}
}

func TestConMuxSend(t *testing.T) {
	dir := t.TempDir()
	m := testConMux(t)
	if err := m.Start("omp-t5", dir, `Write-Output "aku=[$env:CODEDECK_SESSION]"; $x = Read-Host 'tanya'; Write-Output "dapat-[$x]"; Start-Sleep 30`, "", "omp", ""); err != nil {
		t.Fatal(err)
	}
	p, err := m.Attach("omp-t5")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	readUntil(t, p, "aku=[omp-t5]")
	readUntil(t, p, "tanya")
	if err := m.Send("omp-t5", "halo dari claude"); err != nil {
		t.Fatal(err)
	}
	if out := readUntil(t, p, "claude]"); !strings.Contains(out, "dapat-[halo dari claude]") {
		t.Fatalf("message not delivered intact (paste markers leaked?): %q", out)
	}
	if err := m.Send("tidak-ada", "x"); err == nil {
		t.Fatal("send to a missing session succeeded")
	}
}
