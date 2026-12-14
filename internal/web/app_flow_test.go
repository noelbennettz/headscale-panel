package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func TestHiddenPath(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/", "/favicon.ico", "/robots.txt", "/admin", "/0123456789abcdef"} {
		resp := h.do(httptest.NewRequest(http.MethodGet, path, nil))
		body := bodyText(t, resp)
		if resp.StatusCode != http.StatusNotFound || body != "" {
			t.Errorf("%s => %d body %q, want empty 404", path, resp.StatusCode, body)
		}
		if resp.Header.Get("Server") != "" {
			t.Errorf("%s leaks Server: %q", path, resp.Header.Get("Server"))
		}
	}
}

func TestSetupLoginAndSession(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	if h.state.SetupPending() {
		t.Fatal("setup still pending after flow")
	}

	resp := h.do(httptest.NewRequest(http.MethodGet, testBase+"/api/meta", nil))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no cookie API = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	req := httptest.NewRequest(http.MethodGet, testBase+"/api/meta", nil)
	req.Header.Set("Cookie", auth.CookieSession+"="+session)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("meta = %d", resp.StatusCode)
	}
	if body := bodyText(t, resp); !strings.Contains(body, "v0.29.7") {
		t.Fatalf("meta body = %s", body)
	}

	// An unauthenticated page request goes to the login page.
	anon := newHarness(t)
	resp = anon.do(httptest.NewRequest(http.MethodGet, testBase+"/machines", nil))
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		t.Fatalf("anonymous page = %d, want redirect", resp.StatusCode)
	}
	resp.Body.Close()

	// The login form without its CSRF cookie is a redirect, not a login.
	form := url.Values{"username": {"admin"}, "password": {"long-enough-password"}}
	resp = h.do(formRequest(http.MethodPost, testBase+"/login", form))
	if resp.StatusCode != http.StatusSeeOther || cookieValue(resp, auth.CookieSession) != "" {
		t.Fatalf("login without csrf = %d", resp.StatusCode)
	}
	resp.Body.Close()

	// A logged-in page serves the panel document with a nonce and a dict.
	req = httptest.NewRequest(http.MethodGet, testBase+"/machines", nil)
	req.Header.Set("Cookie", auth.CookieSession+"="+session)
	req.Header.Set("Accept-Language", "zh-CN")
	resp = h.do(req)
	page := bodyText(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, `id="dict"`) || !strings.Contains(page, "概览") {
		t.Fatalf("panel page = %d, missing dict row", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "testnonce") {
		t.Fatalf("CSP missing nonce: %q", resp.Header.Get("Content-Security-Policy"))
	}

	// Static assets need the session and keep their MIME type.
	resp = h.do(httptest.NewRequest(http.MethodGet, testBase+"/static/app.css", nil))
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		t.Fatalf("anonymous asset = %d, want redirect", resp.StatusCode)
	}
	resp.Body.Close()
	req = httptest.NewRequest(http.MethodGet, testBase+"/static/app.css", nil)
	req.Header.Set("Cookie", auth.CookieSession+"="+session)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("asset = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()
	_ = csrf
}
