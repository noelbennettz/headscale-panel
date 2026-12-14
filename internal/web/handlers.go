package web

import (
	"context"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/dnsconf"
	"headscale-panel/internal/hsc"
	"headscale-panel/internal/version"
)

type handlers struct {
	cfg   config.Config
	state *auth.State
	hs    *hsc.Client
	dns   *dnsconf.Manager
	tls   *TLSControl
}

func (h *handlers) meta(c fiber.Ctx) error {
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
	return c.JSON(result)
}

func (h *handlers) nodes(c fiber.Ctx) error {
	nodes, err := h.hs.Nodes(context.Background())
	if err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	views := make([]nodeView, 0, len(nodes))
	for _, node := range nodes {
		views = append(views, toNodeView(node))
	}
	return c.JSON(fiber.Map{"nodes": views})
}

func (h *handlers) nodeRegister(c fiber.Ctx) error {
	var body struct {
		Key  string `json:"key"`
		User string `json:"user"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	key, err := normalizeRegistrationKey(body.Key)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	user, err := validateUserName(body.User)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.RegisterNode(context.Background(), key, user); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) nodeRename(c fiber.Ctx) error {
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
	name, err := validateNodeName(body.Name)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.NodeRename(context.Background(), id, name); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) nodeExpire(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	var body struct {
		Mode string `json:"mode"`
		At   string `json:"at"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	switch body.Mode {
	case "now":
		err = h.hs.NodeExpire(context.Background(), id)
	case "disable":
		err = h.hs.NodeExpiryDisable(context.Background(), id)
	case "at":
		at, parseErr := parseExpiryTime(body.At)
		if parseErr != nil {
			return fail(c, fiber.StatusBadRequest, parseErr.Error())
		}
		err = h.hs.NodeExpireAt(context.Background(), id, at)
	default:
		return fail(c, fiber.StatusBadRequest, "mode must be now, at or disable")
	}
	if err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) nodeTags(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	tags, err := validateTags(body.Tags)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if len(tags) == 0 {
		return fail(c, fiber.StatusBadRequest, "headscale cannot remove every tag from a node; choose at least one tag")
	}
	if err := h.hs.NodeSetTags(context.Background(), id, tags); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) nodeRoutes(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	var body struct {
		Routes []string `json:"routes"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	routes, err := validateRoutes(body.Routes)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.NodeApproveRoutes(context.Background(), id, routes); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (h *handlers) nodeDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	if err := h.hs.NodeDelete(context.Background(), id); err != nil {
		return fail(c, fiber.StatusBadGateway, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true})
}
