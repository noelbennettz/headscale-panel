package config

import (
	"testing"
	"time"
)

func lookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestFromLookupValid(t *testing.T) {
	cfg, err := FromLookup(lookup(map[string]string{
		"HP_PATH":              "/0123456789abcdef",
		"HP_TLS_CERT":          "/etc/panel/cert.pem",
		"HP_TLS_KEY":           "/etc/panel/key.pem",
		"HP_HEADSCALE_TIMEOUT": "5s",
	}))
	if err != nil {
		t.Fatalf("FromLookup: %v", err)
	}
	if cfg.Listen != ":8443" || cfg.StateDir != DefaultStateDir || cfg.HeadscaleBin != DefaultHeadscale {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.HeadscaleTimeout != 5*time.Second {
		t.Fatalf("timeout = %v, want 5s", cfg.HeadscaleTimeout)
	}
	if cfg.UnknownPath != UnknownPath404 {
		t.Fatalf("unknown path = %q, want default 404", cfg.UnknownPath)
	}
	if cfg.TLSReloadInterval != DefaultTLSReloadInterval {
		t.Fatalf("TLS reload interval = %v, want default %v", cfg.TLSReloadInterval, DefaultTLSReloadInterval)
	}
}

func TestFromLookupTLSReloadInterval(t *testing.T) {
	for raw, want := range map[string]time.Duration{"5s": 5 * time.Second, "0": 0} {
		cfg, err := FromLookup(lookup(map[string]string{
			"HP_PATH":                "/0123456789abcdef",
			"HP_TLS_CERT":            "/c.pem",
			"HP_TLS_KEY":             "/k.pem",
			"HP_TLS_RELOAD_INTERVAL": raw,
		}))
		if err != nil {
			t.Fatalf("HP_TLS_RELOAD_INTERVAL=%q: %v", raw, err)
		}
		if cfg.TLSReloadInterval != want {
			t.Fatalf("HP_TLS_RELOAD_INTERVAL=%q => %v, want %v", raw, cfg.TLSReloadInterval, want)
		}
	}
}

func TestFromLookupUnknownPathDrop(t *testing.T) {
	cfg, err := FromLookup(lookup(map[string]string{
		"HP_PATH":         "/0123456789abcdef",
		"HP_TLS_CERT":     "/c.pem",
		"HP_TLS_KEY":      "/k.pem",
		"HP_UNKNOWN_PATH": "444",
	}))
	if err != nil {
		t.Fatalf("FromLookup: %v", err)
	}
	if cfg.UnknownPath != UnknownPath444 {
		t.Fatalf("unknown path = %q, want 444", cfg.UnknownPath)
	}
}

func TestFromLookupRejectsBadSettings(t *testing.T) {
	base := map[string]string{
		"HP_PATH":     "/0123456789abcdef",
		"HP_TLS_CERT": "/c.pem",
		"HP_TLS_KEY":  "/k.pem",
	}
	cases := map[string]struct {
		key   string
		value string
	}{
		"missing path":    {"HP_PATH", ""},
		"short path":      {"HP_PATH", "/admin"},
		"nested path":     {"HP_PATH", "/abc/0123456789abcdef"},
		"missing cert":    {"HP_TLS_CERT", ""},
		"missing key":     {"HP_TLS_KEY", ""},
		"bad timeout":     {"HP_HEADSCALE_TIMEOUT", "soon"},
		"negative time":   {"HP_HEADSCALE_TIMEOUT", "-1s"},
		"bad reload":      {"HP_TLS_RELOAD_INTERVAL", "soon"},
		"negative reload": {"HP_TLS_RELOAD_INTERVAL", "-1s"},
		"unknown path":    {"HP_UNKNOWN_PATH", "200"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			values := map[string]string{}
			for k, v := range base {
				values[k] = v
			}
			values[tc.key] = tc.value
			if _, err := FromLookup(lookup(values)); err == nil {
				t.Fatalf("expected an error for %s=%q", tc.key, tc.value)
			}
		})
	}
}

func TestValidatePath(t *testing.T) {
	for _, good := range []string{"/0123456789abcdef", "/" + string(make([]byte, 0)) + "abcDEF0123456789_-xyz"} {
		if err := ValidatePath(good); err != nil {
			t.Errorf("ValidatePath(%q) = %v", good, err)
		}
	}
	for _, bad := range []string{"", "admin", "/admin", "/short", "/has space 0123456789", "/a/b/c/d/e/f/g/hijkl"} {
		if err := ValidatePath(bad); err == nil {
			t.Errorf("ValidatePath(%q) unexpectedly passed", bad)
		}
	}
}
