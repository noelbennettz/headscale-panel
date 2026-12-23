package web

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/dnsconf"
	"headscale-panel/internal/hsc"
)

type handlers struct {
	cfg   config.Config
	state *auth.State
	hs    *hsc.Client
	dns   *dnsconf.Manager
	tls   *TLSControl

	auditMu sync.Mutex
}

func principalOf(c fiber.Ctx) auth.Principal {
	principal, _ := auth.PrincipalFrom(c)
	return principal
}

// callOp runs one registry operation for the request principal. REST
// handlers and /api/call both go through here, so validation, zone scope,
// permission checks and token auditing live in one place.
func (h *handlers) callOp(c fiber.Ctx, name string, args any) (any, error) {
	operation, ok := operationByName(name)
	if !ok {
		return nil, &opError{status: fiber.StatusInternalServerError, message: "unknown operation " + name}
	}
	var raw json.RawMessage
	if args != nil {
		encoded, err := json.Marshal(args)
		if err != nil {
			return nil, &opError{status: fiber.StatusBadRequest, message: "invalid arguments"}
		}
		raw = encoded
	}
	return h.invokeOperation(principalOf(c), operation, raw)
}

func (h *handlers) respondOp(c fiber.Ctx, name string, args any) error {
	result, err := h.callOp(c, name, args)
	if err != nil {
		status, message := opErrorStatus(err)
		return fail(c, status, message)
	}
	return c.JSON(result)
}

func (h *handlers) meta(c fiber.Ctx) error {
	return h.respondOp(c, "get_meta", nil)
}

func (h *handlers) nodes(c fiber.Ctx) error {
	return h.respondOp(c, "list_nodes", nil)
}

func (h *handlers) node(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return h.respondOp(c, "get_node", fiber.Map{"id": id})
}

// nodeInScopeFor reports whether id is inside the principal's zones.
// Unrestricted principals pay no extra headscale call.
func (h *handlers) nodeInScopeFor(principal auth.Principal, id uint64) (bool, error) {
	if principal.AllowsAllHeadscaleUsers() {
		return true, nil
	}
	nodes, err := h.hs.Nodes(context.Background())
	if err != nil {
		return false, err
	}
	for _, node := range nodes {
		if node.ID == id {
			return node.User != nil && principal.CanAccessHeadscaleUser(node.User.ID), nil
		}
	}
	return false, nil
}

func (h *handlers) nodeRegister(c fiber.Ctx) error {
	var body struct {
		Key  string `json:"key"`
		User string `json:"user"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	return h.respondOp(c, "register_node", body)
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
	return h.respondOp(c, "rename_node", fiber.Map{"id": id, "name": body.Name})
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
	return h.respondOp(c, "expire_node", fiber.Map{"id": id, "mode": body.Mode, "at": body.At})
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
	return h.respondOp(c, "set_node_tags", fiber.Map{"id": id, "tags": body.Tags})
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
	return h.respondOp(c, "set_node_routes", fiber.Map{"id": id, "routes": body.Routes})
}

func (h *handlers) nodeDelete(c fiber.Ctx) error {
	id, err := idParam(c)
	if err != nil {
		return fail(c, fiber.StatusBadRequest, err.Error())
	}
	return h.respondOp(c, "delete_node", fiber.Map{"id": id})
}
