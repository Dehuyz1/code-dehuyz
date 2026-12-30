package main

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

//go:embed web
var webFiles embed.FS

var assetRef = regexp.MustCompile(`(href|src)="/([^"?]+\.(?:css|js))"`)

// versionAssets appends ?v=<content hash> to local .css/.js references, because Cloudflare
// overrides our Cache-Control on those files with a 4h browser TTL.
func versionAssets(fsys fs.FS, html []byte) []byte {
	return assetRef.ReplaceAllFunc(html, func(m []byte) []byte {
		sm := assetRef.FindSubmatch(m)
		data, err := fs.ReadFile(fsys, string(sm[2]))
		if err != nil {
			return m
		}
		sum := sha256.Sum256(data)
		return []byte(fmt.Sprintf(`%s="/%s?v=%x"`, sm[1], sm[2], sum[:5]))
	})
}

// staticHandler serves the embedded UI; "/" gets index.html with versioned asset URLs.
func staticHandler(webFS fs.FS) http.Handler {
	index, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		log.Fatal(err)
	}
	index = versionAssets(webFS, index)
	files := http.FileServerFS(webFS)
	return noCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(index)
			return
		}
		files.ServeHTTP(w, r)
	}))
}

// noCache makes browsers revalidate the small embedded UI after each deploy.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// serve wires the HTTP server around a session multiplexer; launch is non-nil in local mode.
func serve(cfg *Config, auth *Auth, tm Mux, launch *launcher) error {
	home, _ := os.UserHomeDir()
	srv := &Server{
		cfg:        cfg,
		auth:       auth,
		tm:         tm,
		projects:   LoadProjectStore(cfg.ProjectsFile),
		claudeRoot: filepath.Join(home, ".claude", "projects"),
		ompRoot:    filepath.Join(home, ".omp", "agent", "sessions"),
		agyRoot:    filepath.Join(home, ".gemini", "antigravity-cli"),
		launch:     launch,
	}
	go func() {
		for {
			cleanupPaste(cfg.PasteDir, time.Now())
			srv.purgeTrash(time.Now())
			time.Sleep(time.Hour)
		}
	}()

	webFS, _ := fs.Sub(webFiles, "web")
	var err error
	if loginHTML, err = fs.ReadFile(webFS, "login.html"); err != nil {
		return err
	}
	loginHTML = versionAssets(webFS, loginHTML)
	mux := http.NewServeMux()
	mux.Handle("/", staticHandler(webFS))
	mux.HandleFunc("/login", auth.HandleLogin)
	mux.HandleFunc("/api/projects", srv.handleProjects)
	mux.HandleFunc("/api/sessions", srv.handleSessions)
	mux.HandleFunc("/api/sessions/trash", srv.handleTrash)
	mux.HandleFunc("/api/trash", srv.handleTrashList)
	mux.HandleFunc("/api/trash/restore", srv.handleTrashRestore)
	mux.HandleFunc("/api/upload", srv.handleUpload)
	mux.HandleFunc("/api/fs/list", srv.handleFsList)
	mux.HandleFunc("/api/fs/download", srv.handleFsDownload)
	mux.HandleFunc("/api/fs/mkdir", srv.handleFsMkdir)
	mux.HandleFunc("/api/fs/upload", srv.handleFsUpload)
	mux.HandleFunc("/ws/term", srv.handleTerm)
	mux.HandleFunc("/api/account/", auth.HandleAccount)
	mux.HandleFunc("/api/system", srv.handleSystem)
	mux.HandleFunc("/api/local/sessions", srv.handleLocalSessions)
	mux.HandleFunc("/api/local/send", srv.handleLocalSend)
	mux.HandleFunc("/api/local/password", srv.handleLocalPassword)
	if launch != nil {
		mux.HandleFunc("/auth", srv.handleAuthLink)
		mux.HandleFunc("/api/local/launch", srv.handleLaunch)
		mux.HandleFunc("/api/local/stop", srv.handleStop)
		mux.HandleFunc("/api/update", srv.handleUpdate)
	}
	log.Printf("listening on %s", cfg.Listen)
	h := auth.Middleware(mux)
	if cfg.LAN != "" {
		go serveLAN(cfg.LAN, filepath.Join(filepath.Dir(auth.cfgPath), "lan.pem"), h)
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if launch != nil && launch.ready != nil {
		go launch.ready(ln)
	}
	return http.Serve(ln, h)
}
