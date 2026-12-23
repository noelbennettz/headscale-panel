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

	admin.clickText(".sidebar a.nav-item", "Overview")
	admin.waitText("Everything this headscale server runs")
	admin.clickText(".sidebar a.nav-item", "AI access")
	admin.waitText("Recent activity")
	admin.waitText("list_nodes")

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
