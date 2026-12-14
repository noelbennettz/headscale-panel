package auth

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
)

//go:embed login.html
var loginPage string

var loginTemplate = template.Must(template.New("login").Parse(loginPage))

func (a *Auth) render(c fiber.Ctx, status int, data pageData) error {
	data.Nonce = a.nonce
	var page bytes.Buffer
	if err := loginTemplate.Execute(&page, data); err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(status).Send(page.Bytes())
}

// ShowLogin serves the login form.
func (a *Auth) ShowLogin(c fiber.Ctx) error {
	if a.state.SetupPending() {
		return c.Redirect().To(a.base + "/setup")
	}
	next := a.safeNext(c.Query("next"))
	if a.sessionValid(c.Cookies(CookieSession)) {
		return c.Redirect().To(next)
	}
	text := textFor(c.Get(fiber.HeaderAcceptLanguage))
	if wait := a.retryAfter(c.IP()); wait > 0 {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(wait.Seconds())+1))
		return a.render(c, fiber.StatusTooManyRequests, pageData{
			Base: a.base, Next: next, CSRF: a.csrfToken(c), RateLimited: true, Text: text,
		})
	}
	return a.render(c, fiber.StatusOK, pageData{Base: a.base, Next: next, CSRF: a.csrfToken(c), Text: text})
}

// SubmitLogin checks the form and sets the session cookie.
func (a *Auth) SubmitLogin(c fiber.Ctx) error {
	if a.state.SetupPending() {
		return c.Redirect().To(a.base + "/setup")
	}
	next := a.safeNext(c.FormValue("next"))
	text := textFor(c.Get(fiber.HeaderAcceptLanguage))

	if !a.formTokenValid(c) {
		return c.Redirect().To(a.base + "/login")
	}
	if wait := a.retryAfter(c.IP()); wait > 0 {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(wait.Seconds())+1))
		return a.render(c, fiber.StatusTooManyRequests, pageData{
			Base: a.base, Next: next, CSRF: a.csrfToken(c), RateLimited: true, Text: text,
		})
	}

	username := c.FormValue("username")
	if username != a.state.AdminUser() || !a.state.VerifyPassword(c.FormValue("password")) {
		a.fail(c.IP())
		return a.render(c, fiber.StatusUnauthorized, pageData{
			Base: a.base, Next: next, CSRF: a.csrfToken(c), Failed: true, Text: text,
		})
	}

	a.succeed(c.IP())
	a.rotateCSRF(c)
	a.setSession(c)
	return c.Redirect().To(next)
}

// Logout clears the session cookie.
func (a *Auth) Logout(c fiber.Ctx) error {
	a.clearSession(c)
	return c.Redirect().To(a.base + "/login")
}

// safeNext accepts only a path inside the hidden prefix.
func (a *Auth) safeNext(next string) string {
	prefix := a.base + "/"
	if next == "" || !strings.HasPrefix(next, prefix) || strings.ContainsAny(next, "\\\r\n") {
		return prefix
	}
	if strings.HasPrefix(next, prefix+"login") || strings.HasPrefix(next, prefix+"setup") {
		return prefix
	}
	return next
}

// SetupURL is the one-time link printed at startup.
func (a *Auth) SetupURL(host string) string {
	return "https://" + host + a.base + "/setup?token=" + url.QueryEscape(a.state.SetupLinkToken())
}
