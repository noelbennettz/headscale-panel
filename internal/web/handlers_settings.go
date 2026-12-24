package web

import (
	"log"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

func (h *handlers) policyGet(c fiber.Ctx) error {
	return h.respondOp(c, "get_policy", nil)
}

func (h *handlers) policyCheck(c fiber.Ctx) error {
	var body struct {
		Text string `json:"text"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	return h.respondOp(c, "check_policy", body)
}

func (h *handlers) policySet(c fiber.Ctx) error {
	var body struct {
		Text string `json:"text"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	return h.respondOp(c, "set_policy", body)
}

func (h *handlers) overview(c fiber.Ctx) error {
	return h.respondOp(c, "overview", nil)
}

func (h *handlers) diagnose(c fiber.Ctx) error {
	return h.respondOp(c, "diagnose", nil)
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
		log.Printf("TLS certificate reload: %v", err)
		return fail(c, fiber.StatusBadGateway, "could not reload the TLS certificate")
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
