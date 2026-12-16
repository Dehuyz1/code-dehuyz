package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

//go:embed tmux.conf
var tmuxConf []byte

// Tmux drives a dedicated tmux server (-L Socket) so personal tmux sessions are never touched.
type Tmux struct{ Socket, Conf string }

type Live struct {
	Name, Project, Agent, SID string
	Created                   time.Time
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
	out, err := t.cmd("new-session", "-d", "-s", name, "-c", dir, "-x", "200", "-y", "50", "bash", "-lc", cmd,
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

func (t *Tmux) AttachCmd(name string) *exec.Cmd {
	return t.cmd("attach-session", "-t", "="+name)
}

// SessionName is agent + "-" + first 8 alphanumerics of id, or agent + "-n" + 6 random hex for new sessions.
func SessionName(agent, id string) string {
	id = nonAlnum.ReplaceAllString(id, "")
	if id == "" {
		b := make([]byte, 3)
		rand.Read(b)
		return agent + "-n" + hex.EncodeToString(b)
	}
	if len(id) > 8 {
		id = id[:8]
	}
	return agent + "-" + id
}
