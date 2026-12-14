// headscale-panel is a small web panel for a host-installed headscale server.
// It runs as an unprivileged user on the same host, talks to headscale through
// the headscale CLI over the local Unix socket, terminates TLS itself and only
// answers under one hidden path prefix.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/hsc"
	"headscale-panel/internal/version"
	"headscale-panel/internal/web"
)

type certStore struct {
	current atomic.Pointer[tls.Certificate]
}

func (c *certStore) load(certPath, keyPath string) error {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return err
	}
	c.current.Store(&cert)
	return nil
}

func (c *certStore) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	cert := c.current.Load()
	if cert == nil {
		return nil, errors.New("no TLS certificate loaded")
	}
	return cert, nil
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

	certs := &certStore{}
	if err := certs.load(cfg.TLSCertPath, cfg.TLSKeyPath); err != nil {
		return fmt.Errorf("load TLS certificate: %w", err)
	}
	tlsControl := &web.TLSControl{
		Info: func() (web.TLSInfo, error) {
			return web.TLSInfoFromCertificate(certs.current.Load())
		},
		Reload: func() error {
			return certs.load(cfg.TLSCertPath, cfg.TLSKeyPath)
		},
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

	// SIGHUP reloads the certificate and key; a bad pair keeps the old one.
	sighup := make(chan os.Signal, 1)
	signal.Notify(sighup, syscall.SIGHUP)
	go func() {
		for range sighup {
			if err := certs.load(cfg.TLSCertPath, cfg.TLSKeyPath); err != nil {
				log.Printf("TLS reload failed, keeping the current certificate: %v", err)
				continue
			}
			log.Printf("TLS certificate reloaded")
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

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
