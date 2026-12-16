package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ProjectStore is the hand-picked list of project folders, persisted as a JSON array.
type ProjectStore struct {
	file string
	mu   sync.Mutex
	list []string
}

func LoadProjectStore(file string) *ProjectStore {
	ps := &ProjectStore{file: file}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &ps.list)
	}
	return ps
}

func (ps *ProjectStore) List() []string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return append([]string(nil), ps.list...)
}

func (ps *ProjectStore) Has(p string) bool {
	for _, q := range ps.List() {
		if q == p {
			return true
		}
	}
	return false
}

func (ps *ProjectStore) Add(p string) error {
	if p == "" || !filepath.IsAbs(p) {
		return errors.New("path harus absolut, mis. /home/project/app")
	}
	p = filepath.Clean(p)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return errors.New("folder tidak ditemukan: " + p)
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	for _, q := range ps.list {
		if q == p {
			return nil
		}
	}
	ps.list = append(ps.list, p)
	sort.Strings(ps.list)
	return ps.save()
}

func (ps *ProjectStore) Remove(p string) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	keep := ps.list[:0]
	for _, q := range ps.list {
		if q != p {
			keep = append(keep, q)
		}
	}
	ps.list = keep
	return ps.save()
}

// save writes atomically so a crash never leaves a truncated list. Caller holds mu.
func (ps *ProjectStore) save() error {
	if err := os.MkdirAll(filepath.Dir(ps.file), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(ps.list, "", "  ")
	tmp := ps.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ps.file)
}
