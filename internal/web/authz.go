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
	{method: fiber.MethodGet, pattern: "/api/nodes/:id", permission: auth.PermNodesView},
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
	{method: fiber.MethodPost, pattern: "/api/policy/check", permission: auth.PermPolicyView},
	{method: fiber.MethodPut, pattern: "/api/policy", permission: auth.PermPolicyManage},
	{method: fiber.MethodGet, pattern: "/api/dns", permission: auth.PermDNSView},
	{method: fiber.MethodPut, pattern: "/api/dns/records", permission: auth.PermDNSManage},

	{method: fiber.MethodGet, pattern: "/api/overview"},
	{method: fiber.MethodGet, pattern: "/api/diagnose"},
	{method: fiber.MethodGet, pattern: "/api/tools"},
	{method: fiber.MethodPost, pattern: "/api/call"},
	{method: fiber.MethodGet, pattern: "/api/tokens", permission: auth.PermAccountsManage},
	{method: fiber.MethodPost, pattern: "/api/tokens", permission: auth.PermAccountsManage},
	{method: fiber.MethodDelete, pattern: "/api/tokens/:id", permission: auth.PermAccountsManage},
	{method: fiber.MethodGet, pattern: "/api/ai-access", permission: auth.PermAccountsManage},
	{method: fiber.MethodPut, pattern: "/api/ai-access", permission: auth.PermAccountsManage},
	{method: fiber.MethodGet, pattern: "/api/audit", permission: auth.PermAccountsManage},

	{method: fiber.MethodPost, pattern: "/api/settings/username", permission: auth.PermSettingsManage},
	{method: fiber.MethodPost, pattern: "/api/settings/tls/reload", permission: auth.PermSettingsManage},
}

// compiledRule is accessRule with its pattern split at startup, so matching a
// request allocates nothing on the hot path.
type compiledRule struct {
	method     string
	segments   []string
	permission string
}

var compiledRules = compileRules(accessRules)

func compileRules(rules []accessRule) []compiledRule {
	out := make([]compiledRule, len(rules))
	for i, rule := range rules {
		out[i] = compiledRule{
			method:     rule.method,
			segments:   strings.Split(strings.Trim(rule.pattern, "/"), "/"),
			permission: rule.permission,
		}
	}
	return out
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

func matchAccessRule(method, path string) (compiledRule, bool) {
	path = strings.Trim(path, "/")
	for i := range compiledRules {
		rule := &compiledRules[i]
		if rule.method == method && matchSegments(rule.segments, path) {
			return *rule, true
		}
	}
	return compiledRule{}, false
}

// matchSegments compares a rule's pattern segments and a trimmed request path
// segment by segment; ":name" matches exactly one non-empty segment.
func matchSegments(want []string, path string) bool {
	for i, segment := range want {
		var got string
		if i < len(want)-1 {
			slash := strings.IndexByte(path, '/')
			if slash < 0 {
				return false
			}
			got, path = path[:slash], path[slash+1:]
		} else {
			if strings.IndexByte(path, '/') >= 0 {
				return false
			}
			got = path
		}
		if strings.HasPrefix(segment, ":") {
			if got == "" {
				return false
			}
			continue
		}
		if segment != got {
			return false
		}
	}
	return true
}
