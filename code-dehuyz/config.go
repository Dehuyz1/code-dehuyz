package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
)

type Agent struct {
	Name     string   `json:"name"`
	New      string   `json:"new"`
	Resume   string   `json:"resume"`
	Sessions string   `json:"sessions"`
	Flags    []string `json:"flags,omitempty"` // offered as checkboxes in the "opsi…" dialog, e.g. --chrome
}

type Config struct {
	Listen       string   `json:"listen"`
	Origin       string   `json:"origin"`
	Origins      []string `json:"origins,omitempty"` // extra page origins, e.g. https://pc.tailnet.ts.net via tailscale serve
	LAN          string   `json:"lan,omitempty"`     // extra self-signed HTTPS listener for the home network, e.g. 0.0.0.0:8443
	ProjectsRoot string   `json:"projects_root"`     // start folder of the project picker
	ProjectsFile string   `json:"projects_file"`     // hand-picked project list
	PasteDir     string   `json:"paste_dir"`
	PasswordHash string   `json:"password_hash"`
	Secret       string   `json:"secret"`
	Agents       []Agent  `json:"agents"`
	NoUpdate     bool     `json:"no_update,omitempty"` // Windows app: never update itself
	Insecure     bool     `json:"insecure"`            // dev only: cookie without Secure (plain http on 127.0.0.1)
}

func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{Listen: "127.0.0.1:8160", ProjectsRoot: "/home/project", ProjectsFile: "/var/lib/code-dehuyz/projects.json", PasteDir: "/tmp/code-dehuyz-paste"}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if c.PasswordHash == "" || len(c.Secret) < 32 || c.Origin == "" || len(c.Agents) == 0 {
		return nil, errors.New("config: password_hash, secret (>=32 chars), origin and agents are required")
	}
	return c, nil
}

func (c *Config) Agent(name string) *Agent {
	for i := range c.Agents {
		if c.Agents[i].Name == name {
			return &c.Agents[i]
		}
	}
	return nil
}

// originOK reports whether a browser page at origin o may open terminals.
func (c *Config) originOK(o string) bool {
	if o == "" {
		return false
	}
	return o == c.Origin || slices.Contains(c.Origins, o)
}
