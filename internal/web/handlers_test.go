package web

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func authCookies(session, csrf string) []string {
	return []string{auth.CookieSession + "=" + session, auth.CookieCSRF + "=" + csrf}
}

func TestReadAndWriteEndpoints(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	// Reads.
	req := jsonRequest(http.MethodGet, testBase+"/api/nodes", "", cookies...)
	resp := h.do(req)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"name":"laptop"`) || !strings.Contains(body, `"last_seen":1767225600`) {
		t.Fatalf("nodes = %d %s", resp.StatusCode, body)
	}

	req = jsonRequest(http.MethodGet, testBase+"/api/policy", "", cookies...)
	resp = h.do(req)
	if body = bodyText(t, resp); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"available":true`) {
		t.Fatalf("policy = %d %s", resp.StatusCode, body)
	}

	// A write without the CSRF header is refused before headscale runs.
	req = jsonRequest(http.MethodPost, testBase+"/api/users", `{"name":"bob"}`, auth.CookieSession+"="+session)
	resp = h.do(req)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("write without csrf = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Writes with the token reach the fake headscale with the right argv.
	req = jsonRequest(http.MethodPost, testBase+"/api/users",
		`{"name":"bob","display_name":"Bob B","email":"bob@example.com"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create user = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodPost, testBase+"/api/users/1/rename", `{"name":"alicia"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rename user = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodPost, testBase+"/api/nodes/1/rename", `{"name":"new-name"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rename = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodPost, testBase+"/api/keys", `{"user_id":1,"expiration":"24h","reusable":true,"tags":["tag:mobile"]}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if body = bodyText(t, resp); resp.StatusCode != http.StatusOK || !strings.Contains(body, "hskey-auth-full-secret") {
		t.Fatalf("create key = %d %s", resp.StatusCode, body)
	}

	raw, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw)
	for _, want := range []string{
		"users create bob --display-name Bob B --email bob@example.com",
		"users rename -i 1 --new-name alicia",
		"nodes rename -i 1 new-name",
		"preauthkeys create -u 1 -e 24h -o json --reusable --tags tag:mobile",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log missing %q:\n%s", want, log)
		}
	}

	// Validation runs before headscale.
	bad := []struct {
		path string
		body string
	}{
		{"/api/nodes/1/rename", `{"name":"-flag"}`},
		{"/api/nodes/1/expire", `{"mode":"at","at":"tomorrow"}`},
		{"/api/nodes/1/tags", `{"tags":[]}`},
		{"/api/nodes/1/tags", `{"tags":["NOT_A_TAG"]}`},
		{"/api/nodes/1/routes", `{"routes":["not-a-cidr"]}`},
		{"/api/users", `{"name":"-bad"}`},
		{"/api/users", `{"name":"bob","email":"not-an-email"}`},
		{"/api/users", `{"name":"bob","display_name":"-flag"}`},
		{"/api/users/1/rename", `{"name":"-bad"}`},
		{"/api/keys", `{"user_id":1,"expiration":"later"}`},
		{"/api/policy", `{"text":"   "}`},
	}
	for _, tc := range bad {
		method := http.MethodPost
		if tc.path == "/api/policy" {
			method = http.MethodPut
		}
		req = jsonRequest(method, testBase+tc.path, tc.body, cookies...)
		req.Header.Set("X-CSRF-Token", csrf)
		resp = h.do(req)
		if resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%s %s = %d, want 4xx", method, tc.path, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// Unknown API path under the prefix is a JSON 404, not the page.
	req = jsonRequest(http.MethodGet, testBase+"/api/unknown", "", cookies...)
	resp = h.do(req)
	if body = bodyText(t, resp); resp.StatusCode != http.StatusNotFound || !strings.Contains(body, `"error"`) {
		t.Fatalf("unknown api = %d %s", resp.StatusCode, body)
	}
}

func TestEmptyDatabasePolicyIsEditable(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	t.Setenv("FAKE_NO_POLICY", "1")
	req := jsonRequest(http.MethodGet, testBase+"/api/policy", "", authCookies(session, csrf)...)
	resp := h.do(req)
	body := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"available":true`) || !strings.Contains(body, `"text":"{\n}\n"`) {
		t.Fatalf("missing policy response = %d %s", resp.StatusCode, body)
	}
}

func TestPasswordChange(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	cookies := authCookies(session, csrf)

	req := jsonRequest(http.MethodPost, testBase+"/api/settings/password",
		`{"current":"wrong-password","new":"new-long-password-1"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp := h.do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong current = %d", resp.StatusCode)
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodPost, testBase+"/api/settings/password",
		`{"current":"long-enough-password","new":"new-long-password-1"}`, cookies...)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("change = %d %s", resp.StatusCode, bodyText(t, resp))
	}
	resp.Body.Close()

	req = jsonRequest(http.MethodGet, testBase+"/api/meta", "", auth.CookieSession+"="+session)
	resp = h.do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old session after password change = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
}
