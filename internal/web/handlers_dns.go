package web

import (
	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/dnsconf"
)

func (h *handlers) dnsStatus(c fiber.Ctx) error {
	return h.respondOp(c, "get_dns", nil)
}

func (h *handlers) dnsSaveRecords(c fiber.Ctx) error {
	var body struct {
		Records []dnsconf.Record `json:"records"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	return h.respondOp(c, "set_dns_records", body)
}
