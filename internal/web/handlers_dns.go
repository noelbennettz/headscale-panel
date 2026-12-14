package web

import (
	"errors"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/dnsconf"
)

func (h *handlers) dnsStatus(c fiber.Ctx) error {
	return c.JSON(h.dns.Status())
}

func (h *handlers) dnsSaveRecords(c fiber.Ctx) error {
	var body struct {
		Records []dnsconf.Record `json:"records"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if body.Records == nil {
		body.Records = []dnsconf.Record{}
	}
	if err := h.dns.SaveRecords(body.Records); err != nil {
		switch {
		case errors.Is(err, dnsconf.ErrNotWritable):
			return fail(c, fiber.StatusForbidden, err.Error())
		case errors.Is(err, dnsconf.ErrNoRecordsPath):
			return fail(c, fiber.StatusBadRequest, err.Error())
		default:
			return fail(c, fiber.StatusBadRequest, err.Error())
		}
	}
	return c.JSON(fiber.Map{"ok": true})
}
