// headscale-panel is a small web panel for a host-installed headscale server.
// It runs as an unprivileged user on the same host, talks to headscale through
// the headscale CLI over the local Unix socket, terminates TLS itself and only
// answers under one hidden path prefix.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/hsc"
	"headscale-panel/internal/version"
	"headscale-panel/internal/web"
)

type certStore struct {
	certPath string
	keyPath  string

	mu      sync.Mutex
	digest  string // fingerprint of the pair last loaded successfully
	current atomic.Pointer[tls.Certificate]
}

// load reads and parses the configured pair; on any error the current
// certificate stays in service.
func (c *certStore) load() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	certPEM, err := os.ReadFile(c.certPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", c.certPath, err)
	}
	keyPEM, err := os.ReadFile(c.keyPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", c.keyPath, err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	c.current.Store(&cert)
	c.digest = hashPair(certPEM, keyPEM)
	return nil
}

func (c *certStore) loadedDigest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.digest
}

func (c *certStore) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	cert := c.current.Load()
	if cert == nil {
		return nil, errors.New("no TLS certificate loaded")
	}
	return cert, nil
}

// hashPair fingerprints the raw certificate and key bytes, so the watcher
// notices content changes even when mtimes are preserved or files are swapped
// through symlinks.
func hashPair(certPEM, keyPEM []byte) string {
	h := sha256.New()
	h.Write(certPEM)
	h.Write([]byte{0})
	h.Write(keyPEM)
	return hex.EncodeToString(h.Sum(nil))
}

func filePairHash(certPath, keyPath string) (string, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", certPath, err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", keyPath, err)
	}
	return hashPair(certPEM, keyPEM), nil
}

// watchCertificates reloads the configured pair when its files change, so ACME
// renewals take effect without a restart or deploy hook. A half-written or
// mismatched pair keeps the old certificate and is retried when the files
// change again; interval <= 0 disables watching.
func watchCertificates(ctx context.Context, certs *certStore, interval time.Duration) {
	if interval <= 0 {
		return
	}
	var badState, lastReadErr string
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		state, err := filePairHash(certs.certPath, certs.keyPath)
		if err != nil {
			if err.Error() != lastReadErr {
				log.Printf("TLS certificate watch: %v", err)
				lastReadErr = err.Error()
			}
			continue
		}
		lastReadErr = ""
		if state == certs.loadedDigest() {
			badState = ""
			continue
		}
		if state == badState {
			continue
		}
		if err := certs.load(); err != nil {
			badState = state
			log.Printf("TLS reload failed, keeping the current certificate: %v", err)
			continue
		}
		badState = ""
		log.Printf("TLS certificate reloaded (files changed)")
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("headscale-panel: %v", err)
	}
}

func run() error {
	cfg, err := config.FromEnvironment()
	if err != nil {
		return err
	}

	state, err := auth.OpenState(cfg.StateDir)
	if err != nil {
		return err
	}

	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return fmt.Errorf("generate CSP nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)

	certs := &certStore{certPath: cfg.TLSCertPath, keyPath: cfg.TLSKeyPath}
	if err := certs.load(); err != nil {
		return fmt.Errorf("load TLS certificate: %w", err)
	}
	tlsControl := &web.TLSControl{
		Info: func() (web.TLSInfo, error) {
			return web.TLSInfoFromCertificate(certs.current.Load())
		},
		Reload: certs.load,
	}

	hs := hsc.New(cfg.HeadscaleBin, cfg.HeadscaleConfig, cfg.HeadscaleTimeout, cfg.StateDir)
	app, guard, err := web.New(cfg, state, hs, nonce, tlsControl)
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}
	defer listener.Close()

	tlsConfig := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"http/1.1"},
		GetCertificate: certs.getCertificate,
	}
	tlsListener := tls.NewListener(listener, tlsConfig)

	// SIGHUP reloads the certificate and key immediately; a bad pair keeps the
	// old one. The watcher picks up changed files on its own.
	sighup := make(chan os.Signal, 1)
	signal.Notify(sighup, syscall.SIGHUP)
	go func() {
		for range sighup {
			if err := certs.load(); err != nil {
				log.Printf("TLS reload failed, keeping the current certificate: %v", err)
				continue
			}
			log.Printf("TLS certificate reloaded")
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go watchCertificates(ctx, certs, cfg.TLSReloadInterval)

	host := displayHost(cfg.Listen)
	log.Printf("headscale-panel %s listening on https://%s%s/", version.Version, host, cfg.Path)
	if state.SetupPending() {
		log.Printf("first start: open this one-time link within an hour: %s", guard.SetupURL(host))
	} else {
		log.Printf("sign in at https://%s%s/login", host, cfg.Path)
	}

	serveErr := app.Listener(tlsListener, fiber.ListenConfig{
		DisableStartupMessage: true,
		GracefulContext:       ctx,
	})
	if serveErr != nil && !errors.Is(serveErr, context.Canceled) {
		return serveErr
	}
	return nil
}

// displayHost turns ":8443" or "0.0.0.0:8443" into a URL host to print.
func displayHost(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	switch host {
	case "", "0.0.0.0", "::":
		return "<host>:" + port
	}
	if net.ParseIP(host) != nil && host[len(host)-1] == ':' {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}
