// Package config reads the panel's settings from the environment.
//
// The installer writes one EnvironmentFile; every setting is an HP_* variable
// so the systemd unit and a local test run configure the panel the same way.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultListen            = ":8443"
	DefaultStateDir          = "/var/lib/headscale-panel"
	DefaultHeadscale         = "headscale"
	DefaultTimeout           = 15 * time.Second
	DefaultTLSReloadInterval = 30 * time.Second
	PathPattern              = `^/[A-Za-z0-9_-]{16,128}$`

	// Responses outside the hidden prefix. 444 is nginx's no-response code:
	// close the connection without a status line, headers or body.
	UnknownPath404 = "404"
	UnknownPath444 = "444"
)

// pathRE keeps the hidden prefix to one URL-safe segment that is long enough
// to be unguessable by a scanner. A shorter or nested path is a configuration
// mistake, not something to accept and warn about.
var pathRE = regexp.MustCompile(PathPattern)

// Config is everything the process needs at start.
type Config struct {
	Listen            string
	TLSCertPath       string
	TLSKeyPath        string
	Path              string
	StateDir          string
	HeadscaleBin      string
	HeadscaleConfig   string
	DNSRecordsPath    string
	HeadscaleTimeout  time.Duration
	TLSReloadInterval time.Duration
	UnknownPath       string
}

// FromEnvironment reads the process environment.
func FromEnvironment() (Config, error) {
	return FromLookup(os.LookupEnv)
}

// FromLookup reads the settings through lookup, so tests do not mutate the
// process environment.
func FromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(name, fallback string) string {
		if value, ok := lookup(name); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		return fallback
	}

	cfg := Config{
		Listen:            get("HP_LISTEN", DefaultListen),
		TLSCertPath:       get("HP_TLS_CERT", ""),
		TLSKeyPath:        get("HP_TLS_KEY", ""),
		Path:              get("HP_PATH", ""),
		StateDir:          get("HP_STATE_DIR", DefaultStateDir),
		HeadscaleBin:      get("HP_HEADSCALE_BIN", DefaultHeadscale),
		HeadscaleConfig:   get("HP_HEADSCALE_CONFIG", ""),
		DNSRecordsPath:    get("HP_DNS_RECORDS_PATH", ""),
		HeadscaleTimeout:  DefaultTimeout,
		TLSReloadInterval: DefaultTLSReloadInterval,
		UnknownPath:       get("HP_UNKNOWN_PATH", UnknownPath404),
	}

	if raw := get("HP_HEADSCALE_TIMEOUT", ""); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil || timeout <= 0 {
			return Config{}, fmt.Errorf("HP_HEADSCALE_TIMEOUT: %q is not a positive duration (e.g. 15s)", raw)
		}
		cfg.HeadscaleTimeout = timeout
	}

	if raw := get("HP_TLS_RELOAD_INTERVAL", ""); raw != "" {
		interval, err := time.ParseDuration(raw)
		if err != nil || interval < 0 {
			return Config{}, fmt.Errorf("HP_TLS_RELOAD_INTERVAL: %q is not a non-negative duration (e.g. 30s; 0 disables)", raw)
		}
		cfg.TLSReloadInterval = interval
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the values a wrong start would silently accept.
func (c Config) Validate() error {
	if err := ValidatePath(c.Path); err != nil {
		return err
	}
	if c.TLSCertPath == "" || c.TLSKeyPath == "" {
		return errors.New("TLS is required: set HP_TLS_CERT and HP_TLS_KEY (the panel has no plain-HTTP mode)")
	}
	if c.Listen == "" {
		return errors.New("HP_LISTEN cannot be empty")
	}
	if c.StateDir == "" {
		return errors.New("HP_STATE_DIR cannot be empty")
	}
	if c.HeadscaleBin == "" {
		return errors.New("HP_HEADSCALE_BIN cannot be empty")
	}
	if c.HeadscaleTimeout <= 0 {
		return errors.New("HP_HEADSCALE_TIMEOUT must be positive")
	}
	if c.TLSReloadInterval < 0 {
		return errors.New("HP_TLS_RELOAD_INTERVAL cannot be negative")
	}
	if c.UnknownPath != UnknownPath404 && c.UnknownPath != UnknownPath444 {
		return fmt.Errorf("HP_UNKNOWN_PATH %q must be 404 (empty 404) or 444 (close the connection without a response)", c.UnknownPath)
	}
	return nil
}

// ValidatePath checks the hidden prefix: one segment, URL-safe, 16 to 128
// characters. The installer generates 32 hex characters; a person shortening
// it to /admin is exactly the mistake this check exists to stop.
func ValidatePath(path string) error {
	if path == "" {
		return errors.New("HP_PATH is required: a hidden prefix such as /0123456789abcdef0123456789abcdef")
	}
	if !pathRE.MatchString(path) {
		return fmt.Errorf("HP_PATH %q must be one URL-safe segment of 16-128 letters, digits, '_' or '-' with a leading '/'", path)
	}
	return nil
}
