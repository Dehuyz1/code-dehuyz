//go:build !windows

package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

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
	log.Fatal(serve(cfg, auth, &Tmux{Socket: "codedeck", Conf: conf}, nil))
}
