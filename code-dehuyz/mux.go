package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"time"
)

// Live is a running agent session.
type Live struct {
	Name, Project, Agent, SID string
	Created                   time.Time
}

// Mux keeps agent sessions alive between browser connections: tmux on Linux,
// an in-process ConPTY holder on Windows.
type Mux interface {
	List() ([]Live, error)
	// Start runs cmd in dir; project, agent and sid are stored with the session.
	Start(name, dir, cmd, project, agent, sid string) error
	SetSID(name, sid string) error
	Kill(name string) error
	// Attach connects one browser terminal to a running session.
	Attach(name string) (Pane, error)
	// Send pastes text into the session (bracketed paste) and presses Enter.
	Send(name, text string) error
}

// Pane is one attached view: Read gets terminal output, Write sends keystrokes.
// Closing it detaches; the session keeps running.
type Pane interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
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
