package hsc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// NodeRename changes a node's given name.
func (c *Client) NodeRename(ctx context.Context, id uint64, name string) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "rename", "-i", arg, name)
	return err
}

// NodeExpire logs a node out immediately.
func (c *Client) NodeExpire(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "expire", "-i", arg)
	return err
}

// NodeExpireAt sets a node's expiry to an RFC3339 timestamp.
func (c *Client) NodeExpireAt(ctx context.Context, id uint64, at time.Time) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "expire", "-i", arg, "-e", at.UTC().Format(time.RFC3339))
	return err
}

// NodeExpiryDisable clears the expiry so the node never expires.
func (c *Client) NodeExpiryDisable(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "expire", "-i", arg, "--disable")
	return err
}

// NodeDelete removes a node. The panel asks for confirmation itself, so the
// CLI never prompts.
func (c *Client) NodeDelete(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "delete", "-i", arg, "--force")
	return err
}

// NodeSetTags replaces a node's tags. Headscale needs at least one tag.
func (c *Client) NodeSetTags(ctx context.Context, id uint64, tags []string) error {
	if len(tags) == 0 {
		return errors.New("headscale cannot remove every tag from a node; pass at least one tag")
	}
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	args := []string{"nodes", "tag", "-i", arg}
	for _, tag := range tags {
		args = append(args, "-t", tag)
	}
	_, err = c.run(ctx, args...)
	return err
}

// NodeApproveRoutes replaces the approved subnet routes of a node. An empty
// list withdraws all of them.
func (c *Client) NodeApproveRoutes(ctx context.Context, id uint64, routes []string) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "nodes", "approve-routes", "-i", arg, "-r", strings.Join(routes, ","))
	return err
}

// RegisterNode registers a pending interactive login request for a user. The
// authID is the key from the tailscale login URL (headscale auth register).
func (c *Client) RegisterNode(ctx context.Context, authID, user string) error {
	_, err := c.run(ctx, "auth", "register", "--user", user, "--auth-id", authID)
	return err
}

// UserCreate creates a headscale user with optional display name and email.
func (c *Client) UserCreate(ctx context.Context, name, displayName, email string) error {
	args := []string{"users", "create", name}
	if displayName != "" {
		args = append(args, "--display-name", displayName)
	}
	if email != "" {
		args = append(args, "--email", email)
	}
	_, err := c.run(ctx, args...)
	return err
}

// UserRename changes a headscale user's name.
func (c *Client) UserRename(ctx context.Context, id uint64, newName string) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "users", "rename", "-i", arg, "--new-name", newName)
	return err
}

// UserDelete destroys a user and its preauth keys.
func (c *Client) UserDelete(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "users", "destroy", "-i", arg, "--force")
	return err
}

// KeyCreate mints a preauth key and returns the full key value, which headscale
// prints only this once.
func (c *Client) KeyCreate(ctx context.Context, userID uint64, expiration string, reusable, ephemeral bool, tags []string) (string, error) {
	arg, err := idArg(userID)
	if err != nil {
		return "", err
	}
	args := []string{"preauthkeys", "create", "-u", arg, "-e", expiration, "-o", "json"}
	if reusable {
		args = append(args, "--reusable")
	}
	if ephemeral {
		args = append(args, "--ephemeral")
	}
	for _, tag := range tags {
		args = append(args, "--tags", tag)
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Key string `json:"key"`
	}
	if json.Unmarshal([]byte(out), &parsed) == nil && parsed.Key != "" {
		return parsed.Key, nil
	}
	line := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	if line == "" {
		return "", errors.New("headscale returned an empty preauth key")
	}
	return line, nil
}

// KeyExpire expires a preauth key immediately.
func (c *Client) KeyExpire(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "preauthkeys", "expire", "-i", arg)
	return err
}

// KeyDelete deletes a preauth key.
func (c *Client) KeyDelete(ctx context.Context, id uint64) error {
	arg, err := idArg(id)
	if err != nil {
		return err
	}
	_, err = c.run(ctx, "preauthkeys", "delete", "-i", arg)
	return err
}
