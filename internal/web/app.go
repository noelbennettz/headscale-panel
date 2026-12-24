// Package web is the HTTP surface of the panel: the hidden-prefix guard, the
// JSON API over the headscale CLI, and the embedded single-page panel.
package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"log"
	"strings"
	"sync"
	"time"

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
	baseSlash := cfg.Path + "/"
	apiPrefix := baseSlash + "api/"
	mcpPath := cfg.Path + "/mcp"
	securityHeaders := [][2]string{
		{
			fiber.HeaderContentSecurityPolicy,
			"default-src 'none'; script-src 'self' 'nonce-" + nonce + "'; style-src 'self' 'nonce-" + nonce + "'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
		},
		{fiber.HeaderXContentTypeOptions, "nosniff"},
		{fiber.HeaderReferrerPolicy, "no-referrer"},
		{fiber.HeaderXFrameOptions, "DENY"},
		{fiber.HeaderPermissionsPolicy, "camera=(), microphone=(), geolocation=()"},
		{fiber.HeaderStrictTransportSecurity, "max-age=31536000"},
	}
	app := fiber.New(fiber.Config{
		ServerHeader: "",
		BodyLimit:    1 << 20,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			code, message := fiber.StatusInternalServerError, "internal server error"
			if e, ok := err.(*fiber.Error); ok {
				code, message = e.Code, e.Message
			} else {
				log.Printf("unhandled request error: %v", err)
			}
			if strings.HasPrefix(c.Path(), apiPrefix) || c.Path() == mcpPath {
				return c.Status(code).JSON(fiber.Map{"error": message})
			}
			return c.Status(code).SendString(message)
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
		if path != cfg.Path && !strings.HasPrefix(path, baseSlash) {
			if cfg.UnknownPath == config.UnknownPath444 {
				return c.Drop()
			}
			c.Status(fiber.StatusNotFound)
			return c.Send(nil)
		}
		for _, header := range securityHeaders {
			c.Set(header[0], header[1])
		}
		isAPI := strings.HasPrefix(path, apiPrefix) || path == mcpPath
		if isAPI {
			c.Set(fiber.HeaderCacheControl, "no-store")
			c.Set(fiber.HeaderVary, fiber.HeaderAcceptEncoding)
		}
		if err := c.Next(); err != nil {
			return err
		}
		if isAPI && c.GetRespHeader(fiber.HeaderContentEncoding) == "" && acceptsGzip(c.Get(fiber.HeaderAcceptEncoding)) {
			if body, ok := gzipAPIResponse(c.Response().Body()); ok {
				c.Set(fiber.HeaderContentEncoding, "gzip")
				c.Response().SetBody(body)
			}
		}
		return nil
	})

	// Public pages: login, logout and the first-run setup page.
	app.Get(cfg.Path+"/login", guard.ShowLogin)
	app.Post(cfg.Path+"/login", guard.SubmitLogin)
	app.Get(cfg.Path+"/logout", guard.Logout)
	app.Get(cfg.Path+"/setup", guard.ShowSetup)
	app.Post(cfg.Path+"/setup", guard.SubmitSetup)

	// Everything else under the prefix needs a credential: a session cookie
	// (with CSRF for writes) or a Bearer token. Token requests skip CSRF.
	api := app.Group(cfg.Path+"/api", guard.APIAuth(), guard.CSRF(), h.authorize)
	api.Get("/meta", h.meta)
	api.Get("/me", h.me)
	api.Post("/me/password", h.changeOwnPassword)
	api.Get("/accounts", h.accounts)
	api.Post("/accounts", h.accountCreate)
	api.Put("/accounts/:id", h.accountUpdate)
	api.Delete("/accounts/:id", h.accountDelete)
	api.Get("/nodes", h.nodes)
	api.Post("/nodes/register", h.nodeRegister)
	api.Get("/nodes/:id", h.node)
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
	api.Post("/policy/check", h.policyCheck)
	api.Put("/policy", h.policySet)
	api.Get("/dns", h.dnsStatus)
	api.Put("/dns/records", h.dnsSaveRecords)
	api.Get("/overview", h.overview)
	api.Get("/diagnose", h.diagnose)
	api.Get("/tools", h.toolsManifest)
	api.Post("/call", h.callTool)
	api.Get("/tokens", h.tokenList)
	api.Post("/tokens", h.tokenCreate)
	api.Delete("/tokens/:id", h.tokenDelete)
	api.Get("/ai-access", h.aiAccessGet)
	api.Put("/ai-access", h.aiAccessSet)
	api.Get("/audit", h.auditList)
	api.Post("/settings/username", h.changeUsername)
	api.Post("/settings/tls/reload", h.tlsReload)

	// MCP Streamable HTTP, token-only. Tools map onto the same operations the
	// REST routes above use.
	app.Post(mcpPath, guard.Bearer(), h.mcp)
	app.Get(mcpPath, guard.Bearer(), h.mcpGet)

	app.Get(cfg.Path+"/static/:name", guard.Allowed, panel.Static)
	app.Get(cfg.Path, guard.Allowed, panel.Page)
	app.Get(cfg.Path+"/", guard.Allowed, panel.Page)
	app.Get(cfg.Path+"/*", guard.Allowed, panel.Page)

	return app, guard, nil
}

const apiGzipMinSize = 256

var apiGzipWriters = sync.Pool{
	New: func() any {
		writer, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		if err != nil {
			panic(err)
		}
		return writer
	},
}

// gzipAPIResponse compresses a JSON body when gzip actually makes it smaller.
func gzipAPIResponse(body []byte) ([]byte, bool) {
	if len(body) < apiGzipMinSize {
		return nil, false
	}
	var out bytes.Buffer
	out.Grow(len(body) / 2)
	writer := apiGzipWriters.Get().(*gzip.Writer)
	writer.Reset(&out)
	_, err := writer.Write(body)
	if err == nil {
		err = writer.Close()
	}
	apiGzipWriters.Put(writer)
	if err != nil || out.Len() >= len(body) {
		return nil, false
	}
	return out.Bytes(), true
}
