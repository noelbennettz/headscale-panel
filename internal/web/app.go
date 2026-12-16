// Package web is the HTTP surface of the panel: the hidden-prefix guard, the
// JSON API over the headscale CLI, and the embedded single-page panel.
package web

import (
	"strings"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/config"
	"headscale-panel/internal/dnsconf"
	"headscale-panel/internal/hsc"
)

// New builds the Fiber application. base is the hidden prefix, nonce is the
// per-process CSP nonce for the panel document.
func New(cfg config.Config, state *auth.State, hs *hsc.Client, nonce string, tlsControl *TLSControl) (*fiber.App, *auth.Auth, error) {
	panel, err := NewPanel(cfg.Path, nonce)
	if err != nil {
		return nil, nil, err
	}
	guard := auth.New(state, cfg.Path, nonce)
	app := fiber.New(fiber.Config{
		ServerHeader: "",
		BodyLimit:    1 << 20,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			if e, ok := err.(*fiber.Error); ok {
				code = e.Code
			}
			if strings.HasPrefix(c.Path(), cfg.Path+"/api/") {
				return c.Status(code).JSON(fiber.Map{"error": err.Error()})
			}
			return c.Status(code).SendString(err.Error())
		},
	})

	h := &handlers{
		cfg:   cfg,
		state: state,
		hs:    hs,
		dns:   dnsconf.New(cfg.HeadscaleConfig, cfg.DNSRecordsPath),
		tls:   tlsControl,
	}

	// Nothing outside the hidden prefix exists. This runs before every other
	// middleware and route, including favicon and error paths. With
	// HP_UNKNOWN_PATH=444 the connection is closed without any bytes, so a
	// scanner sees a dead connection instead of an HTTP server answering 404.
	app.Use(func(c fiber.Ctx) error {
		path := c.Path()
		if path != cfg.Path && !strings.HasPrefix(path, cfg.Path+"/") {
			if cfg.UnknownPath == config.UnknownPath444 {
				return c.Drop()
			}
			c.Status(fiber.StatusNotFound)
			return c.Send(nil)
		}
		c.Set(fiber.HeaderContentSecurityPolicy,
			"default-src 'none'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'nonce-"+nonce+"'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Referrer-Policy", "no-referrer")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		c.Set("Strict-Transport-Security", "max-age=31536000")
		if strings.HasPrefix(path, cfg.Path+"/api/") {
			c.Set(fiber.HeaderCacheControl, "no-store")
		}
		return c.Next()
	})

	// Public pages: login, logout and the first-run setup page.
	app.Get(cfg.Path+"/login", guard.ShowLogin)
	app.Post(cfg.Path+"/login", guard.SubmitLogin)
	app.Get(cfg.Path+"/logout", guard.Logout)
	app.Get(cfg.Path+"/setup", guard.ShowSetup)
	app.Post(cfg.Path+"/setup", guard.SubmitSetup)

	// Everything else under the prefix needs a session and, for writes, CSRF.
	api := app.Group(cfg.Path+"/api", guard.Allowed, guard.CSRF())
	api.Get("/meta", h.meta)
	api.Get("/nodes", h.nodes)
	api.Post("/nodes/register", h.nodeRegister)
	api.Post("/nodes/:id/rename", h.nodeRename)
	api.Post("/nodes/:id/expire", h.nodeExpire)
	api.Post("/nodes/:id/tags", h.nodeTags)
	api.Post("/nodes/:id/routes", h.nodeRoutes)
	api.Delete("/nodes/:id", h.nodeDelete)
	api.Get("/users", h.users)
	api.Post("/users", h.userCreate)
	api.Post("/users/:id/rename", h.userRename)
	api.Delete("/users/:id", h.userDelete)
	api.Get("/keys", h.keys)
	api.Post("/keys", h.keyCreate)
	api.Post("/keys/:id/expire", h.keyExpire)
	api.Delete("/keys/:id", h.keyDelete)
	api.Get("/policy", h.policyGet)
	api.Put("/policy", h.policySet)
	api.Get("/dns", h.dnsStatus)
	api.Put("/dns/records", h.dnsSaveRecords)
	api.Post("/settings/password", h.changePassword)
	api.Post("/settings/username", h.changeUsername)
	api.Post("/settings/tls/reload", h.tlsReload)

	app.Get(cfg.Path+"/static/:name", guard.Allowed, panel.Static)
	app.Get(cfg.Path, guard.Allowed, panel.Page)
	app.Get(cfg.Path+"/", guard.Allowed, panel.Page)
	app.Get(cfg.Path+"/*", guard.Allowed, panel.Page)

	return app, guard, nil
}
