package web

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/dnsconf"
)

// The prepare* helpers parse and validate arguments and enforce zone scope
// exactly as the real operation does. Run and DryRun both start here, so a
// preview cannot succeed on input the real call would reject (or vice versa).

type preparedRegisterNode struct {
	Key  string
	User string
}

func prepareRegisterNode(h *handlers, p auth.Principal, raw json.RawMessage) (preparedRegisterNode, error) {
	var args struct {
		Key  string `json:"key"`
		User string `json:"user"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedRegisterNode{}, err
	}
	key, err := normalizeRegistrationKey(args.Key)
	if err != nil {
		return preparedRegisterNode{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	user, err := validateUserName(args.User)
	if err != nil {
		return preparedRegisterNode{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if !p.AllowsAllHeadscaleUsers() {
		users, listErr := h.hs.Users(context.Background())
		if listErr != nil {
			return preparedRegisterNode{}, opFail(fiber.StatusBadGateway, "%s", listErr.Error())
		}
		allowed := false
		for _, candidate := range users {
			if candidate.Name == user {
				allowed = p.CanAccessHeadscaleUser(candidate.ID)
				break
			}
		}
		if !allowed {
			return preparedRegisterNode{}, opFail(fiber.StatusForbidden, "this account may only register machines for users in its zones")
		}
	}
	return preparedRegisterNode{Key: key, User: user}, nil
}

type preparedRenameNode struct {
	ID   uint64
	Name string
}

func prepareRenameNode(h *handlers, p auth.Principal, raw json.RawMessage) (preparedRenameNode, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedRenameNode{}, err
	}
	if err := requireID(args.ID); err != nil {
		return preparedRenameNode{}, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return preparedRenameNode{}, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return preparedRenameNode{}, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	name, err := validateNodeName(args.Name)
	if err != nil {
		return preparedRenameNode{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return preparedRenameNode{ID: args.ID, Name: name}, nil
}

type preparedExpireNode struct {
	ID   uint64
	Mode string
	At   time.Time
}

func prepareExpireNode(h *handlers, p auth.Principal, raw json.RawMessage) (preparedExpireNode, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Mode string `json:"mode"`
		At   string `json:"at"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedExpireNode{}, err
	}
	if err := requireID(args.ID); err != nil {
		return preparedExpireNode{}, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return preparedExpireNode{}, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return preparedExpireNode{}, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	prepared := preparedExpireNode{ID: args.ID, Mode: args.Mode}
	switch args.Mode {
	case "now", "disable":
	case "at":
		at, parseErr := parseExpiryTime(args.At)
		if parseErr != nil {
			return preparedExpireNode{}, opFail(fiber.StatusBadRequest, "%s", parseErr.Error())
		}
		prepared.At = at
	default:
		return preparedExpireNode{}, opFail(fiber.StatusBadRequest, "mode must be now, at or disable")
	}
	return prepared, nil
}

type preparedNodeTags struct {
	ID   uint64
	Tags []string
}

func prepareNodeTags(h *handlers, p auth.Principal, raw json.RawMessage) (preparedNodeTags, error) {
	var args struct {
		ID   uint64   `json:"id"`
		Tags []string `json:"tags"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedNodeTags{}, err
	}
	if err := requireID(args.ID); err != nil {
		return preparedNodeTags{}, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return preparedNodeTags{}, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return preparedNodeTags{}, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	tags, err := validateTags(args.Tags)
	if err != nil {
		return preparedNodeTags{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if len(tags) == 0 {
		return preparedNodeTags{}, opFail(fiber.StatusBadRequest, "headscale cannot remove every tag from a node; choose at least one tag")
	}
	return preparedNodeTags{ID: args.ID, Tags: tags}, nil
}

type preparedNodeRoutes struct {
	ID     uint64
	Routes []string
}

func prepareNodeRoutes(h *handlers, p auth.Principal, raw json.RawMessage) (preparedNodeRoutes, error) {
	var args struct {
		ID     uint64   `json:"id"`
		Routes []string `json:"routes"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedNodeRoutes{}, err
	}
	if err := requireID(args.ID); err != nil {
		return preparedNodeRoutes{}, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return preparedNodeRoutes{}, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return preparedNodeRoutes{}, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	routes, err := validateRoutes(args.Routes)
	if err != nil {
		return preparedNodeRoutes{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return preparedNodeRoutes{ID: args.ID, Routes: routes}, nil
}

func prepareNodeID(h *handlers, p auth.Principal, raw json.RawMessage) (uint64, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return 0, err
	}
	if err := requireID(args.ID); err != nil {
		return 0, err
	}
	allowed, scopeErr := h.nodeInScopeFor(p, args.ID)
	if scopeErr != nil {
		return 0, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return 0, opFail(fiber.StatusForbidden, "this account may only manage machines in its zones")
	}
	return args.ID, nil
}

type preparedCreateUser struct {
	Name        string
	DisplayName string
	Email       string
}

func prepareCreateUser(h *handlers, p auth.Principal, raw json.RawMessage) (preparedCreateUser, error) {
	var args struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedCreateUser{}, err
	}
	name, err := validateUserName(args.Name)
	if err != nil {
		return preparedCreateUser{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	displayName, err := validateDisplayName(args.DisplayName)
	if err != nil {
		return preparedCreateUser{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	email, err := validateEmail(args.Email)
	if err != nil {
		return preparedCreateUser{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	if !p.AllowsAllHeadscaleUsers() {
		return preparedCreateUser{}, opFail(fiber.StatusForbidden, "a zone-scoped token cannot create headscale users")
	}
	return preparedCreateUser{Name: name, DisplayName: displayName, Email: email}, nil
}

type preparedRenameUser struct {
	ID   uint64
	Name string
}

func prepareRenameUser(h *handlers, p auth.Principal, raw json.RawMessage) (preparedRenameUser, error) {
	var args struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedRenameUser{}, err
	}
	if err := requireID(args.ID); err != nil {
		return preparedRenameUser{}, err
	}
	allowed, scopeErr := userInScope(h, p, args.ID)
	if scopeErr != nil {
		return preparedRenameUser{}, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return preparedRenameUser{}, opFail(fiber.StatusForbidden, "this account may only manage users in its zones")
	}
	name, err := validateUserName(args.Name)
	if err != nil {
		return preparedRenameUser{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return preparedRenameUser{ID: args.ID, Name: name}, nil
}

func prepareUserID(h *handlers, p auth.Principal, raw json.RawMessage) (uint64, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return 0, err
	}
	if err := requireID(args.ID); err != nil {
		return 0, err
	}
	allowed, scopeErr := userInScope(h, p, args.ID)
	if scopeErr != nil {
		return 0, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return 0, opFail(fiber.StatusForbidden, "this account may only manage users in its zones")
	}
	return args.ID, nil
}

type preparedCreateKey struct {
	UserID     uint64
	Expiration string
	Reusable   bool
	Ephemeral  bool
	Tags       []string
}

func prepareCreateKey(h *handlers, p auth.Principal, raw json.RawMessage) (preparedCreateKey, error) {
	var args struct {
		UserID     uint64   `json:"user_id"`
		Expiration string   `json:"expiration"`
		Reusable   bool     `json:"reusable"`
		Ephemeral  bool     `json:"ephemeral"`
		Tags       []string `json:"tags"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return preparedCreateKey{}, err
	}
	if args.UserID == 0 {
		return preparedCreateKey{}, opFail(fiber.StatusBadRequest, "choose a user for the key")
	}
	if !p.CanAccessHeadscaleUser(args.UserID) {
		return preparedCreateKey{}, opFail(fiber.StatusForbidden, "this account may only create keys for users in its zones")
	}
	expiration := args.Expiration
	if expiration == "" {
		expiration = "1h"
	}
	expiration, err := validateDuration(expiration)
	if err != nil {
		return preparedCreateKey{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	tags, err := validateTags(args.Tags)
	if err != nil {
		return preparedCreateKey{}, opFail(fiber.StatusBadRequest, "%s", err.Error())
	}
	return preparedCreateKey{
		UserID:     args.UserID,
		Expiration: expiration,
		Reusable:   args.Reusable,
		Ephemeral:  args.Ephemeral,
		Tags:       tags,
	}, nil
}

func prepareKeyID(h *handlers, p auth.Principal, raw json.RawMessage) (uint64, error) {
	var args struct {
		ID uint64 `json:"id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return 0, err
	}
	if err := requireID(args.ID); err != nil {
		return 0, err
	}
	allowed, scopeErr := h.keyInScopeFor(p, args.ID)
	if scopeErr != nil {
		return 0, opFail(fiber.StatusBadGateway, "%s", scopeErr.Error())
	}
	if !allowed {
		return 0, opFail(fiber.StatusForbidden, "this account may only manage keys for users in its zones")
	}
	return args.ID, nil
}

// preparePolicyText returns the exact text (with trailing newline) that
// check/set would send to headscale.
func preparePolicyText(raw json.RawMessage) (string, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return "", err
	}
	if err := validatePolicyText(args.Text); err != nil {
		return "", err
	}
	return args.Text + "\n", nil
}

func prepareDNSRecords(raw json.RawMessage) ([]dnsconf.Record, error) {
	var args struct {
		Records []dnsconf.Record `json:"records"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Records == nil {
		args.Records = []dnsconf.Record{}
	}
	return args.Records, nil
}
