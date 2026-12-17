//go:build !windows

package main

import (
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
)

//go:embed tmux.conf
var tmuxConf []byte

// Tmux drives a dedicated tmux server (-L Socket) so personal tmux sessions are never touched.
type Tmux struct {
	Socket, Conf string
	sendMu       sync.Mutex // one message at a time: the paste buffer is shared
}

func (t *Tmux) cmd(args ...string) *exec.Cmd {
	return exec.Command("tmux", append([]string{"-L", t.Socket, "-f", t.Conf}, args...)...)
}

func (t *Tmux) List() ([]Live, error) {
	out, err := t.cmd("list-sessions", "-F", "#{session_name}\t#{@cd_project}\t#{@cd_agent}\t#{@cd_sid}\t#{session_created}").Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) { // no server / no sessions
			return nil, nil
		}
		return nil, err
	}
	var ls []Live
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			continue
		}
		sec, _ := strconv.ParseInt(f[4], 10, 64)
		ls = append(ls, Live{Name: f[0], Project: f[1], Agent: f[2], SID: f[3], Created: time.Unix(sec, 0)})
	}
	return ls, nil
}

// Start runs cmd through a login bash in dir. Options are set in the same tmux
// invocation so they exist even if cmd exits immediately.
func (t *Tmux) Start(name, dir, cmd, project, agent, sid string) error {
	out, err := t.cmd("new-session", "-d", "-s", name, "-c", dir, "-x", "200", "-y", "50", "-e", "CODEDECK_SESSION="+name, "bash", "-lc", cmd,
		";", "set-option", "-t", name, "@cd_project", project,
		";", "set-option", "-t", name, "@cd_agent", agent,
		";", "set-option", "-t", name, "@cd_sid", sid).CombinedOutput()
	if err != nil {
		return errors.New("tmux new-session: " + strings.TrimSpace(string(out)))
	}
	return nil
}

func (t *Tmux) SetSID(name, sid string) error {
	return t.cmd("set-option", "-t", name, "@cd_sid", sid).Run()
}

func (t *Tmux) Kill(name string) error {
	return t.cmd("kill-session", "-t", "="+name).Run()
}

// Send pastes text into the session's pane (bracketed if the agent asked for it), then Enter.
func (t *Tmux) Send(name, text string) error {
	t.sendMu.Lock()
	defer t.sendMu.Unlock()
	target := "=" + name + ":"
	if out, err := t.cmd("set-buffer", "-b", "cd-send", "--", text).CombinedOutput(); err != nil {
		return errors.New("tmux set-buffer: " + strings.TrimSpace(string(out)))
	}
	if out, err := t.cmd("paste-buffer", "-p", "-d", "-b", "cd-send", "-t", target).CombinedOutput(); err != nil {
		return errors.New("tmux paste-buffer: " + strings.TrimSpace(string(out)))
	}
	time.Sleep(sendSettle)
	return t.cmd("send-keys", "-t", target, "Enter").Run()
}

// tmuxPane is a `tmux attach` client running in its own PTY.
type tmuxPane struct {
	cmd  *exec.Cmd
	ptmx *os.File
}

func (t *Tmux) Attach(name string) (Pane, error) {
	cmd := t.cmd("attach-session", "-t", "="+name)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		return nil, err
	}
	return &tmuxPane{cmd, ptmx}, nil
}

func (p *tmuxPane) Read(b []byte) (int, error)  { return p.ptmx.Read(b) }
func (p *tmuxPane) Write(b []byte) (int, error) { return p.ptmx.Write(b) }
func (p *tmuxPane) Resize(cols, rows uint16) error {
	return pty.Setsize(p.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// Close kills only the attach client; the tmux session keeps running.
func (p *tmuxPane) Close() error {
	p.cmd.Process.Kill()
	p.cmd.Wait()
	return p.ptmx.Close()
}
