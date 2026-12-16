package main

import (
	"bufio"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

//go:embed web
var webFiles embed.FS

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
	conf := filepath.Join(os.TempDir(), "code-dehuyz-tmux.conf")
	if err := os.WriteFile(conf, tmuxConf, 0o644); err != nil {
		log.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	srv := &Server{
		cfg:        cfg,
		tm:         &Tmux{Socket: "codedeck", Conf: conf},
		projects:   LoadProjectStore(cfg.ProjectsFile),
		claudeRoot: filepath.Join(home, ".claude", "projects"),
		ompRoot:    filepath.Join(home, ".omp", "agent", "sessions"),
	}
	go func() {
		for {
			cleanupPaste(cfg.PasteDir, time.Now())
			time.Sleep(time.Hour)
		}
	}()

	webFS, _ := fs.Sub(webFiles, "web")
	if loginHTML, err = fs.ReadFile(webFS, "login.html"); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", noCache(http.FileServerFS(webFS)))
	mux.HandleFunc("/login", auth.HandleLogin)
	mux.HandleFunc("/api/projects", srv.handleProjects)
	mux.HandleFunc("/api/sessions", srv.handleSessions)
	mux.HandleFunc("/api/upload", srv.handleUpload)
	mux.HandleFunc("/api/fs/list", srv.handleFsList)
	mux.HandleFunc("/api/fs/download", srv.handleFsDownload)
	mux.HandleFunc("/api/fs/mkdir", srv.handleFsMkdir)
	mux.HandleFunc("/ws/term", srv.handleTerm)
	log.Printf("listening on %s", cfg.Listen)
	log.Fatal(http.ListenAndServe(cfg.Listen, auth.Middleware(mux)))
}
