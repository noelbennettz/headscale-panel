package web

import (
	"context"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

func (h *handlers) policyGet(c fiber.Ctx) error {
	text, err := h.hs.PolicyGet(context.Background())
	if err != nil {
		// In database policy mode a fresh server has no policy row yet; that
		// is an empty policy the page can edit, not a read failure.
		if strings.Contains(err.Error(), "acl policy not found") {
			return c.JSON(fiber.Map{"available": true, "text": "{\n}\n"})
		}
		return c.JSON(fiber.Map{"available": false, "text": "", "error": err.Error()})
	}
	return c.JSON(fiber.Map{"available": true, "text": text})
}

func (h *handlers) policySet(c fiber.Ctx) error {
	var body struct {
		Text string `json:"text"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if strings.TrimSpace(body.Text) == "" {
		return fail(c, fiber.StatusBadRequest, "the policy cannot be empty")
	}
	if len(body.Text) > 512*1024 {
		return fail(c, fiber.StatusBadRequest, "the policy is larger than 512 KiB")
	}
	if err := h.hs.PolicySet(context.Background(), body.Text+"\n"); err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) changePassword(c fiber.Ctx) error {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if err := h.state.ChangePassword(body.Current, body.New); err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	// The session key derives from the hash, so the old cookie is already
	// invalid; clear it so the browser does not keep sending it.
	h.clearSession(c)
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) changeUsername(c fiber.Ctx) error {
	var body struct {
		CurrentPassword string `json:"current_password"`
		Name            string `json:"name"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if !h.state.VerifyPassword(body.CurrentPassword) {
		return fail(c, fiber.StatusBadRequest, "the current password is incorrect")
	}
	name, err := validateUserName(body.Name)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.state.SetUser(name); err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	h.clearSession(c)
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) tlsReload(c fiber.Ctx) error {
	if h.tls == nil || h.tls.Reload == nil {
		return fail(c, fiber.StatusServiceUnavailable, "certificate reload is not available")
	}
	if err := h.tls.Reload(); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) clearSession(c fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name:     auth.CookieSession,
		Value:    "",
		Path:     h.cfg.Path,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HTTPOnly: true,
		Secure:   true,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}
