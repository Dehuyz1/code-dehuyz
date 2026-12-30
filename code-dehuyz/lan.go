package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"log"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"
)

// Optional LAN door (config "lan", e.g. "0.0.0.0:8443"): the same app over self-signed HTTPS.
// Browsers warn once; TLS is still needed so the password is not readable on the Wi-Fi and
// clipboard paste works (it needs a secure context).

func serveLAN(addr, certPath string, h http.Handler) {
	cert, err := lanCert(certPath)
	if err != nil {
		log.Printf("lan: certificate: %v", err)
		return
	}
	s := &http.Server{
		Addr: addr, Handler: lanHandler(h), ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}},
		// HTTP/2 has no Upgrade, which the terminal WebSocket needs
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){},
	}
	log.Printf("lan: listening on https://%s", addr)
	for range 15 { // during a self-update the old process still holds the port for a moment
		log.Printf("lan: %v", s.ListenAndServeTLS("", "")) // the local address keeps working
		time.Sleep(2 * time.Second)
	}
}

// lanHandler keeps the this-PC-only endpoints off the network and drops the proxy header a
// client could forge to dodge the login lockout.
func lanHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" || strings.HasPrefix(r.URL.Path, "/api/local/") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.Header.Del("CF-Connecting-IP")
		next.ServeHTTP(w, r)
	})
}

// sameOriginTLS accepts our own page on the LAN door whatever the PC's current DHCP address is.
func sameOriginTLS(r *http.Request) bool {
	return r.TLS != nil && r.Header.Get("Origin") == "https://"+r.Host
}

// lanCert loads the certificate, creating it on first use so phones keep trusting the same one.
func lanCert(path string) (tls.Certificate, error) {
	if b, err := os.ReadFile(path); err == nil {
		return tls.X509KeyPair(b, b)
	} else if !os.IsNotExist(err) {
		return tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "code-dehuyz LAN"}, DNSNames: []string{"code-dehuyz.local"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})...)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(b, b)
}
