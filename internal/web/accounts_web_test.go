package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func (h *harness) loginAs(t *testing.T, username, password string) (session, csrf string) {
	t.Helper()
	resp := h.do(httptest.NewRequest(http.MethodGet, testBase+"/login", nil))
	loginCSRF := cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()

	form := url.Values{
		"next": {testBase + "/"}, "csrf": {loginCSRF},
		"username": {username}, "password": {password},
	}
	resp = h.do(formRequest(http.MethodPost, testBase+"/login", form, auth.CookieCSRF+"="+loginCSRF))
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login as %s = %d", username, resp.StatusCode)
	}
	session = cookieValue(resp, auth.CookieSession)
	csrf = cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()
	if session == "" {
		t.Fatalf("login as %s set no session", username)
	}
	return session, csrf
}

func (h *harness) apiJSON(t *testing.T, method, path, body string, session, csrf string) (int, map[string]any) {
	t.Helper()
	req := jsonRequest(method, testBase+path, body, auth.CookieSession+"="+session, auth.CookieCSRF+"="+csrf)
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp := h.do(req)
	raw := bodyText(t, resp)
	var parsed map[string]any
	_ = json.Unmarshal([]byte(raw), &parsed)
	return resp.StatusCode, parsed
}

func (h *harness) createAccount(t *testing.T, session, csrf, body string) string {
	t.Helper()
	status, parsed := h.apiJSON(t, http.MethodPost, "/api/accounts", body, session, csrf)
	if status != http.StatusCreated {
		t.Fatalf("create account %s = %d %v", body, status, parsed)
	}
	id, _ := parsed["id"].(string)
	if id == "" {
		t.Fatalf("created account has no id: %v", parsed)
	}
	return id
}

func TestAdminAccountManagementAndSelfProtection(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)

	status, me := h.apiJSON(t, http.MethodGet, "/api/me", "", session, csrf)
	if status != http.StatusOK || me["role"] != auth.RoleAdmin || me["builtin"] != true || me["all_headscale_users"] != true {
		t.Fatalf("builtin me = %d %v", status, me)
	}

	status, list := h.apiJSON(t, http.MethodGet, "/api/accounts", "", session, csrf)
	accounts, _ := list["accounts"].([]any)
	if status != http.StatusOK || len(accounts) != 1 {
		t.Fatalf("initial accounts = %d %v", status, list)
	}
	first, _ := accounts[0].(map[string]any)
	if first["id"] != "builtin" || first["username"] != "admin" || first["builtin"] != true {
		t.Fatalf("builtin row = %v", first)
	}

	// Validation and conflicts.
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"username":"admin","password":"viewer-pass-123","role":"viewer"}`, http.StatusConflict},
		{`{"username":"ADMIN","password":"viewer-pass-123","role":"viewer"}`, http.StatusConflict},
		{`{"username":"op1","password":"operator-pass-123","role":"operator"}`, http.StatusBadRequest},
		{`{"username":"op1","password":"operator-pass-123","role":"operator","headscale_user_ids":[999]}`, http.StatusBadRequest},
		{`{"username":"short","password":"short","role":"viewer"}`, http.StatusBadRequest},
		{`{"username":"badrole","password":"viewer-pass-123","role":"owner"}`, http.StatusBadRequest},
		{`{"username":"a b","password":"viewer-pass-123","role":"viewer"}`, http.StatusBadRequest},
	} {
		if status, parsed := h.apiJSON(t, http.MethodPost, "/api/accounts", tc.body, session, csrf); status != tc.want {
			t.Errorf("create %s = %d %v, want %d", tc.body, status, parsed, tc.want)
		}
	}

	viewerID := h.createAccount(t, session, csrf, `{"username":"viewer1","password":"viewer-pass-123","role":"viewer"}`)
	opID := h.createAccount(t, session, csrf, `{"username":"aliceop","password":"operator-pass-123","role":"operator","headscale_user_ids":[1]}`)
	if status, parsed := h.apiJSON(t, http.MethodPost, "/api/accounts", `{"username":"VIEWER1","password":"viewer-pass-456","role":"viewer"}`, session, csrf); status != http.StatusConflict {
		t.Fatalf("duplicate account = %d %v", status, parsed)
	}

	// Editing an account from viewer to operator requires a scope.
	if status, _ := h.apiJSON(t, http.MethodPut, "/api/accounts/"+viewerID, `{"role":"operator"}`, session, csrf); status != http.StatusBadRequest {
		t.Fatalf("role bump without scope = %d", status)
	}
	status, updated := h.apiJSON(t, http.MethodPut, "/api/accounts/"+viewerID, `{"role":"operator","headscale_user_ids":[1,2]}`, session, csrf)
	if status != http.StatusOK || updated["role"] != auth.RoleOperator {
		t.Fatalf("role update = %d %v", status, updated)
	}
	ids, _ := updated["headscale_user_ids"].([]any)
	if len(ids) != 2 {
		t.Fatalf("scope after update = %v", updated["headscale_user_ids"])
	}

	// A managed administrator has the same permissions as the built-in one.
	bossID := h.createAccount(t, session, csrf, `{"username":"boss","password":"boss-pass-12345","role":"admin"}`)
	bossSession, bossCSRF := h.loginAs(t, "boss", "boss-pass-12345")
	status, bossMe := h.apiJSON(t, http.MethodGet, "/api/me", "", bossSession, bossCSRF)
	if status != http.StatusOK || bossMe["role"] != auth.RoleAdmin || bossMe["builtin"] != false {
		t.Fatalf("boss me = %d %v", status, bossMe)
	}
	builtinPerms := permissionSet(t, me["permissions"])
	bossPerms := permissionSet(t, bossMe["permissions"])
	if strings.Join(builtinPerms, ",") != strings.Join(bossPerms, ",") {
		t.Fatalf("managed admin permissions = %v, builtin = %v", bossPerms, builtinPerms)
	}
	if status, parsed := h.apiJSON(t, http.MethodGet, "/api/accounts", "", bossSession, bossCSRF); status != http.StatusOK {
		t.Fatalf("boss accounts = %d %v", status, parsed)
	}

	// Self-protection: cannot disable, demote or delete oneself.
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPut, "/api/accounts/" + bossID, `{"disabled":true}`, http.StatusBadRequest},
		{http.MethodPut, "/api/accounts/" + bossID, `{"role":"viewer"}`, http.StatusBadRequest},
		{http.MethodDelete, "/api/accounts/" + bossID, "", http.StatusBadRequest},
		{http.MethodPut, "/api/accounts/builtin", `{"username":"other"}`, http.StatusBadRequest},
		{http.MethodDelete, "/api/accounts/builtin", "", http.StatusBadRequest},
	} {
		if status, parsed := h.apiJSON(t, tc.method, tc.path, tc.body, bossSession, bossCSRF); status != tc.want {
			t.Errorf("%s %s = %d %v, want %d", tc.method, tc.path, status, parsed, tc.want)
		}
	}

	// Disabling an account ends its live session and blocks login.
	viewerSession, viewerCSRF := h.loginAs(t, "viewer1", "viewer-pass-123")
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/meta", "", viewerSession, viewerCSRF); status != http.StatusOK {
		t.Fatalf("viewer session = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodPut, "/api/accounts/"+viewerID, `{"disabled":true}`, session, csrf); status != http.StatusOK {
		t.Fatalf("disable viewer = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/meta", "", viewerSession, viewerCSRF); status != http.StatusUnauthorized {
		t.Fatalf("disabled viewer cookie = %d, want 401", status)
	}
	if status, _ := h.apiJSON(t, http.MethodPut, "/api/accounts/"+viewerID, `{"disabled":false}`, session, csrf); status != http.StatusOK {
		t.Fatalf("enable viewer = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/meta", "", viewerSession, viewerCSRF); status != http.StatusUnauthorized {
		t.Fatalf("edit did not invalidate the old cookie: %d", status)
	}

	// Password update on a managed account takes effect and old cookies die.
	status, _ = h.apiJSON(t, http.MethodPut, "/api/accounts/"+viewerID, `{"password":"new-viewer-pass-123"}`, session, csrf)
	if status != http.StatusOK {
		t.Fatalf("password update = %d", status)
	}
	loginCSRF := h.loginCSRF(t)
	resp := h.do(formRequest(http.MethodPost, testBase+"/login", url.Values{
		"next": {testBase + "/"}, "csrf": {loginCSRF}, "username": {"viewer1"}, "password": {"viewer-pass-123"},
	}, auth.CookieCSRF+"="+loginCSRF))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old password login = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
	viewerSession, viewerCSRF = h.loginAs(t, "viewer1", "new-viewer-pass-123")

	// A managed account changes its own password; the session dies and the new
	// password logs in.
	if status, parsed := h.apiJSON(t, http.MethodPost, "/api/me/password", `{"current":"wrong","new":"own-new-pass-123"}`, viewerSession, viewerCSRF); status != http.StatusBadRequest {
		t.Fatalf("wrong current password = %d %v", status, parsed)
	}
	if status, parsed := h.apiJSON(t, http.MethodPost, "/api/me/password", `{"current":"new-viewer-pass-123","new":"own-new-pass-123"}`, viewerSession, viewerCSRF); status != http.StatusOK {
		t.Fatalf("own password change = %d %v", status, parsed)
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/meta", "", viewerSession, viewerCSRF); status != http.StatusUnauthorized {
		t.Fatalf("old cookie after own password change = %d", status)
	}
	viewerSession, viewerCSRF = h.loginAs(t, "viewer1", "own-new-pass-123")

	// Deleting an account ends its session immediately.
	if status, parsed := h.apiJSON(t, http.MethodDelete, "/api/accounts/"+viewerID, "", session, csrf); status != http.StatusOK {
		t.Fatalf("delete viewer = %d %v", status, parsed)
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/meta", "", viewerSession, viewerCSRF); status != http.StatusUnauthorized {
		t.Fatalf("deleted account cookie = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodDelete, "/api/accounts/"+opID, "", session, csrf); status != http.StatusOK {
		t.Fatalf("delete operator = %d", status)
	}

	// Built-in username cannot collide with a managed account.
	h.createAccount(t, session, csrf, `{"username":"bob","password":"viewer-pass-123","role":"viewer"}`)
	req := jsonRequest(http.MethodPost, testBase+"/api/settings/username", `{"current_password":"long-enough-password","name":"BOB"}`, auth.CookieSession+"="+session, auth.CookieCSRF+"="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("builtin rename onto managed account = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func (h *harness) loginCSRF(t *testing.T) string {
	t.Helper()
	resp := h.do(httptest.NewRequest(http.MethodGet, testBase+"/login", nil))
	csrf := cookieValue(resp, auth.CookieCSRF)
	resp.Body.Close()
	return csrf
}

func permissionSet(t *testing.T, raw any) []string {
	t.Helper()
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("permissions are not a list: %v", raw)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func TestViewerIsReadOnly(t *testing.T) {
	h := newHarness(t)
	adminSession, adminCSRF := h.setupAndLogin(t)
	h.createAccount(t, adminSession, adminCSRF, `{"username":"reader","password":"viewer-pass-123","role":"viewer"}`)
	session, csrf := h.loginAs(t, "reader", "viewer-pass-123")

	status, me := h.apiJSON(t, http.MethodGet, "/api/me", "", session, csrf)
	if status != http.StatusOK || me["role"] != auth.RoleViewer || me["all_headscale_users"] != true {
		t.Fatalf("viewer me = %d %v", status, me)
	}
	for _, path := range []string{"/api/meta", "/api/nodes", "/api/users", "/api/keys", "/api/policy", "/api/dns"} {
		if status, parsed := h.apiJSON(t, http.MethodGet, path, "", session, csrf); status != http.StatusOK {
			t.Errorf("viewer GET %s = %d %v", path, status, parsed)
		}
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/accounts", "", session, csrf); status != http.StatusForbidden {
		t.Fatalf("viewer GET accounts = %d, want 403", status)
	}

	writes := []struct{ method, path, body string }{
		{http.MethodPost, "/api/nodes/register", `{"key":"req-key","user":"alice"}`},
		{http.MethodPost, "/api/nodes/1/rename", `{"name":"x"}`},
		{http.MethodPost, "/api/nodes/1/expire", `{"mode":"disable"}`},
		{http.MethodPost, "/api/nodes/1/tags", `{"tags":["tag:web"]}`},
		{http.MethodPost, "/api/nodes/1/routes", `{"routes":["10.0.0.0/8"]}`},
		{http.MethodDelete, "/api/nodes/1", ""},
		{http.MethodPost, "/api/users", `{"name":"carol"}`},
		{http.MethodPost, "/api/users/1/rename", `{"name":"carol"}`},
		{http.MethodDelete, "/api/users/1", ""},
		{http.MethodPost, "/api/keys", `{"user_id":1,"expiration":"1h"}`},
		{http.MethodPost, "/api/keys/4/expire", ""},
		{http.MethodDelete, "/api/keys/4", ""},
		{http.MethodPut, "/api/policy", `{"text":"{}"}`},
		{http.MethodPut, "/api/dns/records", `{"records":[]}`},
		{http.MethodPost, "/api/settings/username", `{"current_password":"long-enough-password","name":"root"}`},
		{http.MethodPost, "/api/settings/tls/reload", `{}`},
		{http.MethodPost, "/api/accounts", `{"username":"x","password":"viewer-pass-123","role":"viewer"}`},
		{http.MethodPut, "/api/accounts/abc", `{"disabled":true}`},
		{http.MethodDelete, "/api/accounts/abc", ""},
	}
	for _, tc := range writes {
		if status, parsed := h.apiJSON(t, tc.method, tc.path, tc.body, session, csrf); status != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d %v, want 403", tc.method, tc.path, status, parsed)
		}
	}
	raw, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"nodes rename", "nodes delete", "nodes expire", "users create", "preauthkeys create", "policy set", "auth register"} {
		if strings.Contains(string(raw), unwanted) {
			t.Errorf("viewer write reached headscale: %s", unwanted)
		}
	}
}

func TestOperatorIsLimitedToItsZones(t *testing.T) {
	h := newHarness(t)
	adminSession, adminCSRF := h.setupAndLogin(t)
	opID := h.createAccount(t, adminSession, adminCSRF, `{"username":"aliceop","password":"operator-pass-123","role":"operator","headscale_user_ids":[1]}`)
	_ = opID
	session, csrf := h.loginAs(t, "aliceop", "operator-pass-123")

	status, me := h.apiJSON(t, http.MethodGet, "/api/me", "", session, csrf)
	if status != http.StatusOK || me["role"] != auth.RoleOperator || me["all_headscale_users"] != false {
		t.Fatalf("operator me = %d %v", status, me)
	}
	if ids, _ := me["headscale_user_ids"].([]any); len(ids) != 1 || ids[0] != float64(1) {
		t.Fatalf("operator scope = %v", me["headscale_user_ids"])
	}

	_, nodes := h.apiJSON(t, http.MethodGet, "/api/nodes", "", session, csrf)
	rawNodes, _ := json.Marshal(nodes)
	if !strings.Contains(string(rawNodes), `"name":"laptop"`) || strings.Contains(string(rawNodes), `"name":"phone"`) || strings.Contains(string(rawNodes), "bob") {
		t.Fatalf("operator nodes = %s", rawNodes)
	}
	_, users := h.apiJSON(t, http.MethodGet, "/api/users", "", session, csrf)
	rawUsers, _ := json.Marshal(users)
	if !strings.Contains(string(rawUsers), `"name":"alice"`) || strings.Contains(string(rawUsers), `"name":"bob"`) {
		t.Fatalf("operator users = %s", rawUsers)
	}
	_, keys := h.apiJSON(t, http.MethodGet, "/api/keys", "", session, csrf)
	rawKeys, _ := json.Marshal(keys)
	if strings.Contains(string(rawKeys), `"id":6`) || strings.Contains(string(rawKeys), "bob") {
		t.Fatalf("operator keys leaked bob's key: %s", rawKeys)
	}

	// Out-of-scope routes and objects are refused.
	for _, path := range []string{"/api/policy", "/api/dns", "/api/accounts"} {
		if status, _ := h.apiJSON(t, http.MethodGet, path, "", session, csrf); status != http.StatusForbidden {
			t.Errorf("operator GET %s = %d, want 403", path, status)
		}
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/nodes/2/rename", `{"name":"x"}`},
		{http.MethodPost, "/api/nodes/2/expire", `{"mode":"disable"}`},
		{http.MethodPost, "/api/nodes/2/tags", `{"tags":["tag:web"]}`},
		{http.MethodPost, "/api/nodes/2/routes", `{"routes":["10.0.0.0/8"]}`},
		{http.MethodDelete, "/api/nodes/2", ""},
		{http.MethodPost, "/api/nodes/999/rename", `{"name":"x"}`},
		{http.MethodPost, "/api/nodes/register", `{"key":"req-key","user":"bob"}`},
		{http.MethodPost, "/api/keys", `{"user_id":2,"expiration":"1h"}`},
		{http.MethodPost, "/api/keys/6/expire", ""},
		{http.MethodDelete, "/api/keys/6", ""},
		{http.MethodPost, "/api/users", `{"name":"carol"}`},
		{http.MethodPost, "/api/users/1/rename", `{"name":"alice2"}`},
		{http.MethodDelete, "/api/users/1", ""},
		{http.MethodPut, "/api/policy", `{"text":"{}"}`},
		{http.MethodPut, "/api/dns/records", `{"records":[]}`},
		{http.MethodPost, "/api/settings/username", `{"current_password":"long-enough-password","name":"root"}`},
		{http.MethodPost, "/api/settings/tls/reload", `{}`},
	} {
		if status, parsed := h.apiJSON(t, tc.method, tc.path, tc.body, session, csrf); status != http.StatusForbidden {
			t.Errorf("operator %s %s = %d %v, want 403", tc.method, tc.path, status, parsed)
		}
	}

	// In-scope operations succeed.
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/nodes/1/rename", `{"name":"laptop-ok"}`},
		{http.MethodPost, "/api/nodes/1/expire", `{"mode":"disable"}`},
		{http.MethodPost, "/api/nodes/1/tags", `{"tags":["tag:web"]}`},
		{http.MethodPost, "/api/nodes/1/routes", `{"routes":["10.0.0.0/8"]}`},
		{http.MethodPost, "/api/nodes/register", `{"key":"req-key","user":"alice"}`},
		{http.MethodPost, "/api/keys", `{"user_id":1,"expiration":"1h"}`},
		{http.MethodPost, "/api/keys/4/expire", ""},
		{http.MethodDelete, "/api/keys/4", ""},
		{http.MethodPost, "/api/nodes/1/expire", `{"mode":"disable"}`},
	} {
		if status, parsed := h.apiJSON(t, tc.method, tc.path, tc.body, session, csrf); status != http.StatusOK {
			t.Errorf("operator in-scope %s %s = %d %v", tc.method, tc.path, status, parsed)
		}
	}

	raw, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	log := string(raw)
	for _, forbidden := range []string{"nodes rename -i 2", "users create", "users rename", "users destroy", "preauthkeys create -u 2", "auth register --user bob", "policy set"} {
		if strings.Contains(log, forbidden) {
			t.Errorf("operator out-of-scope command ran: %s", forbidden)
		}
	}
	for _, wanted := range []string{"nodes rename -i 1 laptop-ok", "auth register --user alice --auth-id req-key", "preauthkeys create -u 1"} {
		if !strings.Contains(log, wanted) {
			t.Errorf("operator in-scope command missing %q:\n%s", wanted, log)
		}
	}
}
