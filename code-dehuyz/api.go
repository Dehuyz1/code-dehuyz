package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Server struct {
	auth                *Auth // nil in tests that do not need it
	cfg                 *Config
	tm                  Mux
	projects            *ProjectStore
	claudeRoot, ompRoot string
	agyRoot             string    // ~/.gemini/antigravity-cli
	launch              *launcher // local mode only (Windows `code` command)
}

type projectJSON struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Active   int       `json:"active"`
	Total    int       `json:"total"`
	Sessions []Session `json:"sessions"`
}

type projectsJSON struct {
	Agents     []string            `json:"agents"`
	AgentFlags map[string][]string `json:"agentFlags"`
	Missing    []string            `json:"agentsMissing"` // not installed: the first session installs them
	Version    int                 `json:"version,omitempty"`
	Update     int                 `json:"update,omitempty"` // downloaded version waiting to be installed
	Home       string              `json:"home"`             // where the folder picker starts
	Projects   []projectJSON       `json:"projects"`
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// grouped holds sessions of agents that keep every transcript in one place (omp, agy), by folder.
func (s *Server) grouped() map[string][]Session {
	g := map[string][]Session{}
	for _, a := range s.cfg.Agents {
		var m map[string][]Session
		switch a.Sessions {
		case "omp":
			m = ReadOmp(s.ompRoot)
		case "agy":
			m = ReadAgy(s.agyRoot)
		}
		for cwd, ss := range m {
			g[cwd] = append(g[cwd], ss...)
		}
	}
	return g
}

func (s *Server) readSessions(path string, grouped map[string][]Session) []Session {
	out := append([]Session(nil), grouped[path]...)
	for _, a := range s.cfg.Agents {
		if a.Sessions == "claude" {
			out = append(out, ReadClaude(s.claudeRoot, path)...)
		}
	}
	return out
}

func (s *Server) listProjects() projectsJSON {
	live, _ := s.tm.List()
	grouped := s.grouped()
	res := projectsJSON{Home: s.cfg.ProjectsRoot, Projects: []projectJSON{}, AgentFlags: map[string][]string{}}
	for _, a := range s.cfg.Agents {
		res.Agents = append(res.Agents, a.Name)
		res.AgentFlags[a.Name] = a.Flags
	}
	if s.launch != nil && s.launch.update != nil {
		res.Version, res.Update = s.launch.update()
	}
	if s.launch != nil && s.launch.missing != nil {
		res.Missing = s.launch.missing()
	}
	for _, path := range s.projects.List() {
		p := projectJSON{Name: filepath.Base(path), Path: path, Sessions: []Session{}}
		files := s.readSessions(path, grouped)
		sort.Slice(files, func(i, j int) bool { return files[i].Mtime.After(files[j].Mtime) })

		claimed := map[string]bool{}
		var mine []*Live
		for i := range live {
			if live[i].Project == path {
				mine = append(mine, &live[i])
				claimed[live[i].SID] = true
			}
		}
		// A session started fresh has no id yet: bind it to the newest unclaimed
		// file of its agent written after the tmux session started.
		for _, l := range mine {
			if l.SID != "" {
				continue
			}
			for _, f := range files {
				if f.Agent == l.Agent && !claimed[f.ID] && !f.Mtime.Before(l.Created) {
					l.SID, claimed[f.ID] = f.ID, true
					s.tm.SetSID(l.Name, f.ID)
					break
				}
			}
		}
		byID := map[string]*Live{}
		for _, l := range mine {
			byID[l.Agent+"/"+l.SID] = l
		}
		for i := range files {
			if l := byID[files[i].Agent+"/"+files[i].ID]; l != nil {
				files[i].Tmux = l.Name
				delete(byID, files[i].Agent+"/"+files[i].ID)
			}
		}
		// live sessions without a file yet come first
		for _, l := range byID {
			p.Sessions = append(p.Sessions, Session{Agent: l.Agent, ID: l.SID, Title: "sesi baru", Mtime: l.Created, Tmux: l.Name})
		}
		p.Sessions = append(p.Sessions, files...)
		p.Active, p.Total = len(mine), len(p.Sessions)
		res.Projects = append(res.Projects, p)
	}
	return res
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.listProjects())
	case http.MethodPost:
		var req struct{ Path string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if err := s.projects.Add(req.Path); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"path": filepath.Clean(req.Path)})
	case http.MethodDelete:
		p := r.URL.Query().Get("path")
		live, _ := s.tm.List()
		for _, l := range live {
			if l.Project == p {
				http.Error(w, "masih ada sesi aktif di project ini; tutup sesinya dulu", http.StatusConflict)
				return
			}
		}
		if err := s.projects.Remove(p); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// session ids are interpolated into a shell command: keep them strictly alphanumeric + dash.
var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,80}$`)

// Extra flags are appended to the agent command (bash -lc / pwsh -Command): no quotes, spaces,
// $ ; & | ` @ , or other characters either shell would treat specially.
var validFlag = regexp.MustCompile(`^[A-Za-z0-9_./:=+-]{1,100}$`)

const maxFlags = 12

func (s *Server) liveByName(name string) *Live {
	live, _ := s.tm.List()
	for i := range live {
		if live[i].Name == name {
			return &live[i]
		}
	}
	return nil
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		name := r.URL.Query().Get("tmux")
		if s.liveByName(name) == nil {
			http.Error(w, "no such session", http.StatusNotFound)
			return
		}
		s.tm.Kill(name)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Project, Agent, ID string
		Flags              []string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if len(req.Flags) > maxFlags {
		http.Error(w, "terlalu banyak flag", http.StatusBadRequest)
		return
	}
	for _, f := range req.Flags {
		if !validFlag.MatchString(f) {
			http.Error(w, "flag tidak diizinkan: "+f+" (hanya huruf, angka dan _ . / : = + -)", http.StatusBadRequest)
			return
		}
	}
	agent := s.cfg.Agent(req.Agent)
	if agent == nil || !s.projects.Has(req.Project) || (req.ID != "" && !validID.MatchString(req.ID)) {
		http.Error(w, "invalid project, agent or id", http.StatusBadRequest)
		return
	}
	live, _ := s.tm.List()
	if req.ID != "" {
		for _, l := range live {
			if l.Project == req.Project && l.Agent == req.Agent && l.SID == req.ID {
				writeJSON(w, map[string]string{"tmux": l.Name})
				return
			}
		}
	}
	name := SessionName(req.Agent, req.ID)
	for _, l := range live {
		if l.Name == name { // same id prefix elsewhere: fall back to a random name
			name = SessionName(req.Agent, "")
		}
	}
	cmd := agent.New
	if req.ID != "" {
		cmd = strings.ReplaceAll(agent.Resume, "{id}", req.ID)
	}
	if len(req.Flags) > 0 {
		cmd += " " + strings.Join(req.Flags, " ")
	}
	if s.launch != nil && s.launch.prep != nil {
		cmd = s.launch.prep(req.Agent, cmd)
	}
	if err := s.tm.Start(name, req.Project, cmd, req.Project, req.Agent, req.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"tmux": name})
}
