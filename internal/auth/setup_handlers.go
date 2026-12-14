package auth

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
)

// ShowSetup serves the first-run page when the token verifies.
func (a *Auth) ShowSetup(c fiber.Ctx) error {
	if !a.state.SetupPending() {
		return c.Redirect().To(a.base + "/login")
	}
	text := textFor(c.Get(fiber.HeaderAcceptLanguage))
	token := c.Query("token")
	if !a.state.SetupVerify(token) {
		return a.render(c, fiber.StatusForbidden, pageData{
			Base: a.base, Setup: true, Expired: true, Text: text, PickUser: true,
		})
	}
	return a.render(c, fiber.StatusOK, pageData{
		Base: a.base, Setup: true, PickUser: true, Token: token, CSRF: a.csrfToken(c), Text: text,
	})
}

// SubmitSetup stores the chosen login name and password.
func (a *Auth) SubmitSetup(c fiber.Ctx) error {
	if !a.state.SetupPending() {
		return c.Redirect().To(a.base + "/login")
	}
	text := textFor(c.Get(fiber.HeaderAcceptLanguage))
	if !a.formTokenValid(c) {
		return c.Redirect().To(a.base + "/setup")
	}
	if wait := a.retryAfter(c.IP()); wait > 0 {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(wait.Seconds())+1))
		return a.render(c, fiber.StatusTooManyRequests, pageData{
			Base: a.base, Setup: true, PickUser: true, RateLimited: true, Text: text,
		})
	}

	token := c.FormValue("token")
	if !a.state.SetupVerify(token) {
		a.fail(c.IP())
		return a.render(c, fiber.StatusForbidden, pageData{
			Base: a.base, Setup: true, PickUser: true, Expired: true, Text: text,
		})
	}

	name := strings.TrimSpace(c.FormValue("username"))
	reject := func(problem string) error {
		return a.render(c, fiber.StatusBadRequest, pageData{
			Base: a.base, Setup: true, PickUser: true, Token: token, CSRF: a.csrfToken(c),
			UsernameValue: name, Problem: problem, Text: text,
		})
	}
	if err := ValidateUserName(name); err != nil {
		return reject(text.BadUser)
	}
	password := c.FormValue("password")
	switch {
	case len(password) < MinPasswordLength:
		return reject(text.TooShort)
	case password != c.FormValue("confirm"):
		return reject(text.Mismatch)
	}
	if err := a.state.CompleteSetup(name, password); err != nil {
		return err
	}
	a.succeed(c.IP())
	a.rotateCSRF(c)
	return c.Redirect().To(a.base + "/login")
}
