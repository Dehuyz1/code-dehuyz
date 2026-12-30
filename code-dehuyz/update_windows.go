package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Self-update. The app only trusts manifests signed with the release key (deploy/sign), so the
// download host cannot push code. An update waits until no session runs, then the old process
// swaps the exe, starts the new one and watches it: if it does not answer, the old exe comes back.

// set by deploy/build-windows.sh; "0" (plain go build) never updates
var version = "0"

var (
	updateURL = "https://github.com/Dehuyz1/code-dehuyz/releases"
	updateKey = "moaSQsvrW42lcGO/0FZruFuoI99q3KFkcyZ7wA75Wzk="
)

const (
	updateEvery = 6 * time.Hour
	updateMax   = 100 << 20
)

func myVersion() int { v, _ := strconv.Atoi(version); return v }

type manifest struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

// parseManifest returns the manifest only if it carries a valid signature by key.
func parseManifest(b []byte, key string) (manifest, error) {
	var env struct{ Payload, Sig string }
	var m manifest
	if err := json.Unmarshal(b, &env); err != nil {
		return m, err
	}
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return m, errors.New("bad public key")
	}
	sig, err := base64.StdEncoding.DecodeString(env.Sig)
	if err != nil || !ed25519.Verify(pub, append([]byte("dehuyz-update\n"), env.Payload...), sig) {
		return m, errors.New("signature does not match")
	}
	if err := json.Unmarshal([]byte(env.Payload), &m); err != nil {
		return m, err
	}
	if m.Version < 1 || m.Size < 1 || m.Size > updateMax {
		return m, errors.New("bad manifest")
	}
	return m, nil
}

type updater struct {
	exe, dir string // the running exe; where downloads wait
	mux      *ConMux
	stop     func() // closes the listener and takes the tray icon away
	addr     string

	mu    sync.Mutex
	ready int // version downloaded and checked, 0 = none
	busy  bool
}

func (u *updater) staged(v int) string { return filepath.Join(u.dir, fmt.Sprintf("dehuyz-%d.exe", v)) }

func (u *updater) pending() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.ready
}

// loop checks for updates and installs a waiting one as soon as no session runs.
func (u *updater) loop() {
	time.Sleep(3 * time.Second)
	os.Remove(u.exe + ".old") // left by the last update
	var last time.Time
	for {
		if time.Since(last) >= updateEvery {
			last = time.Now()
			if err := u.check(); err != nil {
				log.Printf("update: %v", err) // offline is normal; next round tries again
			}
		}
		if u.pending() != 0 {
			if err := u.apply(false); err != nil {
				log.Printf("update: %v", err)
			}
		}
		time.Sleep(30 * time.Second)
	}
}

func fetch(url string, max int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New(url + ": too large")
	}
	return b, err
}

// check downloads a newer version, if there is one, and marks it ready.
func (u *updater) check() error {
	b, err := fetch(updateURL+"/latest/download/latest.json", 64<<10)
	if err != nil {
		return err
	}
	m, err := parseManifest(b, updateKey)
	if err != nil {
		return err
	}
	failed, _ := os.ReadFile(filepath.Join(u.dir, "failed"))
	if m.Version <= myVersion() || m.Version == u.pending() {
		return nil
	}
	if strings.TrimSpace(string(failed)) == strconv.Itoa(m.Version) {
		log.Printf("update: version %d did not start here before; waiting for the next one", m.Version)
		return nil
	}
	exe, err := fetch(fmt.Sprintf("%s/download/v%d/dehuyz.exe", updateURL, m.Version), m.Size)
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(exe); hex.EncodeToString(sum[:]) != m.SHA256 {
		return errors.New("download does not match its checksum")
	}
	os.RemoveAll(u.dir) // older downloads that were never installed
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(u.staged(m.Version), exe, 0o700); err != nil {
		return err
	}
	if got := exeVersion(u.staged(m.Version)); got != m.Version {
		return fmt.Errorf("version %d does not run here (answered %d)", m.Version, got)
	}
	u.mu.Lock()
	u.ready = m.Version
	u.mu.Unlock()
	log.Printf("update: version %d ready", m.Version)
	return nil
}

// exeVersion asks an exe of this app for its version; 0 if it does not answer.
func exeVersion(path string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return 0
	}
	v, _ := strconv.Atoi(string(bytes.TrimSpace(out)))
	return v
}

// apply installs the waiting version and ends this process. With sessions running it does
// nothing unless force, which closes them.
func (u *updater) apply(force bool) error {
	u.mu.Lock()
	v := u.ready
	if v == 0 || u.busy {
		u.mu.Unlock()
		return nil
	}
	u.busy = true
	u.mu.Unlock()
	undo := func(err error) error {
		u.mux.Reopen()
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
		return err
	}
	if !u.mux.Shut(force) {
		return undo(nil)
	}
	old, next := u.exe+".old", u.exe+".new"
	if err := copyFile(u.staged(v), next); err != nil {
		return undo(err)
	}
	os.Remove(old)
	if err := os.Rename(u.exe, old); err != nil { // Windows lets a running exe be renamed, not replaced
		return undo(err)
	}
	if err := os.Rename(next, u.exe); err != nil {
		os.Rename(old, u.exe)
		return undo(err)
	}
	log.Printf("update: starting version %d", v)
	u.stop() // frees the port; from here this process only watches the new one and exits
	p, err := spawnServer(u.exe)
	if err == nil && answers("http://"+u.addr+"/login", 20*time.Second) {
		os.Exit(0)
	}
	log.Printf("update: version %d did not start (%v); going back", v, err)
	if p != nil {
		p.Kill()
		p.Wait()
	}
	os.WriteFile(filepath.Join(u.dir, "failed"), []byte(strconv.Itoa(v)), 0o600)
	os.Remove(u.exe)
	if err := os.Rename(old, u.exe); err != nil {
		log.Printf("update: %v", err)
	}
	spawnServer(u.exe)
	os.Exit(1)
	return nil
}

func answers(url string, wait time.Duration) bool {
	// no kept-alive connections: one could still lead to this process, the old server
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if resp, err := c.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
	}
	return false
}
