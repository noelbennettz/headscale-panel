package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func selfSignedPair(t *testing.T, commonName string) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func writePair(t *testing.T, certPath, keyPath string, certPEM, keyPEM []byte) {
	t.Helper()
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
}

func servedCN(t *testing.T, store *certStore) string {
	t.Helper()
	cert := store.current.Load()
	if cert == nil || len(cert.Certificate) == 0 {
		t.Fatal("no certificate loaded")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf.Subject.CommonName
}

func waitForCN(t *testing.T, store *certStore, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if servedCN(t, store) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("served certificate CN = %q, want %q", servedCN(t, store), want)
}

func newTestStore(t *testing.T, cn string) (*certStore, string, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	certPEM, keyPEM := selfSignedPair(t, cn)
	writePair(t, certPath, keyPath, certPEM, keyPEM)
	store := &certStore{certPath: certPath, keyPath: keyPath}
	if err := store.load(); err != nil {
		t.Fatal(err)
	}
	return store, certPath, keyPath, keyPEM
}

func TestCertStoreReloadsChangedPair(t *testing.T) {
	store, certPath, keyPath, _ := newTestStore(t, "old")
	if got := servedCN(t, store); got != "old" {
		t.Fatalf("initial CN = %q", got)
	}
	certPEM, keyPEM := selfSignedPair(t, "new")
	writePair(t, certPath, keyPath, certPEM, keyPEM)
	if err := store.load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := servedCN(t, store); got != "new" {
		t.Fatalf("reloaded CN = %q", got)
	}
}

func TestCertStoreKeepsOldOnBadPair(t *testing.T) {
	store, certPath, keyPath, oldKeyPEM := newTestStore(t, "old")
	certPEM, _ := selfSignedPair(t, "new")
	writePair(t, certPath, keyPath, certPEM, oldKeyPEM)
	if err := store.load(); err == nil {
		t.Fatal("mismatched pair should fail")
	}
	if got := servedCN(t, store); got != "old" {
		t.Fatalf("CN after failed reload = %q, want old", got)
	}
}

func TestWatchCertificatesReloadsOnFileChange(t *testing.T) {
	store, certPath, keyPath, _ := newTestStore(t, "old")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchCertificates(ctx, store, 5*time.Millisecond)

	certPEM, keyPEM := selfSignedPair(t, "new")
	writePair(t, certPath, keyPath, certPEM, keyPEM)
	waitForCN(t, store, "new")
}

func TestWatchCertificatesRetriesAfterMismatch(t *testing.T) {
	store, certPath, keyPath, oldKeyPEM := newTestStore(t, "old")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchCertificates(ctx, store, 5*time.Millisecond)

	newCertPEM, newKeyPEM := selfSignedPair(t, "new")
	// ACME may replace the certificate before the key: the old pair must stay
	// in service until both files match.
	writePair(t, certPath, keyPath, newCertPEM, oldKeyPEM)
	time.Sleep(50 * time.Millisecond)
	if got := servedCN(t, store); got != "old" {
		t.Fatalf("CN with mismatched pair = %q, want old", got)
	}
	if err := os.WriteFile(keyPath, newKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForCN(t, store, "new")
}

func TestCertStoreConcurrentReloadAndRead(t *testing.T) {
	store, _, _, _ := newTestStore(t, "old")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchCertificates(ctx, store, time.Millisecond)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if err := store.load(); err != nil {
					t.Errorf("load: %v", err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if store.loadedDigest() == "" {
					t.Error("empty digest")
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				cert, err := store.getCertificate(nil)
				if err != nil {
					t.Errorf("getCertificate: %v", err)
					return
				}
				if _, err := x509.ParseCertificate(cert.Certificate[0]); err != nil {
					t.Errorf("parse served certificate: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestWatchCertificatesDisabled(t *testing.T) {
	store, certPath, keyPath, _ := newTestStore(t, "old")
	watchCertificates(context.Background(), store, 0) // returns immediately
	certPEM, keyPEM := selfSignedPair(t, "new")
	writePair(t, certPath, keyPath, certPEM, keyPEM)
	time.Sleep(20 * time.Millisecond)
	if got := servedCN(t, store); got != "old" {
		t.Fatalf("CN with watcher disabled = %q, want old", got)
	}
}
