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

	principalKey = "hp_principal"
	sessionV2    = "v2|"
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

// PrincipalFrom returns the authenticated principal stored by Allowed.
func PrincipalFrom(c fiber.Ctx) (Principal, bool) {
	principal, ok := c.Locals(principalKey).(Principal)
	return principal, ok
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
	if principal, ok := a.sessionPrincipal(c.Cookies(CookieSession)); ok {
		c.Locals(principalKey, principal)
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
		// Token callers prove themselves with the Authorization header and
		// carry no cookie, so CSRF does not apply to them.
		if principal, ok := PrincipalFrom(c); ok && principal.Role == RoleToken {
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

// sessionPrincipal reports whether token was signed by this guard, names a
// current account that is still enabled, and has not expired.
func (a *Auth) sessionPrincipal(token string) (Principal, bool) {
	if token == "" || a.state.SetupPending() {
		return Principal{}, false
	}
	encoded, signature, ok := strings.Cut(token, ".")
	if !ok {
		return Principal{}, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Principal{}, false
	}
	payload := string(payloadBytes)
	if !hmac.Equal([]byte(signature), []byte(a.sign(payload))) {
		return Principal{}, false
	}

	// Managed cookies: v2|base64url(user)|expiry|nonce|version|account-id.
	if strings.HasPrefix(payload, sessionV2) && a.state.accounts != nil {
		parts := strings.Split(payload, "|")
		if len(parts) == 6 {
			username, userErr := base64.RawURLEncoding.DecodeString(parts[1])
			expires, expiryErr := strconv.ParseInt(parts[2], 10, 64)
			version, versionErr := strconv.ParseUint(parts[4], 10, 64)
			if userErr == nil && expiryErr == nil && versionErr == nil {
				if !a.now().Before(time.Unix(expires, 0)) {
					return Principal{}, false
				}
				account, ok := a.state.accounts.ByID(parts[5])
				if !ok || account.Username != string(username) || account.Disabled || account.SessionVersion != version {
					return Principal{}, false
				}
				return account.Principal(), true
			}
		}
	}

	// Built-in administrator: user|expiry|nonce (older 2-field cookies too).
	parts := strings.Split(payload, "|")
	if len(parts) < 2 || len(parts) > 3 {
		return Principal{}, false
	}
	user, deadline := parts[0], parts[1]
	if user != a.state.AdminUser() {
		return Principal{}, false
	}
	expires, err := strconv.ParseInt(deadline, 10, 64)
	if err != nil {
		return Principal{}, false
	}
	if !a.now().Before(time.Unix(expires, 0)) {
		return Principal{}, false
	}
	return BuiltinPrincipal(user), true
}

func (a *Auth) issueFor(principal Principal) string {
	expiry := strconv.FormatInt(a.now().Add(SessionTTL).Unix(), 10)
	nonce := newToken()
	payload := principal.Username + "|" + expiry + "|" + nonce
	if !principal.Builtin {
		payload = sessionV2 + base64.RawURLEncoding.EncodeToString([]byte(principal.Username)) +
			"|" + expiry + "|" + nonce +
			"|" + strconv.FormatUint(principal.SessionVersion, 10) +
			"|" + principal.UserID
	}
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + a.sign(payload)
}

func (a *Auth) sign(payload string) string {
	mac := hmac.New(sha256.New, a.state.sessionKey())
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *Auth) setSession(c fiber.Ctx, principal Principal) {
	now := a.now()
	c.Cookie(&fiber.Cookie{
		Name:     CookieSession,
		Value:    a.issueFor(principal),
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
