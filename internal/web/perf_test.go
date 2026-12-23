package web

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func gzipText(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	reader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	return string(data)
}

func TestAcceptGzip(t *testing.T) {
	cases := map[string]bool{
		"":                   false,
		"gzip":               true,
		"GZIP":               true,
		"x-gzip":             true,
		"gzip, deflate, br":  true,
		"br;q=1, gzip;q=0.5": true,
		"gzip;q=0":           false,
		"gzip;q=0, *":        false,
		"br, *":              true,
		"br, *;q=0":          false,
		"identity":           false,
		"gzip; q = 0.0":      false,
	}
	for header, want := range cases {
		if got := acceptsGzip(header); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestMatchAccessRule(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
		permission   string
	}{
		{http.MethodGet, "/api/meta", true, ""},
		{http.MethodPost, "/api/meta", false, ""},
		{http.MethodGet, "/api/nodes", true, "nodes.view"},
		{http.MethodPost, "/api/nodes/42/rename", true, "nodes.manage"},
		{http.MethodPost, "/api/nodes/42/rename/extra", false, ""},
		{http.MethodPost, "/api/nodes//rename", false, ""},
		{http.MethodGet, "/api/nodes/42", true, "nodes.view"},
		{http.MethodGet, "/api/overview", true, ""},
		{http.MethodPost, "/api/call", true, ""},
		{http.MethodGet, "/api/tools", true, ""},
		{http.MethodPost, "/api/policy/check", true, "policy.view"},
		{http.MethodGet, "/api/tokens", true, "accounts.manage"},
		{http.MethodGet, "/api/ai-access", true, "accounts.manage"},
		{http.MethodPut, "/api/ai-access", true, "accounts.manage"},
		{http.MethodGet, "/api/unknown", false, ""},
	}
	for _, tc := range cases {
		rule, ok := matchAccessRule(tc.method, tc.path)
		if ok != tc.want || (ok && rule.permission != tc.permission) {
			t.Errorf("matchAccessRule(%s, %s) = (%q, %v), want permission %q, matched %v",
				tc.method, tc.path, rule.permission, ok, tc.permission, tc.want)
		}
	}
}

func TestHotPathAllocations(t *testing.T) {
	header := "gzip, deflate, br"
	if allocs := testing.AllocsPerRun(100, func() { _ = acceptsGzip(header) }); allocs != 0 {
		t.Errorf("acceptsGzip allocates %.1f times per call", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = matchAccessRule(http.MethodPost, "/api/settings/tls/reload")
	}); allocs != 0 {
		t.Errorf("matchAccessRule allocates %.1f times per call", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = matchAccessRule(http.MethodGet, "/api/nodes/42")
	}); allocs != 0 {
		t.Errorf("matchAccessRule (new node route) allocates %.1f times per call", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = operationByName("list_nodes")
	}); allocs != 0 {
		t.Errorf("operationByName allocates %.1f times per call", allocs)
	}
}

func TestRewriteModuleImports(t *testing.T) {
	tags := map[string]string{"dom.js": "abcd1234", "view-acl.js": "0011aabb"}
	cases := []struct{ in, want string }{
		{`import { el } from "./dom.js";`, `import { el } from "./dom.js?v=abcd1234";`},
		{`import { x } from './view-acl.js'`, `import { x } from './view-acl.js?v=0011aabb'`},
		{`import { y } from "./missing.js"`, `import { y } from "./missing.js"`},
		{`import "side-effect"`, `import "side-effect"`},
	}
	for _, tc := range cases {
		if got := string(rewriteModuleImports([]byte(tc.in), tags)); got != tc.want {
			t.Errorf("rewrite(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGzipBytes(t *testing.T) {
	if gz := gzipBytes([]byte("short")); gz != nil {
		t.Errorf("tiny input should not compress, got %d bytes", len(gz))
	}
	plain := []byte(strings.Repeat("headscale-panel ", 100))
	gz := gzipBytes(plain)
	if gz == nil || len(gz) >= len(plain) {
		t.Fatalf("repetitive input should compress: plain=%d gz=%d", len(plain), len(gz))
	}
}

func TestCompressedAssetsPageAndModuleURLs(t *testing.T) {
	h := newHarness(t)
	session, _ := h.setupAndLogin(t)
	cookie := auth.CookieSession + "=" + session

	// Static assets: gzip when accepted, same bytes as the identity response.
	req := httptest.NewRequest(http.MethodGet, testBase+"/static/app.css", nil)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	resp := h.do(req)
	if resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
		t.Fatalf("css encoding=%q vary=%q", resp.Header.Get("Content-Encoding"), resp.Header.Get("Vary"))
	}
	gzCSS := gzipText(t, resp)

	req = httptest.NewRequest(http.MethodGet, testBase+"/static/app.css", nil)
	req.Header.Set("Cookie", cookie)
	resp = h.do(req)
	plainCSS := bodyText(t, resp)
	if gzCSS != plainCSS || len(plainCSS) == 0 {
		t.Fatalf("gzipped css differs from plain css (%d vs %d bytes)", len(gzCSS), len(plainCSS))
	}

	// q=0 refuses gzip.
	req = httptest.NewRequest(http.MethodGet, testBase+"/static/app.css", nil)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept-Encoding", "gzip;q=0")
	resp = h.do(req)
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("q=0 still got encoding %q", resp.Header.Get("Content-Encoding"))
	}
	resp.Body.Close()

	// Page documents are precompressed per language and preload every module.
	req = httptest.NewRequest(http.MethodGet, testBase+"/", nil)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept-Encoding", "gzip")
	resp = h.do(req)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("page encoding = %q", resp.Header.Get("Content-Encoding"))
	}
	page := gzipText(t, resp)
	if !strings.Contains(page, `<link rel="modulepreload" href="`+testBase+`/static/dom.js?v=`) {
		t.Fatalf("page lacks a versioned modulepreload for dom.js")
	}
	if !strings.Contains(page, `id="dict"`) {
		t.Fatalf("page lost its dictionary")
	}

	// Module imports carry the target's content hash.
	req = httptest.NewRequest(http.MethodGet, testBase+"/static/app.js", nil)
	req.Header.Set("Cookie", cookie)
	resp = h.do(req)
	appJS := bodyText(t, resp)
	if !strings.Contains(appJS, `./dom.js?v=`) || !strings.Contains(appJS, `./view-settings.js?v=`) {
		t.Fatalf("app.js imports are not versioned")
	}
}

func TestAPIResponseCompression(t *testing.T) {
	h := newHarness(t)
	session, _ := h.setupAndLogin(t)
	cookie := auth.CookieSession + "=" + session

	req := httptest.NewRequest(http.MethodGet, testBase+"/api/nodes", nil)
	req.Header.Set("Cookie", cookie)
	resp := h.do(req)
	plain := bodyText(t, resp)
	if len(plain) < apiGzipMinSize {
		t.Fatalf("fixture response is %d bytes, below the %d byte compression floor", len(plain), apiGzipMinSize)
	}
	var wantJSON any
	if err := json.Unmarshal([]byte(plain), &wantJSON); err != nil {
		t.Fatalf("plain body is not JSON: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, testBase+"/api/nodes", nil)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept-Encoding", "gzip")
	resp = h.do(req)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("api encoding = %q", resp.Header.Get("Content-Encoding"))
	}
	gz := gzipText(t, resp)
	var gotJSON any
	if err := json.Unmarshal([]byte(gz), &gotJSON); err != nil {
		t.Fatalf("gzipped body is not JSON: %v", err)
	}
	if gz != plain {
		t.Fatalf("gzipped API body differs from plain body")
	}
}
