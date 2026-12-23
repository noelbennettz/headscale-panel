package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/dnsconf"
	"headscale-panel/internal/hsc"
)

// dryRunResult is the shared preview shape: what would happen, against which
// current state, and the validated changes. Nothing in this file calls a
// mutating headscale command or writes a file.
func dryRunResult(tool, effect string, current, changes, impact any) fiber.Map {
	result := fiber.Map{"dry_run": true, "tool": tool, "effect": effect}
	if current != nil {
		result["current"] = current
	}
	if changes != nil {
		result["changes"] = changes
	}
	if impact != nil {
		result["impact"] = impact
	}
	return result
}

func previewNodeState(h *handlers, p auth.Principal, id uint64) (hsc.Node, error) {
	nodes, err := visibleNodes(h, p)
	if err != nil {
		return hsc.Node{}, err
	}
	for _, node := range nodes {
		if node.ID == id {
			return node, nil
		}
	}
	return hsc.Node{}, opFail(fiber.StatusNotFound, "node %d not found", id)
}

func previewUserState(h *handlers, p auth.Principal, id uint64) (hsc.User, error) {
	users, err := visibleUsers(h, p)
	if err != nil {
		return hsc.User{}, err
	}
	for _, user := range users {
		if user.ID == id {
			return user, nil
		}
	}
	return hsc.User{}, opFail(fiber.StatusNotFound, "user %d not found", id)
}

func previewKeyState(h *handlers, p auth.Principal, id uint64) (hsc.PreAuthKey, error) {
	keys, err := visibleKeys(h, p)
	if err != nil {
		return hsc.PreAuthKey{}, err
	}
	for _, key := range keys {
		if key.ID == id {
			return key, nil
		}
	}
	return hsc.PreAuthKey{}, opFail(fiber.StatusNotFound, "key %d not found", id)
}

func dryRunRegisterNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareRegisterNode(h, p, raw)
	if err != nil {
		return nil, err
	}
	return dryRunResult("register_node",
			fmt.Sprintf("would register a pending machine login for user %q", args.User),
			nil,
			fiber.Map{"user": args.User, "key_provided": true},
			fiber.Map{"note": "the registration key is not echoed in a dry run"}),
		nil
}

func dryRunRenameNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareRenameNode(h, p, raw)
	if err != nil {
		return nil, err
	}
	node, err := previewNodeState(h, p, args.ID)
	if err != nil {
		return nil, err
	}
	current := toNodeView(node)
	return dryRunResult("rename_node",
		fmt.Sprintf("would rename node %d from %q to %q", args.ID, node.DisplayName(), args.Name),
		fiber.Map{"id": current.ID, "name": current.Name, "hostname": current.Hostname, "user": current.User},
		fiber.Map{"name": args.Name},
		nil), nil
}

func dryRunExpireNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareExpireNode(h, p, raw)
	if err != nil {
		return nil, err
	}
	node, err := previewNodeState(h, p, args.ID)
	if err != nil {
		return nil, err
	}
	current := fiber.Map{"id": node.ID, "name": node.DisplayName(), "expiry": hsc.Epoch(node.Expiry)}
	changes := fiber.Map{"mode": args.Mode}
	var effect string
	switch args.Mode {
	case "now":
		effect = fmt.Sprintf("would log out node %d (%s) immediately", args.ID, node.DisplayName())
	case "at":
		changes["expiry"] = args.At.Unix()
		changes["expiry_rfc3339"] = args.At.UTC().Format(time.RFC3339)
		effect = fmt.Sprintf("would set node %d (%s) expiry to %s", args.ID, node.DisplayName(), args.At.UTC().Format(time.RFC3339))
	case "disable":
		changes["expiry"] = nil
		effect = fmt.Sprintf("would clear the expiry of node %d (%s) so it never expires", args.ID, node.DisplayName())
	}
	return dryRunResult("expire_node", effect, current, changes, nil), nil
}

func dryRunSetNodeTags(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareNodeTags(h, p, raw)
	if err != nil {
		return nil, err
	}
	node, err := previewNodeState(h, p, args.ID)
	if err != nil {
		return nil, err
	}
	return dryRunResult("set_node_tags",
		fmt.Sprintf("would replace node %d (%s) tags", args.ID, node.DisplayName()),
		fiber.Map{"id": node.ID, "name": node.DisplayName(), "tags": nonNil(node.Tags)},
		fiber.Map{"tags": args.Tags},
		nil), nil
}

func dryRunSetNodeRoutes(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareNodeRoutes(h, p, raw)
	if err != nil {
		return nil, err
	}
	node, err := previewNodeState(h, p, args.ID)
	if err != nil {
		return nil, err
	}
	return dryRunResult("set_node_routes",
		fmt.Sprintf("would replace node %d (%s) approved routes", args.ID, node.DisplayName()),
		fiber.Map{"id": node.ID, "name": node.DisplayName(), "approved_routes": nonNil(node.ApprovedRoutes)},
		fiber.Map{"routes": args.Routes},
		nil), nil
}

func dryRunDeleteNode(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	id, err := prepareNodeID(h, p, raw)
	if err != nil {
		return nil, err
	}
	node, err := previewNodeState(h, p, id)
	if err != nil {
		return nil, err
	}
	return dryRunResult("delete_node",
		fmt.Sprintf("would permanently delete machine %q (node %d)", node.DisplayName(), node.ID),
		toNodeView(node),
		fiber.Map{"deleted": true},
		fiber.Map{"note": "delete cannot be undone; the machine would have to register again"}), nil
}

func dryRunCreateUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareCreateUser(h, p, raw)
	if err != nil {
		return nil, err
	}
	return dryRunResult("create_user",
		fmt.Sprintf("would create Headscale user %q", args.Name),
		nil,
		fiber.Map{"name": args.Name, "display_name": args.DisplayName, "email": args.Email},
		nil), nil
}

func dryRunRenameUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareRenameUser(h, p, raw)
	if err != nil {
		return nil, err
	}
	user, err := previewUserState(h, p, args.ID)
	if err != nil {
		return nil, err
	}
	return dryRunResult("rename_user",
		fmt.Sprintf("would rename user %d from %q to %q", args.ID, user.Name, args.Name),
		toUserView(user),
		fiber.Map{"name": args.Name},
		nil), nil
}

func dryRunDeleteUser(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	id, err := prepareUserID(h, p, raw)
	if err != nil {
		return nil, err
	}
	user, err := previewUserState(h, p, id)
	if err != nil {
		return nil, err
	}
	nodes, err := visibleNodes(h, p)
	if err != nil {
		return nil, err
	}
	keys, err := visibleKeys(h, p)
	if err != nil {
		return nil, err
	}
	ownedNodes, ownedKeys := 0, 0
	for _, node := range nodes {
		if node.User != nil && node.User.ID == id {
			ownedNodes++
		}
	}
	for _, key := range keys {
		if key.User != nil && key.User.ID == id {
			ownedKeys++
		}
	}
	return dryRunResult("delete_user",
		fmt.Sprintf("would permanently delete Headscale user %q and its pre-auth keys", user.Name),
		toUserView(user),
		fiber.Map{"deleted": true},
		fiber.Map{"nodes_owned": ownedNodes, "keys_owned": ownedKeys, "note": "delete cannot be undone"}), nil
}

func dryRunCreateKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	args, err := prepareCreateKey(h, p, raw)
	if err != nil {
		return nil, err
	}
	return dryRunResult("create_key",
		fmt.Sprintf("would create a pre-auth key for user %d (expiration %s, reusable=%t, ephemeral=%t); no key secret is generated in a dry run",
			args.UserID, args.Expiration, args.Reusable, args.Ephemeral),
		nil,
		fiber.Map{
			"user_id":    args.UserID,
			"expiration": args.Expiration,
			"reusable":   args.Reusable,
			"ephemeral":  args.Ephemeral,
			"tags":       args.Tags,
		},
		fiber.Map{"note": "the full key value is only returned when the real call runs"}), nil
}

func dryRunExpireKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	id, err := prepareKeyID(h, p, raw)
	if err != nil {
		return nil, err
	}
	key, err := previewKeyState(h, p, id)
	if err != nil {
		return nil, err
	}
	return dryRunResult("expire_key",
		fmt.Sprintf("would expire pre-auth key %d immediately", key.ID),
		toKeyView(key),
		fiber.Map{"expired": true},
		nil), nil
}

func dryRunDeleteKey(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	id, err := prepareKeyID(h, p, raw)
	if err != nil {
		return nil, err
	}
	key, err := previewKeyState(h, p, id)
	if err != nil {
		return nil, err
	}
	return dryRunResult("delete_key",
		fmt.Sprintf("would delete pre-auth key %d", key.ID),
		toKeyView(key),
		fiber.Map{"deleted": true},
		fiber.Map{"note": "delete cannot be undone"}), nil
}

func dryRunSetPolicy(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	text, err := preparePolicyText(raw)
	if err != nil {
		return nil, err
	}
	if err := h.hs.PolicyCheck(context.Background(), text); err != nil {
		return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	result := dryRunResult("set_policy",
		fmt.Sprintf("the policy is valid and would replace the stored policy (%d bytes)", len(text)),
		nil,
		fiber.Map{"policy_bytes": len(text), "valid": true},
		nil)
	result["valid"] = true
	return result, nil
}

func dryRunSetDNSRecords(h *handlers, p auth.Principal, raw json.RawMessage) (any, error) {
	records, err := prepareDNSRecords(raw)
	if err != nil {
		return nil, err
	}
	clean, err := h.dns.CheckRecords(records)
	if err != nil {
		switch {
		case errors.Is(err, dnsconf.ErrNotWritable):
			return nil, opFail(fiber.StatusForbidden, "%s", err.Error())
		default:
			return nil, opFail(fiber.StatusBadRequest, "%s", err.Error())
		}
	}
	status := h.dns.Status()
	current := fiber.Map{
		"records":            len(status.Records),
		"editable":           status.Editable,
		"extra_records_path": status.ExtraRecordsPath,
	}
	return dryRunResult("set_dns_records",
		fmt.Sprintf("would replace the extra DNS records file with %d records", len(clean)),
		current,
		fiber.Map{"count": len(clean), "records": clean},
		nil), nil
}
