package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func (h *harness) bearerCall(t *testing.T, method, path, token, body string) (int, string, http.Header) {
	t.Helper()
	req := jsonRequest(method, testBase+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp := h.do(req)
	raw := bodyText(t, resp)
	return resp.StatusCode, raw, resp.Header
}

func (h *harness) cliLog(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(h.log)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (h *harness) createToken(t *testing.T, session, csrf string, body any) (string, map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := jsonRequest(http.MethodPost, testBase+"/api/tokens", string(encoded),
		auth.CookieSession+"="+session, auth.CookieCSRF+"="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp := h.do(req)
	raw := bodyText(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token = %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(raw, `"hash"`) {
		t.Fatalf("token creation leaked hash: %s", raw)
	}
	var parsed struct {
		Token  string         `json:"token"`
		Record map[string]any `json:"record"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(parsed.Token, auth.TokenPrefix) || parsed.Token == "" {
		t.Fatalf("created token = %q", parsed.Token)
	}
	return parsed.Token, parsed.Record
}

func decodeJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("invalid JSON %q: %v", raw, err)
	}
	return parsed
}

func TestTokenManagementAPI(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)

	fullToken, record := h.createToken(t, session, csrf, map[string]any{
		"name": "automation", "permissions": []string{"nodes.view", "keys.manage"}, "headscale_user_ids": []uint64{1},
	})
	if record["name"] != "automation" || record["expired"] != false {
		t.Fatalf("record = %v", record)
	}
	if _, leaked := record["hash"]; leaked {
		t.Fatalf("record has hash: %v", record)
	}

	status, list := h.apiJSON(t, http.MethodGet, "/api/tokens", "", session, csrf)
	tokens, _ := list["tokens"].([]any)
	if status != http.StatusOK || len(tokens) != 1 {
		t.Fatalf("list tokens = %d %v", status, list)
	}

	for _, tc := range []string{
		`{}`,
		`{"name":"x"}`,
		`{"name":"x","permissions":["root"]}`,
		`{"name":"x","permissions":["nodes.view"],"headscale_user_ids":[0]}`,
		`{"name":"x","permissions":["nodes.view"],"headscale_user_ids":[999]}`,
		`{"name":"x","permissions":["nodes.view"],"expires_at":"tomorrow"}`,
		`{"name":"x","permissions":["nodes.view"],"expires_at":"2000-01-01T00:00:00Z"}`,
	} {
		if status, parsed := h.apiJSON(t, http.MethodPost, "/api/tokens", tc, session, csrf); status != http.StatusBadRequest {
			t.Errorf("create %s = %d %v, want 400", tc, status, parsed)
		}
	}

	// The token works on the ordinary REST API without a cookie or CSRF.
	status, raw, header := h.bearerCall(t, http.MethodGet, "/api/nodes", fullToken, "")
	if status != http.StatusOK || !strings.Contains(raw, `"nodes"`) {
		t.Fatalf("bearer nodes = %d %s", status, raw)
	}
	if header.Get("WWW-Authenticate") != "" {
		t.Fatalf("unexpected WWW-Authenticate on success")
	}
	status, _, header = h.bearerCall(t, http.MethodGet, "/api/nodes", "hsp_0123456789abcdef_wrongwrongwrongwrongwrong", "")
	if status != http.StatusUnauthorized || header.Get("WWW-Authenticate") == "" {
		t.Fatalf("bad bearer = %d %q", status, header.Get("WWW-Authenticate"))
	}
	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/nodes", "", "")
	if status != http.StatusUnauthorized || !strings.Contains(raw, `"error"`) {
		t.Fatalf("no auth = %d %s", status, raw)
	}

	// A token cannot use the browser's own password endpoint.
	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/me/password", fullToken, `{"current":"x","new":"y"}`)
	if status != http.StatusForbidden {
		t.Fatalf("token me/password = %d %s", status, raw)
	}

	// Token management needs accounts.manage and CSRF for session writes.
	viewerID := h.createAccount(t, session, csrf, `{"username":"viewer1","password":"viewer-pass-123","role":"viewer"}`)
	_ = viewerID
	viewerSession, viewerCSRF := h.loginAs(t, "viewer1", "viewer-pass-123")
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/tokens", "", viewerSession, viewerCSRF); status != http.StatusForbidden {
		t.Fatalf("viewer list tokens = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodPost, "/api/tokens", `{"name":"x","permissions":["nodes.view"]}`, session, ""); status != http.StatusForbidden {
		t.Fatalf("session write without csrf = %d", status)
	}
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/api/tokens", fullToken, ""); status != http.StatusForbidden {
		t.Fatalf("limited token list tokens = %d", status)
	}

	id, _ := record["id"].(string)
	if status, parsed := h.apiJSON(t, http.MethodDelete, "/api/tokens/"+id, "", session, csrf); status != http.StatusOK || parsed["ok"] != true {
		t.Fatalf("delete token = %d %v", status, parsed)
	}
	if status, _ := h.apiJSON(t, http.MethodDelete, "/api/tokens/"+id, "", session, csrf); status != http.StatusNotFound {
		t.Fatalf("second delete = %d", status)
	}
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/api/nodes", fullToken, ""); status != http.StatusUnauthorized {
		t.Fatalf("deleted token = %d", status)
	}
}

func TestBearerRESTAndSharedOperations(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	token, _ := h.createToken(t, session, csrf, map[string]any{
		"name": "full", "permissions": auth.PermissionsFor(auth.RoleAdmin),
	})

	status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/nodes/1/rename", token, `{"name":"new-name"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"ok":true`) {
		t.Fatalf("bearer rename = %d %s", status, raw)
	}
	if !strings.Contains(h.cliLog(t), "nodes rename -i 1 new-name") {
		t.Fatalf("rename argv missing:\n%s", h.cliLog(t))
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/nodes/2", token, "")
	if status != http.StatusOK || !strings.Contains(raw, `"name":"phone"`) {
		t.Fatalf("get node = %d %s", status, raw)
	}
	if status, _, _ = h.bearerCall(t, http.MethodGet, "/api/nodes/99", token, ""); status != http.StatusNotFound {
		t.Fatalf("missing node = %d", status)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/meta", token, "")
	meta := decodeJSON(t, raw)
	if status != http.StatusOK || meta["admin_user"] != "admin" || meta["hidden_path"] != testBase {
		t.Fatalf("meta = %d %s", status, raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/overview", token, "")
	overview := decodeJSON(t, raw)
	nodes, _ := overview["nodes"].(map[string]any)
	if status != http.StatusOK || nodes["total"] != float64(2) || overview["users"] == nil || overview["keys"] == nil {
		t.Fatalf("overview = %d %s", status, raw)
	}
	if overview["policy"] == nil || overview["dns"] == nil {
		t.Fatalf("overview missing sections: %s", raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/diagnose", token, "")
	diag := decodeJSON(t, raw)
	if status != http.StatusOK || diag["expired_nodes"] == nil || diag["expired_unused_keys"] == nil {
		t.Fatalf("diagnose = %d %s", status, raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/policy/check", token, `{"text":"{\"acls\":[]}"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"valid":true`) {
		t.Fatalf("policy check = %d %s", status, raw)
	}
	log := h.cliLog(t)
	if !strings.Contains(log, "policy check -f ") || strings.Contains(log, "policy set -f ") {
		t.Fatalf("policy check ran set or skipped check:\n%s", log)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/policy/check", token, `{"text":"  "}`); status != http.StatusBadRequest {
		t.Fatalf("empty policy check = %d", status)
	}

	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"list_users"}`)
	call := decodeJSON(t, raw)
	if status != http.StatusOK || call["ok"] != true || call["result"] == nil {
		t.Fatalf("call = %d %s", status, raw)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"nope"}`); status != http.StatusBadRequest {
		t.Fatalf("unknown tool = %d", status)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/call", token, `{}`); status != http.StatusBadRequest {
		t.Fatalf("missing tool = %d", status)
	}
	if status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"delete_node","arguments":{"id":"bad"}}`); status != http.StatusBadRequest || !strings.Contains(raw, `"error"`) {
		t.Fatalf("bad args = %d %s", status, raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/tools", token, "")
	manifest := decodeJSON(t, raw)
	if status != http.StatusOK || !strings.Contains(raw, `"check_policy"`) || !strings.Contains(raw, `"input_schema"`) {
		t.Fatalf("tools manifest = %d %s", status, raw)
	}
	if tc, _ := manifest["tools"].([]any); len(tc) < 20 {
		t.Fatalf("manifest too small: %s", raw)
	}

	// Session behaviour is unchanged: cookie write needs CSRF.
	req := jsonRequest(http.MethodPost, testBase+"/api/nodes/1/rename", `{"name":"cookie-name"}`, auth.CookieSession+"="+session)
	resp := h.do(req)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie write without csrf = %d", resp.StatusCode)
	}
	resp.Body.Close()
	req = jsonRequest(http.MethodPost, testBase+"/api/nodes/1/rename", `{"name":"cookie-name"}`,
		auth.CookieSession+"="+session, auth.CookieCSRF+"="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp = h.do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cookie write with csrf = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestTokenPermissionsAndZones(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	zoned, _ := h.createToken(t, session, csrf, map[string]any{
		"name":               "zone-alice",
		"permissions":        []string{"nodes.view", "nodes.manage", "keys.view", "keys.manage"},
		"headscale_user_ids": []uint64{1},
	})

	status, raw, _ := h.bearerCall(t, http.MethodGet, "/api/nodes", zoned, "")
	var nodes struct {
		Nodes []nodeView `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil || status != http.StatusOK {
		t.Fatalf("zoned nodes = %d %s", status, raw)
	}
	if len(nodes.Nodes) != 1 || nodes.Nodes[0].ID != 1 {
		t.Fatalf("zone filter leaked nodes: %+v", nodes.Nodes)
	}

	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/nodes/2/rename", zoned, `{"name":"stolen"}`); status != http.StatusForbidden {
		t.Fatalf("out-of-zone rename = %d", status)
	}
	if strings.Contains(h.cliLog(t), "nodes rename -i 2") {
		t.Fatal("out-of-zone rename reached the CLI")
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/nodes/1/rename", zoned, `{"name":"mine"}`); status != http.StatusOK {
		t.Fatalf("in-zone rename = %d", status)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/keys", zoned, "")
	var keys struct {
		Keys []keyView `json:"keys"`
	}
	if err := json.Unmarshal([]byte(raw), &keys); err != nil || status != http.StatusOK {
		t.Fatalf("zoned keys = %d %s", status, raw)
	}
	if len(keys.Keys) != 1 || keys.Keys[0].ID != 4 {
		t.Fatalf("zone filter leaked keys: %+v", keys.Keys)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/keys", zoned, `{"user_id":2,"expiration":"1h"}`); status != http.StatusForbidden {
		t.Fatalf("out-of-zone key create = %d", status)
	}
	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/keys", zoned, `{"user_id":1,"expiration":"1h"}`)
	if status != http.StatusOK || !strings.Contains(raw, "hskey-auth-full-secret") {
		t.Fatalf("in-zone key create = %d %s", status, raw)
	}

	if status, _, _ = h.bearerCall(t, http.MethodGet, "/api/policy", zoned, ""); status != http.StatusForbidden {
		t.Fatalf("policy without permission = %d", status)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/users", zoned, `{"name":"carol"}`); status != http.StatusForbidden {
		t.Fatalf("users without permission = %d", status)
	}
	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/call", zoned, `{"tool":"delete_user","arguments":{"id":2}}`)
	if status != http.StatusForbidden || !strings.Contains(raw, `"ok":false`) || !strings.Contains(raw, "headscale_users.manage") {
		t.Fatalf("call denied = %d %s", status, raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/tools", zoned, "")
	if status != http.StatusOK || strings.Contains(raw, `"create_user"`) || !strings.Contains(raw, `"delete_node"`) {
		t.Fatalf("manifest should be permission-filtered: %s", raw)
	}

	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/overview", zoned, "")
	overview := decodeJSON(t, raw)
	if status != http.StatusOK || overview["nodes"] == nil || overview["keys"] == nil {
		t.Fatalf("zoned overview = %d %s", status, raw)
	}
	if overview["users"] != nil || overview["policy"] != nil || overview["dns"] != nil {
		t.Fatalf("overview leaked forbidden sections: %s", raw)
	}

	usermgr, _ := h.createToken(t, session, csrf, map[string]any{
		"name":               "user-manager",
		"permissions":        []string{"headscale_users.view", "headscale_users.manage"},
		"headscale_user_ids": []uint64{1},
	})
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/users", usermgr, `{"name":"carol"}`); status != http.StatusForbidden {
		t.Fatalf("zoned user create = %d", status)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/users/2/rename", usermgr, `{"name":"mallory"}`); status != http.StatusForbidden {
		t.Fatalf("out-of-zone user rename = %d", status)
	}
	if status, _, _ = h.bearerCall(t, http.MethodPost, "/api/users/1/rename", usermgr, `{"name":"alice2"}`); status != http.StatusOK {
		t.Fatalf("in-zone user rename = %d", status)
	}
	status, raw, _ = h.bearerCall(t, http.MethodGet, "/api/users", usermgr, "")
	if status != http.StatusOK || !strings.Contains(raw, `"alice"`) || strings.Contains(raw, `"bob"`) {
		t.Fatalf("zoned users = %d %s", status, raw)
	}
}

func mcpPost(t *testing.T, h *harness, token, body string) (int, string) {
	t.Helper()
	status, raw, _ := h.bearerCall(t, http.MethodPost, "/mcp", token, body)
	return status, raw
}

func mcpResult(t *testing.T, raw string) map[string]any {
	t.Helper()
	var envelope struct {
		JSONRPC string         `json:"jsonrpc"`
		ID      any            `json:"id"`
		Result  map[string]any `json:"result"`
		Error   map[string]any `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("invalid MCP response %q: %v", raw, err)
	}
	if envelope.JSONRPC != "2.0" {
		t.Fatalf("jsonrpc = %q", envelope.JSONRPC)
	}
	return map[string]any{"id": envelope.ID, "result": envelope.Result, "error": envelope.Error, "raw": raw}
}

func TestMCPEndpoint(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	token, _ := h.createToken(t, session, csrf, map[string]any{"name": "mcp", "permissions": auth.PermissionsFor(auth.RoleAdmin)})

	// Unauthenticated and session-cookie requests are refused.
	if status, _, _ := h.bearerCall(t, http.MethodPost, "/mcp", "", `{}`); status != http.StatusUnauthorized {
		t.Fatalf("mcp without token = %d", status)
	}
	req := jsonRequest(http.MethodPost, testBase+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		auth.CookieSession+"="+session, auth.CookieCSRF+"="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp := h.do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("mcp with session cookie = %d", resp.StatusCode)
	}
	resp.Body.Close()
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/mcp", token, ""); status != http.StatusMethodNotAllowed {
		t.Fatalf("mcp GET = %d", status)
	}

	status, raw := mcpPost(t, h, token, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	result, _ := mcpResult(t, raw)["result"].(map[string]any)
	if status != http.StatusOK || result["protocolVersion"] != "2025-03-26" || result["serverInfo"] == nil || result["capabilities"] == nil {
		t.Fatalf("initialize = %d %s", status, raw)
	}
	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	result, _ = mcpResult(t, raw)["result"].(map[string]any)
	if status != http.StatusOK || result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("fallback protocol = %d %s", status, raw)
	}

	// Notifications get 202 and an empty body.
	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if status != http.StatusAccepted || raw != "" {
		t.Fatalf("initialized notification = %d %q", status, raw)
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":"p","method":"ping"}`)
	if status != http.StatusOK || mcpResult(t, raw)["result"] == nil {
		t.Fatalf("ping = %d %s", status, raw)
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	tools, _ := mcpResult(t, raw)["result"].(map[string]any)["tools"].([]any)
	if status != http.StatusOK || len(tools) < 20 {
		t.Fatalf("tools/list = %d %s", status, raw)
	}
	first, _ := tools[0].(map[string]any)
	if first["name"] == nil || first["description"] == nil || first["inputSchema"] == nil {
		t.Fatalf("tool shape = %v", first)
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"rename_node","arguments":{"id":1,"name":"mcp-name"}}}`)
	callResult, _ := mcpResult(t, raw)["result"].(map[string]any)
	if status != http.StatusOK || callResult["isError"] != false {
		t.Fatalf("tools/call = %d %s", status, raw)
	}
	if !strings.Contains(h.cliLog(t), "nodes rename -i 1 mcp-name") {
		t.Fatalf("MCP rename did not reach CLI:\n%s", h.cliLog(t))
	}
	content, _ := callResult["content"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["type"] != "text" {
		t.Fatalf("tools/call content = %v", callResult["content"])
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"rename_node","arguments":{"id":1,"name":"-bad"}}}`)
	callResult, _ = mcpResult(t, raw)["result"].(map[string]any)
	if status != http.StatusOK || callResult["isError"] != true {
		t.Fatalf("invalid tool args = %d %s", status, raw)
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"missing_tool","arguments":{}}}`)
	respObj := mcpResult(t, raw)
	if status != http.StatusOK || respObj["error"] == nil || respObj["error"].(map[string]any)["code"] != float64(-32602) {
		t.Fatalf("unknown tool = %d %s", status, raw)
	}

	status, raw = mcpPost(t, h, token, `{"jsonrpc":"2.0","id":7,"method":"bogus/method"}`)
	respObj = mcpResult(t, raw)
	if status != http.StatusOK || respObj["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatalf("unknown method = %d %s", status, raw)
	}

	status, raw = mcpPost(t, h, token, `not json`)
	respObj = mcpResult(t, raw)
	if status != http.StatusOK || respObj["error"].(map[string]any)["code"] != float64(-32700) {
		t.Fatalf("parse error = %d %s", status, raw)
	}

	// Batches: responses only for requests, notifications are dropped.
	status, raw = mcpPost(t, h, token, `[{"jsonrpc":"2.0","id":8,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":9,"method":"tools/list"}]`)
	var batch []map[string]any
	if err := json.Unmarshal([]byte(raw), &batch); err != nil || status != http.StatusOK || len(batch) != 2 {
		t.Fatalf("batch = %d %s", status, raw)
	}

	// Permission filtering applies to tools/list and tools/call.
	limited, _ := h.createToken(t, session, csrf, map[string]any{
		"name": "reader", "permissions": []string{"nodes.view"},
	})
	status, raw = mcpPost(t, h, limited, `{"jsonrpc":"2.0","id":10,"method":"tools/list"}`)
	result, _ = mcpResult(t, raw)["result"].(map[string]any)
	tools, _ = result["tools"].([]any)
	if status != http.StatusOK || len(tools) == 0 {
		t.Fatalf("limited tools/list = %d %s", status, raw)
	}
	for _, rawTool := range tools {
		name := rawTool.(map[string]any)["name"].(string)
		if name != "overview" && name != "diagnose" && name != "get_meta" && name != "list_nodes" && name != "get_node" {
			t.Fatalf("limited token sees tool %q: %s", name, raw)
		}
	}
	status, raw = mcpPost(t, h, limited, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"delete_node","arguments":{"id":1}}}`)
	callResult, _ = mcpResult(t, raw)["result"].(map[string]any)
	if status != http.StatusOK || callResult["isError"] != true {
		t.Fatalf("limited tools/call = %d %s", status, raw)
	}
}

func TestTokenAuditLog(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)

	// Session requests are not AI audit entries.
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/nodes", "", session, csrf); status != http.StatusOK {
		t.Fatalf("session nodes = %d", status)
	}
	status, parsed := h.apiJSON(t, http.MethodGet, "/api/audit", "", session, csrf)
	if status != http.StatusOK || len(parsed["entries"].([]any)) != 0 {
		t.Fatalf("audit before tokens = %d %v", status, parsed)
	}

	token, record := h.createToken(t, session, csrf, map[string]any{
		"name": "auditor", "permissions": []string{"nodes.view", "policy.manage", "keys.manage"},
	})
	tokenID, _ := record["id"].(string)
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/api/overview", token, ""); status != http.StatusOK {
		t.Fatalf("overview with token = %d", status)
	}
	const sentinel = "TOP-SECRET-POLICY-TEXT"
	if status, _, _ := h.bearerCall(t, http.MethodPut, "/api/policy", token, `{"text":"`+sentinel+`"}`); status != http.StatusOK {
		t.Fatalf("set policy with token = %d", status)
	}
	if status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"create_key","arguments":{"user_id":1,"expiration":"1h"}}`); status != http.StatusOK {
		t.Fatalf("create key via call = %d %s", status, raw)
	}
	if status, raw := mcpPost(t, h, token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_nodes","arguments":{}}}`); status != http.StatusOK || !strings.Contains(raw, `"isError":false`) {
		t.Fatalf("mcp list nodes = %d %s", status, raw)
	}
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/api/nodes", token, ""); status != http.StatusOK {
		t.Fatalf("bearer nodes = %d", status)
	}

	status, parsed = h.apiJSON(t, http.MethodGet, "/api/audit?limit=10", "", session, csrf)
	entries, _ := parsed["entries"].([]any)
	if status != http.StatusOK || len(entries) != 5 {
		t.Fatalf("audit entries = %d %v", status, parsed)
	}
	encoded, _ := json.Marshal(entries)
	text := string(encoded)
	if strings.Contains(text, sentinel) || strings.Contains(text, "hskey-auth-full-secret") {
		t.Fatalf("audit leaked arguments or results: %s", text)
	}
	for _, rawEntry := range entries {
		entry := rawEntry.(map[string]any)
		if entry["token_id"] != tokenID || entry["token_name"] != "auditor" || entry["ok"] != true {
			t.Fatalf("audit entry = %v", entry)
		}
	}
	last := entries[len(entries)-1].(map[string]any)
	if last["tool"] != "list_nodes" {
		t.Fatalf("order/entries = %v", entries)
	}

	if status, _ := h.apiJSON(t, http.MethodGet, "/api/audit?limit=abc", "", session, csrf); status != http.StatusBadRequest {
		t.Fatalf("bad audit limit = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/audit", "", session, csrf); status != http.StatusOK {
		t.Fatalf("default audit limit = %d", status)
	}
	info, err := os.Stat(h.log[:len(h.log)-len("/log")] + "/state/audit.log")
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("audit file = %v %v", info, err)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
