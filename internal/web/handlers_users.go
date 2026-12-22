package web

import (
	"context"

	"github.com/gofiber/fiber/v3"
)

func (h *handlers) users(c fiber.Ctx) error {
	users, err := h.hs.Users(context.Background())
	if err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	principal := principalOf(c)
	views := make([]userView, 0, len(users))
	for _, user := range users {
		if !principal.AllowsAllHeadscaleUsers() && !principal.CanAccessHeadscaleUser(user.ID) {
			continue
		}
		views = append(views, toUserView(user))
	}
	return c.JSON(fiber.Map{"users": views})
}

func (h *handlers) userCreate(c fiber.Ctx) error {
	var body struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	name, err := validateUserName(body.Name)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	displayName, err := validateDisplayName(body.DisplayName)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	email, err := validateEmail(body.Email)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.UserCreate(context.Background(), name, displayName, email); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) userRename(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	name, err := validateUserName(body.Name)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.UserRename(context.Background(), id, name); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) userDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.UserDelete(context.Background(), id); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) keys(c fiber.Ctx) error {
	keys, err := h.hs.PreAuthKeys(context.Background())
	if err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	principal := principalOf(c)
	views := make([]keyView, 0, len(keys))
	for _, key := range keys {
		if !principal.AllowsAllHeadscaleUsers() && (key.User == nil || !principal.CanAccessHeadscaleUser(key.User.ID)) {
			continue
		}
		views = append(views, toKeyView(key))
	}
	return c.JSON(fiber.Map{"keys": views})
}

// keyInScope reports whether pre-auth key id belongs to a headscale user in
// the principal's zones. Unrestricted accounts skip the extra list call.
func (h *handlers) keyInScope(c fiber.Ctx, id uint64) (bool, error) {
	principal := principalOf(c)
	if principal.AllowsAllHeadscaleUsers() {
		return true, nil
	}
	keys, err := h.hs.PreAuthKeys(context.Background())
	if err != nil {
		return false, err
	}
	for _, key := range keys {
		if key.ID == id {
			return key.User != nil && principal.CanAccessHeadscaleUser(key.User.ID), nil
		}
	}
	return false, nil
}

func (h *handlers) keyCreate(c fiber.Ctx) error {
	var body struct {
		UserID     uint64   `json:"user_id"`
		Expiration string   `json:"expiration"`
		Reusable   bool     `json:"reusable"`
		Ephemeral  bool     `json:"ephemeral"`
		Tags       []string `json:"tags"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if body.UserID == 0 {
		return fail(c, fiber.StatusBadRequest, "choose a user for the key")
	}
	if !principalOf(c).CanAccessHeadscaleUser(body.UserID) {
		return fail(c, fiber.StatusForbidden, "this account may only create keys for users in its zones")
	}
	expiration := body.Expiration
	if expiration == "" {
		expiration = "1h"
	}
	expiration, err := validateDuration(expiration)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	tags, err := validateTags(body.Tags)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	key, err := h.hs.KeyCreate(context.Background(), body.UserID, expiration, body.Reusable, body.Ephemeral, tags)
	if err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"key": key})
}

func (h *handlers) keyExpire(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	allowed, scopeErr := h.keyInScope(c, id)
	if scopeErr != nil {
		return fail(c, fiber.StatusBadGateway, scopeErr.Error())
	}
	if !allowed {
		return fail(c, fiber.StatusForbidden, "this account may only manage keys for users in its zones")
	}
	if err := h.hs.KeyExpire(context.Background(), id); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) keyDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	allowed, scopeErr := h.keyInScope(c, id)
	if scopeErr != nil {
		return fail(c, fiber.StatusBadGateway, scopeErr.Error())
	}
	if !allowed {
		return fail(c, fiber.StatusForbidden, "this account may only manage keys for users in its zones")
	}
	if err := h.hs.KeyDelete(context.Background(), id); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}
