package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/dnsconf"
	"headscale-panel/internal/hsc"
	"headscale-panel/internal/version"
)

// opError carries the HTTP status an operation failure maps to.
type opError struct {
	status  int
	message string
}

func (e *opError) Error() string { return e.message }

func opFail(status int, format string, args ...any) error {
	return &opError{status: status, message: fmt.Sprintf(format, args...)}
}

func opErrorStatus(err error) (int, string) {
	var failure *opError
	if errors.As(err, &failure) {
		return failure.status, failure.message
	}
	return fiber.StatusInternalServerError, err.Error()
}

// operation is one unit of work defined once and exposed through the REST
// adapters, the /api/call dispatcher and the MCP tools.
type operation struct {
	Name        string
	Description string
	Permission  string
	ReadOnly    bool
	Schema      map[string]any
	Run         func(h *handlers, p auth.Principal, args json.RawMessage) (any, error)
}

var operations = []operation{
	{
		Name: "get_meta", ReadOnly: true,
		Description: "Panel and Headscale versions plus TLS certificate summary.",
		Schema:      schemaObject(nil),
		Run:         opGetMeta,
	},
	{
		Name: "overview", ReadOnly: true,
		Description: "One-call snapshot: versions, node/user/key counts, TLS summary and DNS/policy availability, limited to the caller's permissions and zones.",
		Schema:      schemaObject(nil),
		Run:         opOverview,
	},
	{
		Name: "diagnose", ReadOnly: true,
		Description: "Find problems: expired and soon-expiring nodes, unused expired or soon-expiring pre-auth keys, and users with no nodes in scope.",
		Schema:      schemaObject(nil),
		Run:         opDiagnose,
	},

	{
		Name: "list_nodes", Permission: auth.PermNodesView, ReadOnly: true,
		Description: "List Headscale machines visible to the caller, with addresses, tags, expiry (epoch seconds) and approved routes.",
		Schema:      schemaObject(nil),
		Run:         opListNodes,
	},
	{
		Name: "get_node", Permission: auth.PermNodesView, ReadOnly: true,
		Description: "Get one machine by numeric ID.",
		Schema:      schemaObject(map[string]any{"id": intProp("Machine ID.")}, "id"),
		Run:         opGetNode,
	},
	{
		Name: "register_node", Permission: auth.PermNodesManage,
		Description: "Register a pending machine from the tailscale up login URL or auth key for a Headscale user.",
		Schema: schemaObject(map[string]any{
			"key":  stringProp("Registration URL printed by tailscale up, or the bare auth request key."),
			"user": stringProp("Headscale user name that will own the machine."),
		}, "key", "user"),
		Run: opRegisterNode,
	},
	{
		Name: "rename_node", Permission: auth.PermNodesManage,
		Description: "Change a machine's display name.",
		Schema: schemaObject(map[string]any{
			"id":   intProp("Machine ID."),
			"name": stringProp("New display name: letters, digits, dots, underscores or hyphens."),
		}, "id", "name"),
		Run: opRenameNode,
	},
	{
		Name: "expire_node", Permission: auth.PermNodesManage,
		Description: "Expire a machine now, set an RFC3339 expiry, or disable expiry so it never expires.",
		Schema: schemaObject(map[string]any{
			"id":   intProp("Machine ID."),
			"mode": enumProp("now logs the machine out immediately; at sets expiry to at; disable clears expiry.", "now", "at", "disable"),
			"at":   stringProp("RFC3339 timestamp, required when mode is at."),
		}, "id", "mode"),
		Run: opExpireNode,
	},
	{
		Name: "set_node_tags", Permission: auth.PermNodesManage,
		Description: "Replace a machine's tags. Headscale needs at least one tag.",
		Schema: schemaObject(map[string]any{
			"id":   intProp("Machine ID."),
			"tags": stringArrayProp("Tags such as tag:server."),
		}, "id", "tags"),
		Run: opSetNodeTags,
	},
	{
		Name: "set_node_routes", Permission: auth.PermNodesManage,
		Description: "Replace the approved subnet routes of a machine. An empty list withdraws all routes.",
		Schema: schemaObject(map[string]any{
			"id":     intProp("Machine ID."),
			"routes": stringArrayProp("CIDR ranges such as 192.168.1.0/24."),
		}, "id", "routes"),
		Run: opSetNodeRoutes,
	},
	{
		Name: "delete_node", Permission: auth.PermNodesManage,
		Description: "Delete a machine from Headscale. This cannot be undone.",
		Schema:      schemaObject(map[string]any{"id": intProp("Machine ID.")}, "id"),
		Run:         opDeleteNode,
	},

	{
		Name: "list_users", Permission: auth.PermHeadscaleUsersView, ReadOnly: true,
		Description: "List Headscale users visible to the caller.",
		Schema:      schemaObject(nil),
		Run:         opListUsers,
	},
	{
		Name: "create_user", Permission: auth.PermHeadscaleUsersManage,
		Description: "Create a Headscale user with optional display name and email.",
		Schema: schemaObject(map[string]any{
			"name":         stringProp("User name."),
			"display_name": stringProp("Optional display name."),
			"email":        stringProp("Optional email address."),
		}, "name"),
		Run: opCreateUser,
	},
	{
		Name: "rename_user", Permission: auth.PermHeadscaleUsersManage,
		Description: "Rename a Headscale user.",
		Schema: schemaObject(map[string]any{
			"id":   intProp("User ID."),
			"name": stringProp("New user name."),
		}, "id", "name"),
		Run: opRenameUser,
	},
	{
		Name: "delete_user", Permission: auth.PermHeadscaleUsersManage,
		Description: "Delete a Headscale user and its pre-auth keys. This cannot be undone.",
		Schema:      schemaObject(map[string]any{"id": intProp("User ID.")}, "id"),
		Run:         opDeleteUser,
	},

	{
		Name: "list_keys", Permission: auth.PermKeysView, ReadOnly: true,
		Description: "List pre-auth keys visible to the caller with their user, flags, tags and expiry (epoch seconds).",
		Schema:      schemaObject(nil),
		Run:         opListKeys,
	},
	{
		Name: "create_key", Permission: auth.PermKeysManage,
		Description: "Create a pre-auth key. Returns the full key value once; store it securely.",
		Schema: schemaObject(map[string]any{
			"user_id":    intProp("Headscale user ID that owns the key."),
			"expiration": stringProp("Duration such as 30m, 24h or 7d. Defaults to 1h."),
			"reusable":   boolProp("Whether the key can register more than one machine."),
			"ephemeral":  boolProp("Whether machines registered with the key are ephemeral."),
			"tags":       stringArrayProp("Optional tags applied to machines registered with the key."),
		}, "user_id"),
		Run: opCreateKey,
	},
	{
		Name: "expire_key", Permission: auth.PermKeysManage,
		Description: "Expire a pre-auth key immediately.",
		Schema:      schemaObject(map[string]any{"id": intProp("Pre-auth key ID.")}, "id"),
		Run:         opExpireKey,
	},
	{
		Name: "delete_key", Permission: auth.PermKeysManage,
		Description: "Delete a pre-auth key.",
		Schema:      schemaObject(map[string]any{"id": intProp("Pre-auth key ID.")}, "id"),
		Run:         opDeleteKey,
	},

	{
		Name: "get_policy", Permission: auth.PermPolicyView, ReadOnly: true,
		Description: "Read the access control policy as HuJSON.",
		Schema:      schemaObject(nil),
		Run:         opGetPolicy,
	},
	{
		Name: "check_policy", Permission: auth.PermPolicyView, ReadOnly: true,
		Description: "Validate a HuJSON policy with Headscale without saving it (dry run).",
		Schema:      schemaObject(map[string]any{"text": stringProp("Full HuJSON policy text.")}, "text"),
		Run:         opCheckPolicy,
	},
	{
		Name: "set_policy", Permission: auth.PermPolicyManage,
		Description: "Check and save a HuJSON policy. Requires Headscale database policy mode.",
		Schema:      schemaObject(map[string]any{"text": stringProp("Full HuJSON policy text.")}, "text"),
		Run:         opSetPolicy,
	},

	{
		Name: "get_dns", Permission: auth.PermDNSView, ReadOnly: true,
		Description: "Read Headscale DNS settings and the extra DNS records file.",
		Schema:      schemaObject(nil),
		Run:         opGetDNS,
	},
	{
		Name: "set_dns_records", Permission: auth.PermDNSManage,
		Description: "Replace the extra DNS records file with A/AAAA records.",
		Schema: schemaObject(map[string]any{
			"records": map[string]any{
				"type":        "array",
				"description": "Full replacement list of records.",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":  stringProp("DNS name, e.g. grafana.example.com."),
						"type":  enumProp("Record type.", "A", "AAAA"),
						"value": stringProp("IP address matching the type."),
					},
					"required": []string{"name", "type", "value"},
				},
			},
		}, "records"),
		Run: opSetDNSRecords,
	},
}

var operationIndex = func() map[string]*operation {
	index := make(map[string]*operation, len(operations))
	for i := range operations {
		index[operations[i].Name] = &operations[i]
	}
	return index
}()

func operationByName(name string) (operation, bool) {
	tool, ok := operationIndex[name]
	if !ok {
		return operation{}, false
	}
	return *tool, true
}

func schemaObject(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	object := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		object["required"] = required
	}
	return object
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intProp(description string) map[string]any {
	return map[string]any{"type": "integer", "minimum": 1, "description": description}
}

func boolProp(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func enumProp(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": description}
}

func stringArrayProp(description string) map[string]any {
	return map[string]any{"type": "array", "description": description, "items": map[string]any{"type": "string"}}
}

func operationAllowed(p auth.Principal, tool operation) bool {
	return tool.Permission == "" || p.Has(tool.Permission)
}

func decodeArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return opFail(fiber.StatusBadRequest, "invalid arguments: %s", err.Error())
	}
	return nil
}

func requireID(id uint64) error {
	if id == 0 {
		return opFail(fiber.StatusBadRequest, "invalid identifier")
	}
	return nil
}

// invokeOperation authorizes, runs and audits one tool call. Arguments and
// results stay out of the audit log.
func (h *handlers) invokeOperation(p auth.Principal, tool operation, raw json.RawMessage) (any, error) {
	started := time.Now()
	entry := auditEntry{
		Time:      started.UTC().Format(time.RFC3339),
		TokenID:   strings.TrimPrefix(p.UserID, "token:"),
		TokenName: p.Username,
		Tool:      tool.Name,
	}
	var result any
	var err error
	if !operationAllowed(p, tool) {
		err = opFail(fiber.StatusForbidden, "this account may not call %s (missing %s)", tool.Name, tool.Permission)
	} else {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			raw = json.RawMessage("{}")
		}
		result, err = tool.Run(h, p, raw)
	}
	entry.DurationMS = time.Since(started).Milliseconds()
	if p.Role == auth.RoleToken {
		if err != nil {
			entry.Status, entry.Error = opErrorStatus(err)
		} else {
			entry.OK = true
		}
		h.recordAudit(entry)
	}
	if err != nil {
		status, message := opErrorStatus(err)
		return nil, &opError{status: status, message: message}
	}
	return result, nil
}

func visibleNodes(h *handlers, p auth.Principal) ([]hsc.Node, error) {
	nodes, err := h.hs.Nodes(context.Background())
	if err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	if p.AllowsAllHeadscaleUsers() {
		return nodes, nil
	}
	out := make([]hsc.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.User != nil && p.CanAccessHeadscaleUser(node.User.ID) {
			out = append(out, node)
		}
	}
	return out, nil
}

func visibleUsers(h *handlers, p auth.Principal) ([]hsc.User, error) {
	users, err := h.hs.Users(context.Background())
	if err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	if p.AllowsAllHeadscaleUsers() {
		return users, nil
	}
	out := make([]hsc.User, 0, len(users))
	for _, user := range users {
		if p.CanAccessHeadscaleUser(user.ID) {
			out = append(out, user)
		}
	}
	return out, nil
}

func visibleKeys(h *handlers, p auth.Principal) ([]hsc.PreAuthKey, error) {
	keys, err := h.hs.PreAuthKeys(context.Background())
	if err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	if p.AllowsAllHeadscaleUsers() {
		return keys, nil
	}
	out := make([]hsc.PreAuthKey, 0, len(keys))
	for _, key := range keys {
		if key.User != nil && p.CanAccessHeadscaleUser(key.User.ID) {
			out = append(out, key)
		}
	}
	return out, nil
}

// ── Meta and summaries ──────────────────────────────────────────────────────

func opGetMeta(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	result := fiber.Map{
		"panel_version":     version.Version,
		"admin_user":        h.state.AdminUser(),
		"headscale_version": "",
		"hidden_path":       h.cfg.Path,
	}
	hsVersion, err := h.hs.Version(context.Background())
	if err != nil {
		result["headscale_error"] = err.Error()
	} else {
		result["headscale_version"] = hsVersion
	}
	if h.tls != nil && h.tls.Info != nil {
		info, infoErr := h.tls.Info()
		if infoErr != nil {
			result["tls_error"] = infoErr.Error()
		} else {
			result["tls"] = info
		}
	}
	return result, nil
}

func opOverview(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	ctx := context.Background()
	now := time.Now()
	ids := p.HeadscaleUserIDs
	if ids == nil {
		ids = []uint64{}
	}
	out := fiber.Map{
		"panel_version":       version.Version,
		"checked_at":          now.Unix(),
		"zone_scope":          ids,
		"all_headscale_users": p.AllowsAllHeadscaleUsers(),
	}
	if hsVersion, err := h.hs.Version(ctx); err != nil {
		out["headscale_error"] = err.Error()
	} else {
		out["headscale_version"] = hsVersion
	}
	if h.tls != nil && h.tls.Info != nil {
		if info, err := h.tls.Info(); err != nil {
			out["tls_error"] = err.Error()
		} else {
			out["tls"] = info
		}
	}
	if p.Has(auth.PermNodesView) {
		nodes, err := visibleNodes(h, p)
		if err != nil {
			return nil, err
		}
		online, expired, expiring := 0, 0, 0
		soon := now.Add(7 * 24 * time.Hour).Unix()
		for _, node := range nodes {
			if node.Online {
				online++
			}
			expiry := hsc.Epoch(node.Expiry)
			if expiry <= 0 {
				continue
			}
			if expiry <= now.Unix() {
				expired++
			} else if expiry <= soon {
				expiring++
			}
		}
		out["nodes"] = fiber.Map{
			"total": len(nodes), "online": online, "offline": len(nodes) - online,
			"expired": expired, "expiring_within_7d": expiring,
		}
	}
	if p.Has(auth.PermHeadscaleUsersView) {
		users, err := visibleUsers(h, p)
		if err != nil {
			return nil, err
		}
		out["users"] = fiber.Map{"total": len(users)}
	}
	if p.Has(auth.PermKeysView) {
		keys, err := visibleKeys(h, p)
		if err != nil {
			return nil, err
		}
		active, expiredUnused := 0, 0
		for _, key := range keys {
			if key.Used {
				continue
			}
			expiration := hsc.Epoch(key.Expiration)
			if expiration > 0 && expiration <= now.Unix() {
				expiredUnused++
			} else {
				active++
			}
		}
		out["keys"] = fiber.Map{"total": len(keys), "active": active, "expired_unused": expiredUnused}
	}
	if p.Has(auth.PermPolicyView) {
		_, err := h.hs.PolicyGet(ctx)
		available := err == nil || strings.Contains(err.Error(), "acl policy not found")
		section := fiber.Map{"available": available}
		if err != nil && !available {
			section["error"] = err.Error()
		}
		out["policy"] = section
	}
	if p.Has(auth.PermDNSView) {
		status := h.dns.Status()
		section := fiber.Map{"available": status.Available, "records": len(status.Records), "editable": status.Editable}
		if status.Error != "" {
			section["error"] = status.Error
		}
		if status.RecordsError != "" {
			section["records_error"] = status.RecordsError
		}
		out["dns"] = section
	}
	return out, nil
}

func opDiagnose(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	now := time.Now()
	soon := now.Add(7 * 24 * time.Hour).Unix()
	out := fiber.Map{"checked_at": now.Unix()}
	if p.Has(auth.PermNodesView) {
		nodes, err := visibleNodes(h, p)
		if err != nil {
			return nil, err
		}
		expired := []fiber.Map{}
		expiring := []fiber.Map{}
		for _, node := range nodes {
			expiry := hsc.Epoch(node.Expiry)
			if expiry <= 0 {
				continue
			}
			item := fiber.Map{"id": node.ID, "name": node.DisplayName(), "expiry": expiry}
			if node.User != nil {
				item["user"] = node.User.Name
			}
			if expiry <= now.Unix() {
				expired = append(expired, item)
			} else if expiry <= soon {
				item["days_left"] = (expiry - now.Unix() + 86399) / 86400
				expiring = append(expiring, item)
			}
		}
		out["expired_nodes"] = expired
		out["expiring_nodes"] = expiring
		if p.Has(auth.PermHeadscaleUsersView) {
			users, err := visibleUsers(h, p)
			if err != nil {
				return nil, err
			}
			used := make(map[uint64]bool, len(nodes))
			for _, node := range nodes {
				if node.User != nil {
					used[node.User.ID] = true
				}
			}
			without := []string{}
			for _, user := range users {
				if !used[user.ID] {
					without = append(without, user.Name)
				}
			}
			out["users_without_nodes"] = without
		}
	}
	if p.Has(auth.PermKeysView) {
		keys, err := visibleKeys(h, p)
		if err != nil {
			return nil, err
		}
		keySoon := now.Add(24 * time.Hour).Unix()
		expiredKeys := []fiber.Map{}
		expiringKeys := []fiber.Map{}
		for _, key := range keys {
			if key.Used {
				continue
			}
			expiration := hsc.Epoch(key.Expiration)
			if expiration <= 0 {
				continue
			}
			item := fiber.Map{"id": key.ID, "expiration": expiration}
			if key.User != nil {
				item["user"] = key.User.Name
			}
			if expiration <= now.Unix() {
				expiredKeys = append(expiredKeys, item)
			} else if expiration <= keySoon {
				item["hours_left"] = (expiration - now.Unix() + 3599) / 3600
				expiringKeys = append(expiringKeys, item)
			}
		}
		out["expired_unused_keys"] = expiredKeys
		out["expiring_unused_keys"] = expiringKeys
	}
	return out, nil
}

// ── Nodes ───────────────────────────────────────────────────────────────────

func opListNodes(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	nodes, err := visibleNodes(h, p)
	if err != nil {
		return nil, err
	}
	views := make([]nodeView, 0, len(nodes))
	for _, node := range nodes {
		views = append(views, toNodeView(node))
	}
	return fiber.Map{"nodes": views}, nil
}

func opGetNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	nodes, err := visibleNodes(h, p)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		if node.ID == args.ID {
			return fiber.Map{"node": toNodeView(node)}, nil
		}
	}
	return nil, opFail(fiber.StatusNotFound, "node %d not found", args.ID)
}

func opRegisterNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		Key  string `json:"key"`
		User string `json:"user"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	key, err := normalizeRegistrationKey(args.Key)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	user, err := validateUserName(args.User)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if !p.AllowsAllHeadscaleUsers() {
		users, listErr := h.hs.Users(context.Background())
		if listErr != nil {
			return nil, opFail(fiber.StatusBadGateway, "%s", listErr.Error())
		}
		allowed := false
		for _, candidate := range users {
			if candidate.Name == user {
				allowed = p.CanAccessHeadscaleUser(candidate.ID)
				break
			}
		}
		if !allowed {
			return nil, opFail(fiber.StatusForbidden, "this account may only register machines for users in its zones")
		}
	}
	if err := h.hs.RegisterNode(context.Background(), key, user); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opRenameNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	name, err := validateNodeName(args.Name)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if err := h.hs.NodeRename(context.Background(), args.ID, name); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opExpireNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Mode string `json:"mode"`
		At   string `json:"at"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	var err error
	switch args.Mode {
	case "now":
		err = h.hs.NodeExpire(context.Background(), args.ID)
	case "disable":
		err = h.hs.NodeExpiryDisable(context.Background(), args.ID)
	case "at":
		at, parseErr := parseExpiryTime(args.At)
		if parseErr != nil {
			return nil, opFail(fiber.StatusBadRequest, "%s", parseErr.Error())
		}
		err = h.hs.NodeExpireAt(context.Background(), args.ID, at)
	default:
		return nil, opFail(fiber.StatusBadRequest, "mode must be now, at or disable")
	}
	if err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opSetNodeTags(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID   uint64   `json:"id"`
		Tags []string `json:"tags"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	tags, err := validateTags(args.Tags)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if len(tags) == 0 {
		return nil, opFail(fiber.StatusBadRequest, "headscale cannot remove every tag from a node; choose at least one tag")
	}
	if err := h.hs.NodeSetTags(context.Background(), args.ID, tags); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opSetNodeRoutes(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID     uint64   `json:"id"`
		Routes []string `json:"routes"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	routes, err := validateRoutes(args.Routes)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if err := h.hs.NodeApproveRoutes(context.Background(), args.ID, routes); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opDeleteNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	if err := h.hs.NodeDelete(context.Background(), args.ID); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

// ── Users ───────────────────────────────────────────────────────────────────

func opListUsers(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	users, err := visibleUsers(h, p)
	if err != nil {
		return nil, err
	}
	views := make([]userView, 0, len(users))
	for _, user := range users {
		views = append(views, toUserView(user))
	}
	return fiber.Map{"users": views}, nil
}

func userInScope(h *handlers, p auth.Principal, id uint64) (bool, error) {
	if p.AllowsAllHeadscaleUsers() {
		return true, nil
	}
	users, err := h.hs.Users(context.Background())
	if err != nil {
		return false, err
	}
	for _, user := range users {
		if user.ID == id {
			return p.CanAccessHeadscaleUser(id), nil
		}
	}
	// Let headscale name the missing user, as the global endpoints do.
	return true, nil
}

func opCreateUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	name, err := validateUserName(args.Name)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	displayName, err := validateDisplayName(args.DisplayName)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	email, err := validateEmail(args.Email)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if !p.AllowsAllHeadscaleUsers() {
		return nil, opFail(fiber.StatusForbidden, "a zone-scoped token cannot create headscale users")
	}
	if err := h.hs.UserCreate(context.Background(), name, displayName, email); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opRenameUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := userInScope(h, p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage users in its zones")
	}
	name, err := validateUserName(args.Name)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if err := h.hs.UserRename(context.Background(), args.ID, name); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opDeleteUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := userInScope(h, p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage users in its zones")
	}
	if err := h.hs.UserDelete(context.Background(), args.ID); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

// ── Pre-auth keys ───────────────────────────────────────────────────────────

func opListKeys(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	keys, err := visibleKeys(h, p)
	if err != nil {
		return nil, err
	}
	views := make([]keyView, 0, len(keys))
	for _, key := range keys {
		views = append(views, toKeyView(key))
	}
	return fiber.Map{"keys": views}, nil
}

func opCreateKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		UserID     uint64   `json:"user_id"`
		Expiration string   `json:"expiration"`
		Reusable   bool     `json:"reusable"`
		Ephemeral  bool     `json:"ephemeral"`
		Tags       []string `json:"tags"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.UserID == 0 {
		return nil, opFail(fiber.StatusBadRequest, "choose a user for the key")
	}
	if !p.CanAccessHeadscaleUser(args.UserID) {
		return nil, opFail(fiber.StatusForbidden, "this account may only create keys for users in its zones")
	}
	expiration := args.Expiration
	if expiration == "" {
		expiration = "1h"
	}
	expiration, err := validateDuration(expiration)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	tags, err := validateTags(args.Tags)
	if err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	key, err := h.hs.KeyCreate(context.Background(), args.UserID, expiration, args.Reusable, args.Ephemeral, tags)
	if err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"key": key}, nil
}

func opExpireKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.keyInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage keys for users in its zones")
	}
	if err := h.hs.KeyExpire(context.Background(), args.ID); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opDeleteKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := requireID(args.ID); err != nil {
		return nil, err
	}
	allowed, scopeErr := h.keyInScopeFor(p, args.ID)
	if scopeErr != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return nil, opFail(fiber.StatusForbidden, "this account may only manage keys for users in its zones")
	}
	if err := h.hs.KeyDelete(context.Background(), args.ID); err != nil {
		return nil, opFail(fiber.StatusBadGateway, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

// ── Policy and DNS ──────────────────────────────────────────────────────────

func opGetPolicy(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	text, err := h.hs.PolicyGet(context.Background())
	if err != nil {
		if strings.Contains(err.Error(), "acl policy not found") {
			return fiber.Map{"available": true, "text": "{\n}\n"}, nil
		}
		return fiber.Map{"available": false, "text": "", "error": err.Error()}, nil
	}
	return fiber.Map{"available": true, "text": text}, nil
}

func validatePolicyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return opFail(fiber.StatusBadRequest, "the policy cannot be empty")
	}
	if len(text) > 512*1024 {
		return opFail(fiber.StatusBadRequest, "the policy is larger than 512 KiB")
	}
	return nil
}

func opCheckPolicy(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := validatePolicyText(args.Text); err != nil {
		return nil, err
	}
	if err := h.hs.PolicyCheck(context.Background(), args.Text+"\n"); err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return fiber.Map{"ok": true, "valid": true}, nil
}

func opSetPolicy(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := validatePolicyText(args.Text); err != nil {
		return nil, err
	}
	if err := h.hs.PolicySet(context.Background(), args.Text+"\n"); err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return fiber.Map{"ok": true}, nil
}

func opGetDNS(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	return h.dns.Status(), nil
}

func opSetDNSRecords(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	var args struct {
		Records []dnsconf.Record `json:"records"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Records == nil {
		args.Records = []dnsconf.Record{}
	}
	if err := h.dns.SaveRecords(args.Records); err != nil {
		switch {
		case errors.Is(err, dnsconf.ErrNotWritable):
			return nil, opFail(fiber.StatusForbidden, "%s", err.Error())
		default:
			return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
		}
	}
	return fiber.Map{"ok": true}, nil
}
