package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
)

const (
	CookieSession = "hp_session"
	CookieCSRF    = "hp_csrf"
	CSRFHeader    = "X-CSRF-Token"
	csrfField     = "csrf"
	SessionTTL    = 12 * time.Hour
)

// Auth answers "is this request allowed" and owns the login and setup pages.
type Auth struct {
	state      *State
	base       string
	baseSlash  string
	apiPrefix  string
	loginPath  string
	logoutPath string
	setupPath  string
	nonce      string
	now        func() time.Time

	mu       sync.Mutex
	failures map[string]*failureEntry
}

// New returns the guard for the hidden path base.
func New(state *State, base, nonce string) *Auth {
	return &Auth{
		state:      state,
		base:       base,
		baseSlash:  base + "/",
		apiPrefix:  base + "/api/",
		loginPath:  base + "/login",
		logoutPath: base + "/logout",
		setupPath:  base + "/setup",
		nonce:      nonce,
		now:        time.Now,
		failures:   make(map[string]*failureEntry),
	}
}

// Allowed reports whether the request may reach a protected handler.
// Unauthenticated browsers are sent to the login page; API callers get 401.
func (a *Auth) Allowed(c fiber.Ctx) error {
	if a.state.SetupPending() {
		if a.isAPI(c) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "authentication required"})
		}
		if c.Method() == fiber.MethodGet {
			return c.Redirect().To(a.setupPath)
		}
	}
	if a.sessionValid(c.Cookies(CookieSession)) {
		return c.Next()
	}
	if a.isAPI(c) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "authentication required"})
	}
	return c.Redirect().To(a.loginPath + "?next=" + url.QueryEscape(c.Path()))
}

// CSRF guards state-changing requests except the login/logout/setup forms,
// which prove themselves with their own form token.
func (a *Auth) CSRF() fiber.Handler {
	return func(c fiber.Ctx) error {
		switch c.Method() {
		case fiber.MethodGet, fiber.MethodHead, fiber.MethodOptions:
			return c.Next()
		}
		path := c.Path()
		if path == a.loginPath || path == a.logoutPath || path == a.setupPath {
			return c.Next()
		}
		if a.csrfValid(c) {
			return c.Next()
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "missing or invalid CSRF token"})
	}
}

func (a *Auth) sessionValid(token string) bool {
	if token == "" || a.state.SetupPending() {
		return false
	}
	encoded, signature, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	if !hmac.Equal([]byte(signature), []byte(a.sign(string(payload)))) {
		return false
	}
	user, rest, ok := strings.Cut(string(payload), "|")
	if !ok || user != a.state.AdminUser() {
		return false
	}
	deadline, _, _ := strings.Cut(rest, "|")
	expires, err := strconv.ParseInt(deadline, 10, 64)
	if err != nil {
		return false
	}
	return a.now().Before(time.Unix(expires, 0))
}

func (a *Auth) issue() string {
	payload := a.state.AdminUser() + "|" + strconv.FormatInt(a.now().Add(SessionTTL).Unix(), 10) + "|" + newToken()
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + a.sign(payload)
}

func (a *Auth) sign(payload string) string {
	mac := hmac.New(sha256.New, a.state.sessionKey())
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *Auth) setSession(c fiber.Ctx) {
	now := a.now()
	c.Cookie(&fiber.Cookie{
		Name:     CookieSession,
		Value:    a.issue(),
		Path:     a.base,
		Expires:  now.Add(SessionTTL),
		MaxAge:   int(SessionTTL / time.Second),
		HTTPOnly: true,
		Secure:   true,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}

func (a *Auth) clearSession(c fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name:     CookieSession,
		Value:    "",
		Path:     a.base,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HTTPOnly: true,
		Secure:   true,
		SameSite: fiber.CookieSameSiteStrictMode,
	})
}

func (a *Auth) csrfValid(c fiber.Ctx) bool {
	want := c.Cookies(CookieCSRF)
	got := c.Get(CSRFHeader)
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (a *Auth) formTokenValid(c fiber.Ctx) bool {
	want := c.Cookies(CookieCSRF)
	got := c.FormValue(csrfField)
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (a *Auth) csrfToken(c fiber.Ctx) string {
	if token := c.Cookies(CookieCSRF); token != "" {
		return token
	}
	token := newToken()
	a.setCSRFCookie(c, token)
	return token
}

func (a *Auth) rotateCSRF(c fiber.Ctx) {
	a.setCSRFCookie(c, newToken())
}

func (a *Auth) setCSRFCookie(c fiber.Ctx, token string) {
	c.Cookie(&fiber.Cookie{
		Name:     CookieCSRF,
		Value:    token,
		Path:     a.base,
		HTTPOnly: false,
		Secure:   true,
		SameSite: fiber.CookieSameSiteLaxMode,
	})
}

func newToken() string {
	token, err := randomToken(32)
	if err != nil {
		panic(err)
	}
	return token
}

func (a *Auth) isAPI(c fiber.Ctx) bool {
	return strings.HasPrefix(c.Path(), a.apiPrefix)
}
