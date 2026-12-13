package gateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ai-access-gateway/internal/config"
)

// An opt-in browser fixture backed by the real, isolated Harness web process.
// It grants a test identity only in this test executable, never in Gateway.
func TestHarnessUIIntegration(t *testing.T) {
	if os.Getenv("HARNESS_UI_TEST") != "1" {
		t.Skip("opt-in browser fixture")
	}
	tpl, err := ParseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	address, public, upstream, bootstrap := "127.0.0.1:3089", "http://127.0.0.1:3089", "http://127.0.0.1:3085", "http://127.0.0.1:3086"
	if os.Getenv("HARNESS_UI_DOCKER") == "1" {
		address, public, upstream, bootstrap = ":3089", "http://gateway-fixture:3089", "http://harness-web:3080", "http://harness-web:3082"
	}
	secure := os.Getenv("HARNESS_UI_HTTPS") == "1"
	if secure {
		address, public = ":443", "https://ai.neurodock.ru"
	}
	app := &App{tpl: tpl, cfg: Config{PublicURL: harnessURL(t, public), Harness: config.HarnessConfig{
		Upstream: harnessURL(t, upstream), BootstrapURL: harnessURL(t, bootstrap), BootstrapKey: strings.Repeat("b", 64),
	}}}
	mux := http.NewServeMux()
	app.registerHarnessRoutes(mux)
	done := make(chan struct{}, 1)
	mux.HandleFunc("/test/complete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		done <- struct{}{}
		w.WriteHeader(204)
	})
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	if secure {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"ai.neurodock.ru"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		listener = tls.NewListener(listener, &tls.Config{MinVersion: tls.VersionTLS12,
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mux.ServeHTTP(w, harnessAdmin(r)) }), ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	go server.Serve(listener)
	t.Log("Harness browser fixture ready")
	select {
	case <-done:
	case <-time.After(45 * time.Minute):
		t.Fatal("browser fixture timed out")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(ctx)
}
