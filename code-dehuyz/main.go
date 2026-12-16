package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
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
	mux := http.NewServeMux()
	mux.HandleFunc("/login", auth.HandleLogin)
	log.Printf("listening on %s", cfg.Listen)
	log.Fatal(http.ListenAndServe(cfg.Listen, auth.Middleware(mux)))
}
