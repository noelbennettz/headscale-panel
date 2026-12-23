package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"headscale-panel/internal/auth"
)

func TestGlobalAIAccessSwitch(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	token, _ := h.createToken(t, session, csrf, map[string]any{"name": "full", "permissions": auth.PermissionsFor(auth.RoleAdmin)})

	status, parsed := h.apiJSON(t, http.MethodGet, "/api/ai-access", "", session, csrf)
	if status != http.StatusOK || parsed["enabled"] != true {
		t.Fatalf("initial ai-access = %d %v", status, parsed)
	}

	if status, parsed = h.apiJSON(t, http.MethodPut, "/api/ai-access", `{"enabled":false}`, session, csrf); status != http.StatusOK || parsed["ok"] != true || parsed["enabled"] != false {
		t.Fatalf("disable = %d %v", status, parsed)
	}
	if status, parsed = h.apiJSON(t, http.MethodGet, "/api/ai-access", "", session, csrf); status != http.StatusOK || parsed["enabled"] != false {
		t.Fatalf("after disable = %d %v", status, parsed)
	}

	// Every Bearer surface is refused with 403 while the switch is off.
	status, raw, _ := h.bearerCall(t, http.MethodGet, "/api/nodes", token, "")
	if status != http.StatusForbidden || !strings.Contains(raw, "AI access is disabled") {
		t.Fatalf("disabled bearer REST = %d %s", status, raw)
	}
	status, raw, _ = h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"list_nodes"}`)
	if status != http.StatusForbidden || !strings.Contains(raw, "AI access is disabled") {
		t.Fatalf("disabled bearer call = %d %s", status, raw)
	}
	status, raw, _ = h.bearerCall(t, http.MethodPost, "/mcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if status != http.StatusForbidden || !strings.Contains(raw, "AI access is disabled") {
		t.Fatalf("disabled MCP = %d %s", status, raw)
	}

	// The browser session is unaffected and tokens are still listed.
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/nodes", "", session, csrf); status != http.StatusOK {
		t.Fatalf("session while disabled = %d", status)
	}
	status, list := h.apiJSON(t, http.MethodGet, "/api/tokens", "", session, csrf)
	if status != http.StatusOK || len(list["tokens"].([]any)) != 1 {
		t.Fatalf("tokens while disabled = %d %v", status, list)
	}

	if status, parsed = h.apiJSON(t, http.MethodPut, "/api/ai-access", `{"enabled":true}`, session, csrf); status != http.StatusOK || parsed["enabled"] != true {
		t.Fatalf("enable = %d %v", status, parsed)
	}
	if status, _, _ := h.bearerCall(t, http.MethodGet, "/api/nodes", token, ""); status != http.StatusOK {
		t.Fatalf("bearer after enable = %d", status)
	}

	for _, body := range []string{`{}`, `{"enabled":"yes"}`, `not json`} {
		if status, _ := h.apiJSON(t, http.MethodPut, "/api/ai-access", body, session, csrf); status != http.StatusBadRequest {
			t.Errorf("bad switch body %s = %d", body, status)
		}
	}
	viewerID := h.createAccount(t, session, csrf, `{"username":"viewer1","password":"viewer-pass-123","role":"viewer"}`)
	_ = viewerID
	viewerSession, viewerCSRF := h.loginAs(t, "viewer1", "viewer-pass-123")
	if status, _ := h.apiJSON(t, http.MethodGet, "/api/ai-access", "", viewerSession, viewerCSRF); status != http.StatusForbidden {
		t.Fatalf("viewer get ai-access = %d", status)
	}
	if status, _ := h.apiJSON(t, http.MethodPut, "/api/ai-access", `{"enabled":false}`, viewerSession, viewerCSRF); status != http.StatusForbidden {
		t.Fatalf("viewer put ai-access = %d", status)
	}
}

type dryRunCase struct {
	tool string
	args map[string]any
}

func TestDryRunPreviewsAllMutations(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	token, _ := h.createToken(t, session, csrf, map[string]any{"name": "full", "permissions": auth.PermissionsFor(auth.RoleAdmin)})
	beforeRecords := strings.TrimSpace(readFileString(t, h.recPath))

	cases := []dryRunCase{
		{"register_node", map[string]any{"key": "hskey-authreq-abc", "user": "alice"}},
		{"rename_node", map[string]any{"id": 1, "name": "preview-name"}},
		{"expire_node", map[string]any{"id": 1, "mode": "at", "at": "2026-02-01T00:00:00Z"}},
		{"set_node_tags", map[string]any{"id": 1, "tags": []string{"tag:preview"}}},
		{"set_node_routes", map[string]any{"id": 1, "routes": []string{"10.0.0.0/8"}}},
		{"delete_node", map[string]any{"id": 1}},
		{"create_user", map[string]any{"name": "carol"}},
		{"rename_user", map[string]any{"id": 2, "name": "bobby"}},
		{"delete_user", map[string]any{"id": 2}},
		{"create_key", map[string]any{"user_id": 1}},
		{"expire_key", map[string]any{"id": 4}},
		{"delete_key", map[string]any{"id": 4}},
		{"set_policy", map[string]any{"text": `{"acls":[]}`}},
		{"set_dns_records", map[string]any{"records": []map[string]string{{"name": "new.example.com", "type": "A", "value": "100.64.0.9"}}}},
	}
	for _, tc := range cases {
		args := make(map[string]any, len(tc.args)+1)
		for k, v := range tc.args {
			args[k] = v
		}
		args["dry_run"] = true
		body, err := json.Marshal(map[string]any{"tool": tc.tool, "arguments": args})
		if err != nil {
			t.Fatal(err)
		}
		status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/call", token, string(body))
		if status != http.StatusOK {
			t.Fatalf("dry-run %s = %d %s", tc.tool, status, raw)
		}
		envelope := decodeJSON(t, raw)
		result, _ := envelope["result"].(map[string]any)
		if envelope["ok"] != true || result["dry_run"] != true || result["tool"] != tc.tool || result["effect"] == nil {
			t.Fatalf("dry-run %s result = %s", tc.tool, raw)
		}
		switch tc.tool {
		case "rename_node":
			changes := result["changes"].(map[string]any)
			if changes["name"] != "preview-name" || !strings.Contains(raw, `"current"`) {
				t.Fatalf("rename preview = %s", raw)
			}
		case "delete_user":
			impact := result["impact"].(map[string]any)
			if impact["nodes_owned"] != float64(1) || impact["keys_owned"] != float64(1) {
				t.Fatalf("delete_user impact = %s", raw)
			}
		case "set_policy":
			if result["valid"] != true {
				t.Fatalf("set_policy preview = %s", raw)
			}
		case "set_dns_records":
			changes := result["changes"].(map[string]any)
			if changes["count"] != float64(1) {
				t.Fatalf("dns preview = %s", raw)
			}
		case "register_node", "create_key":
			if strings.Contains(raw, "hskey-authreq-abc") || strings.Contains(raw, "hskey-auth-full-secret") {
				t.Fatalf("%s preview leaked a secret: %s", tc.tool, raw)
			}
		}
	}

	log := h.cliLog(t)
	for _, forbidden := range []string{
		"nodes rename", "nodes expire", "nodes tag", "nodes approve-routes", "nodes delete",
		"auth register", "users create", "users rename", "users destroy",
		"preauthkeys create", "preauthkeys expire", "preauthkeys delete", "policy set",
	} {
		if strings.Contains(log, forbidden) {
			t.Errorf("dry run executed %q:\n%s", forbidden, log)
		}
	}
	if !strings.Contains(log, "policy check -f ") {
		t.Errorf("set_policy dry run did not validate the policy:\n%s", log)
	}
	if after := strings.TrimSpace(readFileString(t, h.recPath)); after != beforeRecords {
		t.Fatalf("dry-run set_dns_records changed the records file:\n%s", after)
	}

	// Dry-run still enforces validation, zone scope and permissions.
	bad := []string{
		`{"tool":"rename_node","arguments":{"id":1,"name":"-bad","dry_run":true}}`,
		`{"tool":"delete_node","arguments":{"id":99,"dry_run":true}}`,
		`{"tool":"set_node_tags","arguments":{"id":1,"tags":[],"dry_run":true}}`,
		`{"tool":"set_policy","arguments":{"text":"  ","dry_run":true}}`,
	}
	for _, payload := range bad {
		if status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/call", token, payload); status < 400 || status >= 500 {
			t.Errorf("invalid dry-run %s = %d %s", payload, status, raw)
		}
	}

	// Read-only operations ignore dry_run and run normally.
	status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/call", token, `{"tool":"list_nodes","arguments":{"dry_run":true}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"nodes"`) || strings.Contains(raw, `"dry_run":true`) {
		t.Fatalf("read-only dry_run = %d %s", status, raw)
	}

	// The token audit records the dry-run flag.
	status, parsed := h.apiJSON(t, http.MethodGet, "/api/audit?limit=100", "", session, csrf)
	if status != http.StatusOK {
		t.Fatalf("audit = %d", status)
	}
	entries := parsed["entries"].([]any)
	sawDryRun := false
	for _, rawEntry := range entries {
		entry := rawEntry.(map[string]any)
		if entry["dry_run"] == true && entry["tool"] == "delete_node" && entry["ok"] == true {
			sawDryRun = true
		}
	}
	if !sawDryRun {
		t.Fatalf("audit lacks the dry-run entry: %v", entries)
	}
}

func TestDryRunZoneScopeAndMCP(t *testing.T) {
	h := newHarness(t)
	session, csrf := h.setupAndLogin(t)
	zoned, _ := h.createToken(t, session, csrf, map[string]any{
		"name":               "zone-alice",
		"permissions":        []string{"nodes.view", "nodes.manage"},
		"headscale_user_ids": []uint64{1},
	})
	status, raw, _ := h.bearerCall(t, http.MethodPost, "/api/call", zoned, `{"tool":"delete_node","arguments":{"id":2,"dry_run":true}}`)
	if status != http.StatusForbidden || !strings.Contains(raw, "zones") {
		t.Fatalf("out-of-zone dry run = %d %s", status, raw)
	}

	status, raw = mcpPost(t, h, zoned, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"dry_run"`) {
		t.Fatalf("tools/list lacks dry_run schema: %s", raw)
	}
	status, raw = mcpPost(t, h, zoned, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"rename_node","arguments":{"id":1,"name":"mcp-dry","dry_run":true}}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"isError":false`) || !strings.Contains(raw, `dry_run`) {
		t.Fatalf("MCP dry run = %d %s", status, raw)
	}
	if strings.Contains(h.cliLog(t), "nodes rename -i 1 mcp-dry") {
		t.Fatal("MCP dry run reached the CLI mutation")
	}
	status, raw = mcpPost(t, h, zoned, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"delete_node","arguments":{"id":2,"dry_run":true}}}`)
	if status != http.StatusOK || !strings.Contains(raw, `"isError":true`) {
		t.Fatalf("MCP out-of-zone dry run = %d %s", status, raw)
	}
}
