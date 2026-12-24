package web

import (
	"errors"
	"log"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
)

var (
	tagRE        = regexp.MustCompile(`^tag:[a-z0-9][a-z0-9-]*$`)
	userNameRE   = regexp.MustCompile(`^[A-Za-z0-9._@][A-Za-z0-9._@+-]*$`)
	emailRE      = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)
	durationRE   = regexp.MustCompile(`^[0-9]+(ms|s|m|h|d|w|y)?([0-9]+(ms|s|m|h|d|w|y))*$`)
	renameNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

func fail(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": message})
}

// internalError logs the real failure server-side and returns a generic API
// message, so filesystem paths and command details never reach clients.
func internalError(c fiber.Ctx, context string, err error) error {
	log.Printf("%s: %v", context, err)
	return fail(c, fiber.StatusInternalServerError, "internal server error")
}

func idParam(c fiber.Ctx) (uint64, error) {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("invalid identifier")
	}
	return id, nil
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func validateNodeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("the name cannot be empty")
	case len(name) > 64:
		return "", errors.New("the name must be at most 64 characters")
	case !renameNameRE.MatchString(name):
		return "", errors.New("use letters, digits, dots, underscores or hyphens, starting with a letter or digit")
	}
	return name, nil
}

func validateUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("the user name cannot be empty")
	case len(name) > 64:
		return "", errors.New("the user name must be at most 64 characters")
	case !userNameRE.MatchString(name):
		return "", errors.New("use letters, digits, dots, underscores, @, + or hyphens")
	}
	return name, nil
}

func validateDisplayName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len(value) > 128 || strings.HasPrefix(value, "-") || hasControl(value) {
		return "", errors.New("the display name must be at most 128 characters, start without a hyphen and contain no control characters")
	}
	return value, nil
}

func validateEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len(value) > 254 || !emailRE.MatchString(value) || hasControl(value) {
		return "", errors.New("the email address is not valid")
	}
	return value, nil
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func validateTags(tags []string) ([]string, error) {
	if len(tags) > 32 {
		return nil, errors.New("at most 32 tags")
	}
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if !tagRE.MatchString(tag) {
			return nil, errors.New("tags must look like tag:name using lowercase letters, digits and hyphens")
		}
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out, nil
}

func validateRoutes(routes []string) ([]string, error) {
	if len(routes) > 64 {
		return nil, errors.New("at most 64 routes")
	}
	seen := make(map[string]bool, len(routes))
	out := make([]string, 0, len(routes))
	for _, route := range routes {
		route = strings.TrimSpace(route)
		if _, _, err := net.ParseCIDR(route); err != nil {
			return nil, errors.New("routes must be CIDR ranges, e.g. 192.168.1.0/24")
		}
		if !seen[route] {
			seen[route] = true
			out = append(out, route)
		}
	}
	return out, nil
}

func validateDuration(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 32 || !durationRE.MatchString(value) {
		return "", errors.New("expiration must be a duration such as 30m, 24h or 7d")
	}
	return value, nil
}

// normalizeRegistrationKey accepts the login URL tailscale prints
// (.../register/<id>) or the bare request key.
func normalizeRegistrationKey(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("paste the registration URL or key from tailscale up")
	}
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return "", errors.New("invalid registration URL")
		}
		if strings.HasSuffix(parsed.Path, "/") {
			return "", errors.New("the URL does not contain a registration key")
		}
		path := strings.Trim(parsed.Path, "/")
		if i := strings.LastIndex(path, "/"); i >= 0 {
			path = path[i+1:]
		}
		if path == "" || path == "register" {
			return "", errors.New("the URL does not contain a registration key")
		}
		raw = path
	}
	if len(raw) > 256 || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("invalid registration key")
	}
	return raw, nil
}

func parseExpiryTime(value string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, errors.New("expiry must be an RFC3339 timestamp, e.g. 2026-02-01T00:00:00Z")
	}
	return at, nil
}

// acceptsGzip reports whether an Accept-Encoding header allows gzip. An
// explicit gzip entry wins over the wildcard, and q=0 refuses the coding.
// It scans the header in place to keep the static and page hot paths
// allocation-free.
func acceptsGzip(header string) bool {
	explicit, allowed, wildcard := false, false, false
	for header != "" {
		var part string
		if comma := strings.IndexByte(header, ','); comma >= 0 {
			part, header = header[:comma], header[comma+1:]
		} else {
			part, header = header, ""
		}
		token, params, _ := strings.Cut(part, ";")
		token = strings.TrimSpace(strings.ToLower(token))
		if token == "" {
			continue
		}
		q := 1.0
		for params != "" {
			var param string
			if semi := strings.IndexByte(params, ';'); semi >= 0 {
				param, params = params[:semi], params[semi+1:]
			} else {
				param, params = params, ""
			}
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(key), "q") {
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
					q = parsed
				}
			}
		}
		switch token {
		case "gzip", "x-gzip":
			explicit = true
			allowed = q > 0
		case "*":
			wildcard = q > 0
		}
	}
	if explicit {
		return allowed
	}
	return wildcard
}
