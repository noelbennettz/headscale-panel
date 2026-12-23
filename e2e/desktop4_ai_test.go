package e2e

import (
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func bearerHTTP(t *testing.T, method, path, token, body string) (int, string) {
	t.Helper()
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	req, err := http.NewRequest(method, baseURL+secretPath+path, strings.NewReader(body))
	check(t, err)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	check(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	check(t, err)
	return resp.StatusCode, string(raw)
}

func TestDesktopAIAccessTokensAndMCP(t *testing.T) {
	admin := newAppPage(t, 1500, 950)
	admin.login()

	admin.clickText(".sidebar a.nav-item", "AI access")
	admin.waitText("Tokens that let MCP clients and scripts operate this panel.")
	admin.expectText("MCP endpoint")
	admin.expectText("/api/call")
	admin.expectText("No AI tokens yet.")
	admin.assertNoOverflow()

	admin.click("#main .page-head .btn.filled")
	admin.waitSelector(".dialog")
	admin.fill(".dialog input[type=text]", "e2e-ai")
	admin.clickText(".dialog .switch", "nodes.manage")
	admin.click(".dialog .btn.filled")
	admin.waitText("Token created")
	admin.waitSelector(".dialog .key-box")
	token := strings.TrimSpace(admin.text(".dialog .key-box"))
	if !strings.HasPrefix(token, "hsp_") {
		t.Fatalf("token value = %q", token)
	}
	admin.clickText(".dialog .btn", "Done")
	admin.waitHidden(".dialog")
	admin.waitText("e2e-ai")
	admin.assertNoOverflow()

	status, raw := bearerHTTP(t, http.MethodGet, "/api/overview", token, "")
	if status != http.StatusOK || !strings.Contains(raw, `"panel_version"`) || !strings.Contains(raw, `"nodes"`) {
		t.Fatalf("bearer overview = %d %s", status, raw)
	}
	status, raw = bearerHTTP(t, http.MethodPost, "/api/call", token, `{"tool":"list_nodes","arguments":{}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"laptop-e2e"`) {
		t.Fatalf("bearer call = %d %s", status, raw)
	}
	status, raw = bearerHTTP(t, http.MethodPost, "/mcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"inputSchema"`) || !strings.Contains(raw, `"list_nodes"`) {
		t.Fatalf("mcp tools/list = %d %s", status, raw)
	}
	status, raw = bearerHTTP(t, http.MethodPost, "/mcp", token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"create_user","arguments":{"name":"nope"}}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"isError":true`) {
		t.Fatalf("mcp disallowed call = %d %s", status, raw)
	}

	// Dry run previews a destructive change without applying it.
	status, raw = bearerHTTP(t, http.MethodPost, "/api/call", token, `{"tool":"rename_node","arguments":{"id":1,"name":"dry-run-name","dry_run":true}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"dry_run":true`) || !strings.Contains(raw, "laptop-e2e") {
		t.Fatalf("dry-run rename = %d %s", status, raw)
	}
	status, raw = bearerHTTP(t, http.MethodGet, "/api/nodes/1", token, "")
	if status != http.StatusOK || !strings.Contains(raw, `"name":"laptop-e2e"`) || strings.Contains(raw, "dry-run-name") {
		t.Fatalf("dry run changed the node = %d %s", status, raw)
	}

	admin.clickText(".sidebar a.nav-item", "Overview")
	admin.waitText("Everything this headscale server runs")
	admin.clickText(".sidebar a.nav-item", "AI access")
	admin.waitText("Recent activity")
	admin.waitText("list_nodes")
	admin.waitText("dry run")
	admin.expectText("Allow AI access")
	admin.assertNoOverflow()

	// Global switch: off rejects the token, on restores it.
	admin.clickText(".switch", "Allow AI access")
	admin.waitFn("(() => { const el = document.querySelector('#main .card input[type=checkbox]'); return el && el.checked === false; })()")
	if status, raw = bearerHTTP(t, http.MethodGet, "/api/overview", token, ""); status != http.StatusForbidden || !strings.Contains(raw, "AI access is disabled") {
		t.Fatalf("token while switch off = %d %s", status, raw)
	}
	if status, _ = bearerHTTP(t, http.MethodPost, "/mcp", token, `{"jsonrpc":"2.0","id":3,"method":"ping"}`); status != http.StatusForbidden {
		t.Fatalf("mcp while switch off = %d", status)
	}
	admin.clickText(".switch", "Allow AI access")
	admin.waitFn("(() => { const el = document.querySelector('#main .card input[type=checkbox]'); return el && el.checked === true; })()")
	if status, raw = bearerHTTP(t, http.MethodGet, "/api/overview", token, ""); status != http.StatusOK {
		t.Fatalf("token after switch on = %d %s", status, raw)
	}

	admin.rowMenu("e2e-ai", "Revoke")
	admin.waitSelector(".dialog")
	admin.click(".dialog .btn.filled")
	admin.waitHidden(".dialog")
	admin.waitText("Token revoked.")
	status, _ = bearerHTTP(t, http.MethodGet, "/api/overview", token, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked token overview = %d, want 401", status)
	}
	admin.assertNoOverflow()
	admin.noErrors()
}
