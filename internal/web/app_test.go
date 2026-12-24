package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/hsc"
)

const testBase = "/0123456789abcdef0123456789abcdef"

const fakeScript = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$FAKE_LOG"
if [[ ${1:-} == "--config" ]]; then shift 2; fi
cmd="$1 ${2:-}"
cmd=${cmd% }
case "$cmd" in
  "nodes list") printf '%s\n' '[{"id":1,"name":"laptop-hp","given_name":"laptop","user":{"id":1,"name":"alice"},"ip_addresses":["100.64.0.1"],"online":true,"last_seen":{"seconds":1767225600},"expiry":{"seconds":1800000000},"tags":["tag:mobile"],"approved_routes":["192.168.1.0/24"],"available_routes":["192.168.1.0/24"]},{"id":2,"name":"phone-bob","given_name":"phone","user":{"id":2,"name":"bob"},"ip_addresses":["100.64.0.2"],"online":false,"last_seen":{"seconds":1767225600},"expiry":{"seconds":1800000000},"tags":["tag:mobile"],"approved_routes":[],"available_routes":[]}]' ;;
  "users list") printf '%s\n' '[{"id":1,"name":"alice","created_at":{"seconds":1767000000}},{"id":2,"name":"bob","created_at":{"seconds":1767000100}}]' ;;
  "preauthkeys list") printf '%s\n' '[{"id":4,"key":"hskey-auth-xx-***","user":{"id":1,"name":"alice"},"reusable":true,"expiration":{"seconds":1767312000}},{"id":6,"key":"hskey-auth-yy-***","user":{"id":2,"name":"bob"},"reusable":false,"expiration":{"seconds":1767312000}}]' ;;
  "preauthkeys create") printf '%s\n' '{"id":5,"key":"hskey-auth-full-secret"}' ;;
  version) printf 'headscale version v0.29.7\n' ;;
  "policy get")
    if [[ -n "${FAKE_NO_POLICY:-}" ]]; then
      printf 'Error: loading ACL policy: rpc error: code = Unknown desc = loading ACL from database: acl policy not found\n' >&2
      exit 1
    fi
    printf '{"acls":[]}\n' ;;
  *) printf 'ok\n' ;;
esac
`

type harness struct {
	app       *fiber.App
	state     *auth.State
	log       string
	cfgPath   string
	recPath   string
	reloads   *int
	reloadErr error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithConfig(t, nil)
}

func newHarnessWithConfig(t *testing.T, mutate func(*config.Config)) *harness {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "headscale")
	if err := os.WriteFile(bin, []byte(fakeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_LOG", log)
	state, err := auth.OpenState(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	recPath := filepath.Join(dir, "extra-records.json")
	if err := os.WriteFile(recPath, []byte(`[{"name":"grafana.example.com","type":"A","value":"100.64.0.3"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "headscale.yaml")
	configYAML := `dns:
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
	if err := os.WriteFile(cfgPath, []byte(configYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Listen:           "127.0.0.1:0",
		TLSCertPath:      "cert",
		TLSKeyPath:       "key",
		Path:             testBase,
		StateDir:         filepath.Join(dir, "state"),
		HeadscaleBin:     bin,
		HeadscaleConfig:  cfgPath,
		HeadscaleTimeout: 5 * time.Second,
		UnknownPath:      config.UnknownPath404,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	reloads := 0
	h := &harness{state: state, log: log, cfgPath: cfgPath, recPath: recPath, reloads: &reloads}
	tlsControl := &TLSControl{
		Info: func() (TLSInfo, error) {
			return TLSInfo{Subject: "CN=test", Issuer: "CN=test", Names: []string{"test"}, DaysLeft: 42, SelfSigned: true}, nil
		},
		Reload: func() error {
			reloads++
			return h.reloadErr
		},
	}
	hs := hsc.New(bin, cfg.HeadscaleConfig, 5*time.Second, cfg.StateDir)
	app, _, err := New(cfg, state, hs, "testnonce", tlsControl)
	if err != nil {
		t.Fatal(err)
	}
	h.app = app
	return h
}

func (h *harness) do(req *http.Request) *http.Response {
	resp, err := h.app.Test(req, fiber.TestConfig{Timeout: 5 * time.Second})
	if err != nil {
		panic(err)
	}
	return resp
}

func (h *harness) setupAndLogin(t *testing.T) (session, csrf string) {
	t.Helper()
	token := h.state.SetupLinkToken()
	resp := h.do(httptest.NewRequest(http.MethodGet, testBase+"/setup?token="+token, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup page = %d", resp.StatusCode)
	}
	setupCSRF := cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()

	form := url.Values{
		"token": {token}, "csrf": {setupCSRF}, "username": {"admin"},
		"password": {"long-enough-password"}, "confirm": {"long-enough-password"},
	}
	resp = h.do(formRequest(http.MethodPost, testBase+"/setup", form, auth.CookieCSRF+"="+setupCSRF))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("setup post = %d", resp.StatusCode)
	}
	resp.Body.Close()

	resp = h.do(httptest.NewRequest(http.MethodGet, testBase+"/login", nil))
	loginCSRF := cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()

	form = url.Values{
		"next": {testBase + "/"}, "csrf": {loginCSRF},
		"username": {"admin"}, "password": {"long-enough-password"},
	}
	resp = h.do(formRequest(http.MethodPost, testBase+"/login", form, auth.CookieCSRF+"="+loginCSRF))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login post = %d", resp.StatusCode)
	}
	session = cookieValue(resp, auth.CookieSession)
	csrf = cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()
	if session == "" || csrf == "" {
		t.Fatalf("missing cookies after login: session=%q csrf=%q", session, csrf)
	}
	return session, csrf
}

func formRequest(method, path string, values url.Values, cookies ...string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cookies {
		req.Header.Add("Cookie", cookie)
	}
	return req
}

func jsonRequest(method, path, body string, cookies ...string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		req.Header.Add("Cookie", cookie)
	}
	return req
}

func cookieValue(resp *http.Response, name string) string {
	for _, cookie := range resp.Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func bodyText(t *testing.T, resp *http.Response) string {
	t.Helper()
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
