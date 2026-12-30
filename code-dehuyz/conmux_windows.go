package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ConMux holds agent sessions in this process, each in its own ConPTY. Sessions outlive
// browser connections but not this process (no tmux on Windows); transcripts still allow resume.
type ConMux struct {
	Shell []string // the agent command is appended as the last argument, e.g. pwsh -Command
	mu    sync.Mutex
	shut  bool // an update is replacing the app: no new sessions
	sess  map[string]*conSession
}

func NewConMux(shell ...string) *ConMux {
	return &ConMux{Shell: shell, sess: map[string]*conSession{}}
}

// shortcut: replay keeps the last ~1 MB of output for a re-attaching browser; raise if screens come back partial.
const replayMax = 1 << 20

type conSession struct {
	live      Live
	hpc       windows.Handle
	proc, job windows.Handle
	in, out   *os.File
	sendMu    sync.Mutex // one message at a time, so pastes and their Enters do not interleave

	mu     sync.Mutex
	buf    []byte
	subs   map[*conPane]bool
	closed bool
}

// Shut refuses new sessions from now on. It fails when sessions run, unless force: then it ends them.
func (m *ConMux) Shut(force bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sess) > 0 && !force {
		return false
	}
	m.shut = true
	for _, s := range m.sess {
		windows.TerminateJobObject(s.job, 1)
	}
	return true
}

// Reopen takes Shut back.
func (m *ConMux) Reopen() {
	m.mu.Lock()
	m.shut = false
	m.mu.Unlock()
}

func (m *ConMux) List() ([]Live, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Live, 0, len(m.sess))
	for _, s := range m.sess {
		s.mu.Lock()
		out = append(out, s.live)
		s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

func (m *ConMux) get(name string) *conSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sess[name]
}

func (m *ConMux) Start(name, dir, cmd, project, agent, sid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shut {
		return errors.New("aplikasi sedang memperbarui diri, coba lagi sebentar")
	}
	if m.sess[name] != nil {
		return errors.New("session exists: " + name)
	}
	s, err := spawnConPTY(append(append([]string(nil), m.Shell...), cmd), dir, 200, 50, agentEnv(name))
	if err != nil {
		return err
	}
	s.live = Live{Name: name, Project: project, Agent: agent, SID: sid, Created: time.Now()}
	m.sess[name] = s
	pumped := make(chan struct{})
	go func() { s.pump(); close(pumped) }()
	go func() {
		windows.WaitForSingleObject(s.proc, windows.INFINITE)
		windows.ClosePseudoConsole(s.hpc) // ends the output pipe once conhost has flushed
		<-pumped
		m.mu.Lock()
		if m.sess[name] == s {
			delete(m.sess, name)
		}
		m.mu.Unlock()
		s.finish()
	}()
	return nil
}

func (m *ConMux) SetSID(name, sid string) error {
	s := m.get(name)
	if s == nil {
		return errors.New("no such session")
	}
	s.mu.Lock()
	s.live.SID = sid
	s.mu.Unlock()
	return nil
}

// Kill ends the agent and everything it started (the job), then forgets the session.
func (m *ConMux) Kill(name string) error {
	m.mu.Lock()
	s := m.sess[name]
	delete(m.sess, name)
	m.mu.Unlock()
	if s == nil {
		return errors.New("no such session")
	}
	return windows.TerminateJobObject(s.job, 1)
}

// Send types text as one bracketed paste (newlines as CR, like a terminal pastes), then Enter.
func (m *ConMux) Send(name, text string) error {
	s := m.get(name)
	if s == nil {
		return errors.New("no such session")
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if _, err := s.in.Write([]byte("\x1b[200~" + strings.ReplaceAll(text, "\n", "\r") + "\x1b[201~")); err != nil {
		return err
	}
	time.Sleep(sendSettle)
	_, err := s.in.Write([]byte("\r"))
	return err
}

// agentEnv is the user's fresh environment (as Explorer would give it), not the server's: the
// server may have been started from another tool's shell (NO_COLOR, CLAUDECODE, ...) or before a
// PATH change. This binary's folder goes first on PATH so agents can run `code send`.
func agentEnv(name string) []string {
	env := os.Environ()
	var tok windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &tok) == nil {
		if e, err := tok.Environ(false); err == nil {
			env = e
		}
		tok.Close()
	}
	if exe, err := os.Executable(); err == nil {
		home, _ := os.UserHomeDir()
		clis := strings.Join(cliDirs(home, os.Getenv("LOCALAPPDATA")), ";")
		for i, kv := range env {
			if len(kv) > 5 && strings.EqualFold(kv[:5], "PATH=") {
				env[i] = kv[:5] + filepath.Dir(exe) + ";" + strings.TrimRight(kv[5:], ";") + ";" + clis
			}
		}
	}
	return append(env, "CODEDECK_SESSION="+name)
}

func (m *ConMux) Attach(name string) (Pane, error) {
	s := m.get(name)
	if s == nil {
		return nil, errors.New("no such session")
	}
	p := &conPane{s: s, ch: make(chan []byte, 256), done: make(chan struct{})}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("session ended")
	}
	p.pending = append([]byte(nil), s.buf...) // replay the recent screen
	s.subs[p] = true
	return p, nil
}

// pump copies ConPTY output into the replay buffer and every attached pane.
// It must never stop reading while the agent runs, or the console blocks.
func (s *conSession) pump() {
	b := make([]byte, 32*1024)
	for {
		n, err := s.out.Read(b)
		if n > 0 {
			chunk := append([]byte(nil), b[:n]...)
			s.mu.Lock()
			s.buf = append(s.buf, chunk...)
			if len(s.buf) > replayMax {
				s.buf = append([]byte(nil), s.buf[len(s.buf)-replayMax/2:]...)
			}
			for p := range s.subs {
				select {
				case p.ch <- chunk:
				default: // a browser this far behind is cut; it reconnects and gets the replay
					delete(s.subs, p)
					close(p.ch)
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *conSession) finish() {
	s.mu.Lock()
	s.closed = true
	for p := range s.subs {
		close(p.ch)
	}
	s.subs = nil
	s.mu.Unlock()
	s.in.Close()
	s.out.Close()
	windows.CloseHandle(s.proc)
	windows.CloseHandle(s.job)
}

type conPane struct {
	s       *conSession
	ch      chan []byte
	pending []byte
	done    chan struct{}
	once    sync.Once
}

func (p *conPane) Read(b []byte) (int, error) {
	if len(p.pending) == 0 {
		select {
		case d, ok := <-p.ch:
			if !ok {
				return 0, io.EOF
			}
			p.pending = d
		case <-p.done:
			return 0, io.EOF
		}
	}
	n := copy(b, p.pending)
	p.pending = p.pending[n:]
	return n, nil
}

func (p *conPane) Write(b []byte) (int, error) { return p.s.in.Write(b) }

func (p *conPane) Resize(cols, rows uint16) error {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	if p.s.closed {
		return errors.New("session ended")
	}
	return windows.ResizePseudoConsole(p.s.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

func (p *conPane) Close() error {
	p.once.Do(func() {
		close(p.done)
		p.s.mu.Lock()
		if p.s.subs[p] {
			delete(p.s.subs, p)
			close(p.ch)
		}
		p.s.mu.Unlock()
	})
	return nil
}

// spawnConPTY starts argv in dir attached to a new pseudo console, inside a job that
// kills the whole process tree when closed (also if this server dies).
func spawnConPTY(argv []string, dir string, cols, rows int16, env []string) (s *conSession, err error) {
	var inR, inW, outR, outW windows.Handle
	if err = windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err = windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	var hpc windows.Handle
	err = windows.CreatePseudoConsole(windows.Coord{X: cols, Y: rows}, inR, outW, 0, &hpc)
	windows.CloseHandle(inR) // conhost holds its own copies
	windows.CloseHandle(outW)
	if err != nil {
		windows.CloseHandle(inW)
		windows.CloseHandle(outR)
		return nil, err
	}
	in, out := os.NewFile(uintptr(inW), "conpty-in"), os.NewFile(uintptr(outR), "conpty-out")
	fail := func(e error) (*conSession, error) {
		windows.ClosePseudoConsole(hpc)
		in.Close()
		out.Close()
		return nil, e
	}

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(err)
	}
	defer attrs.Delete()
	// the attribute value is the HPCON itself, not a pointer to it
	if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&hpc)), unsafe.Sizeof(hpc)); err != nil {
		return fail(err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES // null std handles: the child must not inherit ours instead of the console

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fail(err)
	}
	lim := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	lim.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&lim)), uint32(unsafe.Sizeof(lim))); err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}

	cmdline, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}
	wdir, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}
	var block []uint16 // KEY=VALUE\0...\0\0
	for _, kv := range env {
		if u, err := windows.UTF16FromString(kv); err == nil {
			block = append(block, u...)
		}
	}
	block = append(block, 0)
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err = windows.CreateProcess(nil, cmdline, nil, nil, false, flags, &block[0], wdir, &si.StartupInfo, &pi); err != nil {
		windows.CloseHandle(job)
		return fail(err)
	}
	// suspended until it is in the job, so no child can escape the job
	if err = windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Thread)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(job)
		return fail(err)
	}
	windows.ResumeThread(pi.Thread)
	windows.CloseHandle(pi.Thread)
	return &conSession{hpc: hpc, proc: pi.Process, job: job, in: in, out: out, subs: map[*conPane]bool{}}, nil
}
