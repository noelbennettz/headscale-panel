package web

import (
	"strings"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

// Route authorization for the JSON API. It is an allow list registered after
// the session guard and CSRF check: a route without an entry is closed to
// every signed-in account until its permission is recorded here. Scope (which
// headscale users an operator may touch) is enforced by the handlers and list
// filters, because it depends on the headscale object each call names.
type accessRule struct {
	method     string
	pattern    string
	permission string
}

var accessRules = []accessRule{
	{method: fiber.MethodGet, pattern: "/api/meta"},
	{method: fiber.MethodGet, pattern: "/api/me"},
	{method: fiber.MethodPost, pattern: "/api/me/password"},
	{method: fiber.MethodGet, pattern: "/api/accounts", permission: auth.PermAccountsManage},
	{method: fiber.MethodPost, pattern: "/api/accounts", permission: auth.PermAccountsManage},
	{method: fiber.MethodPut, pattern: "/api/accounts/:id", permission: auth.PermAccountsManage},
	{method: fiber.MethodDelete, pattern: "/api/accounts/:id", permission: auth.PermAccountsManage},

	{method: fiber.MethodGet, pattern: "/api/nodes", permission: auth.PermNodesView},
	{method: fiber.MethodPost, pattern: "/api/nodes/register", permission: auth.PermNodesManage},
	{method: fiber.MethodPost, pattern: "/api/nodes/:id/rename", permission: auth.PermNodesManage},
	{method: fiber.MethodPost, pattern: "/api/nodes/:id/expire", permission: auth.PermNodesManage},
	{method: fiber.MethodPost, pattern: "/api/nodes/:id/tags", permission: auth.PermNodesManage},
	{method: fiber.MethodPost, pattern: "/api/nodes/:id/routes", permission: auth.PermNodesManage},
	{method: fiber.MethodDelete, pattern: "/api/nodes/:id", permission: auth.PermNodesManage},

	{method: fiber.MethodGet, pattern: "/api/users", permission: auth.PermHeadscaleUsersView},
	{method: fiber.MethodPost, pattern: "/api/users", permission: auth.PermHeadscaleUsersManage},
	{method: fiber.MethodPost, pattern: "/api/users/:id/rename", permission: auth.PermHeadscaleUsersManage},
	{method: fiber.MethodDelete, pattern: "/api/users/:id", permission: auth.PermHeadscaleUsersManage},

	{method: fiber.MethodGet, pattern: "/api/keys", permission: auth.PermKeysView},
	{method: fiber.MethodPost, pattern: "/api/keys", permission: auth.PermKeysManage},
	{method: fiber.MethodPost, pattern: "/api/keys/:id/expire", permission: auth.PermKeysManage},
	{method: fiber.MethodDelete, pattern: "/api/keys/:id", permission: auth.PermKeysManage},

	{method: fiber.MethodGet, pattern: "/api/policy", permission: auth.PermPolicyView},
	{method: fiber.MethodPut, pattern: "/api/policy", permission: auth.PermPolicyManage},
	{method: fiber.MethodGet, pattern: "/api/dns", permission: auth.PermDNSView},
	{method: fiber.MethodPut, pattern: "/api/dns/records", permission: auth.PermDNSManage},

	{method: fiber.MethodPost, pattern: "/api/settings/username", permission: auth.PermSettingsManage},
	{method: fiber.MethodPost, pattern: "/api/settings/tls/reload", permission: auth.PermSettingsManage},
}

// authorize enforces the access table for every authenticated API call.
func (h *handlers) authorize(c fiber.Ctx) error {
	principal, ok := auth.PrincipalFrom(c)
	if !ok {
		return c.Next()
	}
	path := strings.TrimPrefix(c.Path(), h.cfg.Path)
	rule, matched := matchAccessRule(c.Method(), path)
	if !matched {
		return fail(c, fiber.StatusForbidden, "this account may not call "+c.Method()+" "+path)
	}
	if rule.permission != "" && !principal.Has(rule.permission) {
		return fail(c, fiber.StatusForbidden, "this account may not call "+c.Method()+" "+path)
	}
	return c.Next()
}

func matchAccessRule(method, path string) (accessRule, bool) {
	for _, rule := range accessRules {
		if rule.method == method && matchPath(rule.pattern, path) {
			return rule, true
		}
	}
	return accessRule{}, false
}

// matchPath compares a rule pattern and a request path segment by segment;
// ":name" matches exactly one non-empty segment.
func matchPath(pattern, path string) bool {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if strings.HasPrefix(want[i], ":") {
			if got[i] == "" {
				return false
			}
			continue
		}
		if want[i] != got[i] {
			return false
		}
	}
	return true
}
