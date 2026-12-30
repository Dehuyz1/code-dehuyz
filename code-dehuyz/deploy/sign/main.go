// Command sign makes the signed update manifest for a Windows release.
//
//	go run ./deploy/sign -pub                      create the key if needed, print its public half
//	go run ./deploy/sign <version> <exe> <out>     write the manifest for exe
//
// The private key lives outside the repo (~/.dehuyz/update.key, or $DEHUYZ_UPDATE_KEY). Whoever
// has it can push code to every installed app; without it no app accepts an update any more.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
)

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	pubOnly := len(args) == 1 && args[0] == "-pub"
	key, err := loadKey(pubOnly)
	if err != nil {
		log.Fatal(err)
	}
	if pubOnly {
		fmt.Println(base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
		return
	}
	if len(args) != 3 {
		log.Fatal("usage: sign -pub | sign <version> <exe> <out>")
	}
	v, err := strconv.Atoi(args[0])
	if err != nil || v < 1 {
		log.Fatal("version must be a positive number")
	}
	exe, err := os.ReadFile(args[1])
	if err != nil {
		log.Fatal(err)
	}
	sum := sha256.Sum256(exe)
	payload, _ := json.Marshal(map[string]any{"version": v, "sha256": hex.EncodeToString(sum[:]), "size": len(exe)})
	out, _ := json.Marshal(map[string]string{
		"payload": string(payload),
		"sig":     base64.StdEncoding.EncodeToString(ed25519.Sign(key, append([]byte("dehuyz-update\n"), payload...))),
	})
	if err := os.WriteFile(args[2], out, 0o644); err != nil {
		log.Fatal(err)
	}
}

func loadKey(create bool) (ed25519.PrivateKey, error) {
	path := os.Getenv("DEHUYZ_UPDATE_KEY")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, ".dehuyz", "update.key")
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && create {
		b = make([]byte, ed25519.SeedSize)
		rand.Read(b)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(b)), 0o600); err != nil {
			return nil, err
		}
		return ed25519.NewKeyFromSeed(b), nil
	}
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(string(b))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("broken key file: " + path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
