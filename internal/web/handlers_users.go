package web

import (
	"context"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

func (h *handlers) users(c fiber.Ctx) error {
	return h.respondOp(c, "list_users", nil)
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
	return h.respondOp(c, "create_user", body)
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
	return h.respondOp(c, "rename_user", fiber.Map{"id": id, "name": body.Name})
}

func (h *handlers) userDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return h.respondOp(c, "delete_user", fiber.Map{"id": id})
}

func (h *handlers) keys(c fiber.Ctx) error {
	return h.respondOp(c, "list_keys", nil)
}

// keyInScopeFor reports whether pre-auth key id belongs to a headscale user
// in the principal's zones. Unrestricted principals skip the extra list call.
func (h *handlers) keyInScopeFor(principal auth.Principal, id uint64) (bool, error) {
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
	return h.respondOp(c, "create_key", body)
}

func (h *handlers) keyExpire(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return h.respondOp(c, "expire_key", fiber.Map{"id": id})
}

func (h *handlers) keyDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return h.respondOp(c, "delete_key", fiber.Map{"id": id})
}
