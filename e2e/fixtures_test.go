package e2e

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const initialPolicy = `{
  "groups": { "group:dev": ["alice@"] },
  "tagOwners": { "tag:web": ["group:dev"] },
  "hosts": { "db": "10.0.0.5" },
  "acls": [ { "action": "accept", "src": ["group:dev"], "dst": ["tag:web:443"] } ]
}
`

const initialState = `{
  "users": [
    {"id":1,"name":"alice","display_name":"Alice Example","email":"alice@example.com","created_at":{"seconds":1767000000}},
    {"id":2,"name":"bob","created_at":{"seconds":1767100000}}
  ],
  "nodes": [
    {"id":1,"name":"laptop-hp","given_name":"laptop","user":{"id":1,"name":"alice"},"ip_addresses":["100.64.0.1","fd7a:115c:a1e0::1"],"online":true,"last_seen":{"seconds":1767225600},"expiry":{"seconds":1800000000},"created_at":{"seconds":1767000000},"tags":["tag:web"],"approved_routes":["192.168.1.0/24"],"available_routes":["192.168.1.0/24","10.10.0.0/16"],"subnet_routes":["192.168.1.0/24"]}
  ],
  "keys": [
    {"id":1,"key":"hskey-auth-e2e-existing","user":{"id":1,"name":"alice"},"reusable":true,"ephemeral":false,"used":false,"expiration":{"seconds":1800000000},"created_at":{"seconds":1767000000},"acl_tags":["tag:mobile"]}
  ],
  "policy": "",
  "next_user": 3, "next_node": 2, "next_key": 2
}`

func writeFixtures() error {
	state := strings.Replace(initialState, `"policy": ""`, `"policy": `+jsonQuote(initialPolicy), 1)
	if err := os.WriteFile(statePath, []byte(state), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(recPath, []byte(`[{"name":"grafana.example.com","type":"A","value":"100.64.0.3"}]`+"\n"), 0o644); err != nil {
		return err
	}
	cfg := `dns:
  magic_dns: true
  base_domain: example.com
  override_local_dns: true
  nameservers:
    global:
      - 1.1.1.1
    split:
      corp.example.com:
        - 10.0.0.53
  search_domains:
    - corp.example.com
  extra_records_path: ` + recPath + "\n"
	return os.WriteFile(cfgPath, []byte(cfg), 0o600)
}

func writeCert() (string, string, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "e2e-panel"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(48 * time.Hour),
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	certPath := filepath.Join(tempDir, "cert.pem")
	keyPath := filepath.Join(tempDir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

func waitForSetupToken(logFile string) (string, error) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ := os.ReadFile(logFile)
		text := string(raw)
		if i := strings.Index(text, "/setup?token="); i >= 0 {
			rest := text[i+len("/setup?token="):]
			for j, r := range rest {
				if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
					return rest[:j], nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	raw, _ := os.ReadFile(logFile)
	return "", fmt.Errorf("setup token not found; log:\n%s", raw)
}

func jsonQuote(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func loadState(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	return state
}
