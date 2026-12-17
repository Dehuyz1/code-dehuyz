//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"testing"
	"time"
)

func testTmux(t *testing.T) *Tmux {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	conf := t.TempDir() + "/tmux.conf"
	if err := os.WriteFile(conf, tmuxConf, 0o644); err != nil {
		t.Fatal(err)
	}
	// One socket per test: a server killed by the previous test's cleanup may still be
	// shutting down on a shared socket, and new-session then fails "server exited unexpectedly".
	tm := &Tmux{Socket: fmt.Sprintf("cdtest-%d-%s", os.Getpid(), t.Name()), Conf: conf}
	t.Cleanup(func() { exec.Command("tmux", "-L", tm.Socket, "kill-server").Run() })
	return tm
}

func findLive(t *testing.T, tm *Tmux, name string) *Live {
	t.Helper()
	ls, err := tm.List()
	if err != nil {
		t.Fatal(err)
	}
	for i := range ls {
		if ls[i].Name == name {
			return &ls[i]
		}
	}
	return nil
}

func TestListNoServer(t *testing.T) {
	tm := testTmux(t)
	ls, err := tm.List()
	if err != nil || len(ls) != 0 {
		t.Fatalf("got %v, %v", ls, err)
	}
}

func TestStartListKill(t *testing.T) {
	tm := testTmux(t)
	dir := t.TempDir()
	if err := tm.Start("claude-abc", dir, "sleep 30", "/home/project/x", "claude", "sid-1"); err != nil {
		t.Fatal(err)
	}
	l := findLive(t, tm, "claude-abc")
	if l == nil || l.Project != "/home/project/x" || l.Agent != "claude" || l.SID != "sid-1" || l.Created.IsZero() {
		t.Fatalf("live = %+v", l)
	}
	if err := tm.SetSID("claude-abc", "sid-2"); err != nil {
		t.Fatal(err)
	}
	if l := findLive(t, tm, "claude-abc"); l.SID != "sid-2" {
		t.Fatalf("SetSID: %+v", l)
	}
	if err := tm.Kill("claude-abc"); err != nil {
		t.Fatal(err)
	}
	if findLive(t, tm, "claude-abc") != nil {
		t.Fatal("still live after Kill")
	}
}

func TestStartRunsInDir(t *testing.T) {
	tm := testTmux(t)
	dir := t.TempDir()
	if err := tm.Start("omp-dir", dir, "pwd > out.txt; sleep 30", dir, "omp", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(dir + "/out.txt"); err == nil && len(b) > 0 {
			if string(b) != dir+"\n" {
				t.Fatalf("pwd = %q", b)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("command did not run in dir")
}

func TestSessionEndsWhenCommandExits(t *testing.T) {
	tm := testTmux(t)
	if err := tm.Start("claude-short", t.TempDir(), "true", "/p", "claude", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if findLive(t, tm, "claude-short") == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("session still live 2s after its command exited")
}

func TestSessionName(t *testing.T) {
	if got := SessionName("claude", "1fc53c7f-0521-4440-9dd5-f040337861f9"); got != "claude-1fc53c7f" {
		t.Fatalf("got %q", got)
	}
	if got := SessionName("omp", "01a2-08d6fa1b"); got != "omp-01a208d6" {
		t.Fatalf("got %q", got)
	}
	re := regexp.MustCompile(`^claude-n[0-9a-f]{6}$`)
	a, b := SessionName("claude", ""), SessionName("claude", "")
	if !re.MatchString(a) || a == b {
		t.Fatalf("new names %q %q", a, b)
	}
}

func TestTmuxSend(t *testing.T) {
	tm := testTmux(t)
	if err := tm.Start("omp-snd", t.TempDir(), `echo "aku=[$CODEDECK_SESSION]"; read -r x; echo "dapat-[$x]"; sleep 30`, "/p", "omp", ""); err != nil {
		t.Fatal(err)
	}
	if err := tm.Send("omp-snd", "halo dari claude"); err != nil {
		t.Fatal(err)
	}
	var screen string
	for i := 0; i < 50; i++ {
		out, _ := tm.cmd("capture-pane", "-p", "-t", "=omp-snd:").Output()
		if screen = string(out); regexp.MustCompile(`dapat-\[halo dari claude\]`).MatchString(screen) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !regexp.MustCompile(`aku=\[omp-snd\][\s\S]*dapat-\[halo dari claude\]`).MatchString(screen) {
		t.Fatalf("screen: %q", screen)
	}
	if err := tm.Send("tidak-ada", "x"); err == nil {
		t.Fatal("send to a missing session succeeded")
	}
}
