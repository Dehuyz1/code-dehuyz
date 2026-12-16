package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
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

func main() {
	cfgPath := flag.String("config", "/etc/code-dehuyz/config.json", "config file")
	hashPw := flag.Bool("hash-password", false, "read a password from stdin, print its bcrypt hash")
	genSecret := flag.Bool("gen-secret", false, "print a random 32-byte hex secret")
	flag.Parse()

	if *hashPw {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		h, err := bcrypt.GenerateFromPassword([]byte(strings.TrimRight(line, "\r\n")), bcrypt.DefaultCost)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(h))
		return
	}
	if *genSecret {
		b := make([]byte, 32)
		rand.Read(b)
		fmt.Println(hex.EncodeToString(b))
		return
	}

	cfg, err := LoadConfig(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	auth := NewAuth(cfg)
	auth.cfgPath = *cfgPath
	conf := filepath.Join(os.TempDir(), "code-dehuyz-tmux.conf")
	if err := os.WriteFile(conf, tmuxConf, 0o644); err != nil {
		log.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	srv := &Server{
		cfg:        cfg,
		auth:       auth,
		tm:         &Tmux{Socket: "codedeck", Conf: conf},
		projects:   LoadProjectStore(cfg.ProjectsFile),
		claudeRoot: filepath.Join(home, ".claude", "projects"),
		ompRoot:    filepath.Join(home, ".omp", "agent", "sessions"),
	}
	go func() {
		for {
			cleanupPaste(cfg.PasteDir, time.Now())
			srv.purgeTrash(time.Now())
			time.Sleep(time.Hour)
		}
	}()

	webFS, _ := fs.Sub(webFiles, "web")
	if loginHTML, err = fs.ReadFile(webFS, "login.html"); err != nil {
		log.Fatal(err)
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
	log.Printf("listening on %s", cfg.Listen)
	log.Fatal(http.ListenAndServe(cfg.Listen, auth.Middleware(mux)))
}
