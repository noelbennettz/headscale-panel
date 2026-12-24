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
		return c.Redirect().To(a.setupPath)
	}
	next := a.safeNext(c.Query("next"))
	if _, ok := a.sessionPrincipal(c.Cookies(CookieSession)); ok {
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
		return c.Redirect().To(a.setupPath)
	}
	next := a.safeNext(c.FormValue("next"))
	text := textFor(c.Get(fiber.HeaderAcceptLanguage))

	if !a.formTokenValid(c) {
		return c.Redirect().To(a.loginPath)
	}
	if wait := a.retryAfter(c.IP()); wait > 0 {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(wait.Seconds())+1))
		return a.render(c, fiber.StatusTooManyRequests, pageData{
			Base: a.base, Next: next, CSRF: a.csrfToken(c), RateLimited: true, Text: text,
		})
	}

	username := c.FormValue("username")
	principal, ok := a.authenticate(username, c.FormValue("password"))
	if !ok {
		a.fail(c.IP())
		return a.render(c, fiber.StatusUnauthorized, pageData{
			Base: a.base, Next: next, CSRF: a.csrfToken(c), Failed: true, Text: text,
		})
	}

	a.succeed(c.IP())
	a.rotateCSRF(c)
	a.setSession(c, principal)
	return c.Redirect().To(next)
}

// authenticate resolves a login against the built-in administrator first and
// then the managed accounts. A disabled account still spends the password
// check before being refused.
func (a *Auth) authenticate(username, password string) (Principal, bool) {
	if len(username) == 0 || len(username) > MaxUserName {
		verifyHash(dummyPasswordHash, password)
		return Principal{}, false
	}
	if username == a.state.AdminUser() {
		if a.state.VerifyPassword(password) {
			return BuiltinPrincipal(username), true
		}
		return Principal{}, false
	}
	store := a.state.Accounts()
	if store == nil {
		verifyHash(dummyPasswordHash, password)
		return Principal{}, false
	}
	account, found := store.Find(username)
	if !found {
		verifyHash(dummyPasswordHash, password)
		return Principal{}, false
	}
	if !account.Verify(password) || account.Disabled {
		return Principal{}, false
	}
	return account.Principal(), true
}

// Logout clears the session cookie.
func (a *Auth) Logout(c fiber.Ctx) error {
	a.clearSession(c)
	return c.Redirect().To(a.loginPath)
}

// safeNext accepts only a path inside the hidden prefix.
func (a *Auth) safeNext(next string) string {
	prefix := a.baseSlash
	if next == "" || !strings.HasPrefix(next, prefix) || strings.ContainsAny(next, "\\\r\n") {
		return prefix
	}
	if strings.HasPrefix(next, a.loginPath) || strings.HasPrefix(next, a.setupPath) {
		return prefix
	}
	return next
}

// SetupURL is the one-time link printed at startup.
func (a *Auth) SetupURL(host string) string {
	return "https://" + host + a.setupPath + "?token=" + url.QueryEscape(a.state.SetupLinkToken())
}
