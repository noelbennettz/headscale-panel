package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
)

func TestDNSStatusAndSave(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	req := jsonRequest(http.MethodGet, testBase+"/api/dns", "", cookies...)
	resp := h.do(req)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dns status = %d %s", resp.StatusCode, body)
	}
	var status struct {
		Available        bool   `json:"available"`
		Editable         bool   `json:"editable"`
		ExtraRecordsPath string `json:"extra_records_path"`
		Settings         struct {
			MagicDNS    bool                `json:"magic_dns"`
			BaseDomain  string              `json:"base_domain"`
			Nameservers []string            `json:"nameservers"`
			SplitDNS    map[string][]string `json:"split_dns"`
		} `json:"settings"`
		Records []struct {
			Name string `json:"name"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(body), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Available || !status.Editable || status.Settings.BaseDomain != "example.com" || !status.Settings.MagicDNS {
		t.Fatalf("unexpected dns status: %s", body)
	}
	if status.ExtraRecordsPath != h.recPath || len(status.Records) != 1 || status.Records[0].Name != "grafana.example.com" {
		t.Fatalf("unexpected records/path: %s", body)
	}

	put := func(records string) *http.Response {
		req := jsonRequest(http.MethodPut, testBase+"/api/dns/records", `{"records":`+records+`}`, cookies...)
		req.Header.Set("X-CSRF-Token", csrf)
		return h.do(req)
	}

	resp = put(`[{"name":"b.example.com","type":"A","value":"100.64.0.4"},{"name":"a.example.com","type":"AAAA","value":"fd7a:115c:a1e0::9"}]`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save dns = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()
	raw, err := os.ReadFile(h.recPath)
	if err != nil {
		t.Fatal(err)
	}
	var written []map[string]string
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 || written[0]["name"] != "a.example.com" || written[0]["type"] != "AAAA" || written[1]["name"] != "b.example.com" {
		t.Fatalf("written records = %v", written)
	}

	for _, bad := range []string{
		`[{"name":"x.example.com","type":"CNAME","value":"example.com"}]`,
		`[{"name":"x.example.com","type":"A","value":"fd7a::1"}]`,
		`[{"name":"x.example.com","type":"A","value":"100.64.0.1"},{"name":"X.example.com","type":"A","value":"100.64.0.2"}]`,
	} {
		resp = put(bad)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("bad records %s = %d, want 400", bad, resp.StatusCode)
		}
		resp.Body.Close()
	}

	if err := os.Chmod(h.recPath, 0o400); err != nil {
		t.Fatal(err)
	}
	req = jsonRequest(http.MethodGet, testBase+"/api/dns", "", cookies...)
	resp = h.do(req)
	body = bodyText(t, resp)
	if !strings.Contains(body, `"editable":false`) || !strings.Contains(body, "not writable") {
		t.Fatalf("locked dns status = %s", body)
	}
	resp = put(`[]`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("save on locked file = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRegisterNode(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	req := jsonRequest(http.MethodPost, testBase+"/api/nodes/register",
		`{"key":"https://panel.example.com/register/req-key-123","user":"alice"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp := h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()
	raw, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "auth register --user alice --auth-id req-key-123") {
		t.Fatalf("register argv missing: %s", raw)
	}

	for _, bad := range []string{
		`{"key":"","user":"alice"}`,
		`{"key":"https://panel.example.com/register/","user":"alice"}`,
		`{"key":"has space","user":"alice"}`,
		`{"key":"req-key","user":"-bad"}`,
	} {
		req = jsonRequest(http.MethodPost, testBase+"/api/nodes/register", bad, cookies...)
		req.Header.Set("X-CSRF-Token", csrf)
		resp = h.do(req)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("register %s = %d, want 400", bad, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestUsernameChangeAndTLSReload(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	req := jsonRequest(http.MethodGet, testBase+"/api/meta", "", cookies...)
	resp := h.do(req)
	body := bodyText(t, resp)
	for _, want := range []string{`"hidden_path":"` + testBase + `"`, `"tls":{"subject":"CN=test"`, `"days_left":42`} {
		if !strings.Contains(body, want) {
			t.Errorf("meta missing %s: %s", want, body)
		}
	}

	req = jsonRequest(http.MethodPost, testBase+"/api/settings/tls/reload", `{}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tls reload = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()
	if *h.reloads != 1 {
		t.Fatalf("reloads = %d", *h.reloads)
	}

	req = jsonRequest(http.MethodPost, testBase+"/api/settings/username",
		`{"current_password":"wrong","name":"boss"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("username with wrong password = %d", resp.StatusCode)
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodPost, testBase+"/api/settings/username",
		`{"current_password":"long-enough-password","name":"boss"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("username change = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()
	if h.state.AdminUser() != "boss" {
		t.Fatalf("admin user = %q", h.state.AdminUser())
	}
	req = jsonRequest(http.MethodGet, testBase+"/api/meta", "", auth.CookieSession+"="+session)
	resp = h.do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session after username change = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPIErrorsDoNotLeakInternalPaths(t *testing.T) {
	h := newHarness(t)
	h.reloadErr = errors.New(`read /etc/headscale-panel/tls/cert.pem: permission denied`)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	req := jsonRequest(http.MethodPost, testBase+"/api/settings/tls/reload", `{}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp := h.do(req)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusBadGateway || strings.Contains(body, "/etc/headscale-panel") || !strings.Contains(body, "could not reload the TLS certificate") {
		t.Fatalf("tls reload failure = %d %s", resp.StatusCode, body)
	}

	missing := filepath.Join(t.TempDir(), "missing-headscale.yaml")
	bad := newHarnessWithConfig(t, func(cfg *config.Config) { cfg.HeadscaleConfig = missing })
	session, csrf = bad.setupAndLogin(t)
	cookies = authCookies(session, csrf)
	req = jsonRequest(http.MethodGet, testBase+"/api/dns", "", cookies...)
	resp = bad.do(req)
	body = bodyText(t, resp)
	if resp.StatusCode != http.StatusOK || strings.Contains(body, missing) || !strings.Contains(body, "headscale config not found") {
		t.Fatalf("dns status error = %d %s", resp.StatusCode, body)
	}
}
