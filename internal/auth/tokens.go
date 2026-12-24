package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
)

const (
	tokensFileName  = "tokens.json"
	tokensFileVer   = 1
	MaxTokens       = 128
	TokenPrefix     = "hsp_"
	tokenIDLength   = 16
	RoleToken       = "token"
	tokenUpdateEach = 60 // seconds between LastUsedAt writes

	// A fixed 64-character hex digest used when the supplied token ID matches
	// nothing, so the hash comparison costs the same for unknown and wrong
	// secrets. It is SHA-256 of the empty string.
	dummyTokenHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// Errors the HTTP layer maps to 400, 404 and 409.
var (
	ErrTokenInvalid  = errors.New("invalid token")
	ErrTokenNotFound = errors.New("token not found")
	ErrTokenConflict = errors.New("token conflict")
)

// Token is one AI credential. Only the SHA-256 of its secret is stored; the
// full value is shown once when the token is created.
type Token struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Hash             string   `json:"hash"`
	Permissions      []string `json:"permissions"`
	HeadscaleUserIDs []uint64 `json:"headscale_user_ids,omitempty"`
	ExpiresAt        int64    `json:"expires_at,omitempty"`
	CreatedAt        int64    `json:"created_at"`
	LastUsedAt       int64    `json:"last_used_at,omitempty"`
}

func (t Token) clone() Token {
	out := t
	out.Permissions = append([]string(nil), t.Permissions...)
	out.HeadscaleUserIDs = append([]uint64(nil), t.HeadscaleUserIDs...)
	return out
}

// Expired reports whether the token is past its expiry at now.
func (t Token) Expired(now time.Time) bool {
	return t.ExpiresAt > 0 && now.Unix() >= t.ExpiresAt
}

type tokenFile struct {
	Version  int     `json:"version"`
	Disabled bool    `json:"disabled,omitempty"`
	Tokens   []Token `json:"tokens"`
}

// TokenStore reads and writes tokens.json. The file is 0600 inside the 0700
// state directory, like the account store.
type TokenStore struct {
	path string
	now  func() time.Time

	mu       sync.Mutex
	tokens   []Token
	disabled bool
}

// OpenTokenStore reads the token file. A missing file means no tokens yet; a
// broken file refuses startup rather than silently dropping configured tokens.
func OpenTokenStore(path string) (*TokenStore, error) {
	s := &TokenStore{path: path, now: time.Now}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	tokens, disabled, err := parseTokens(data, path)
	if err != nil {
		return nil, err
	}
	s.tokens = tokens
	s.disabled = disabled
	return s, nil
}

func parseTokens(data []byte, path string) ([]Token, bool, error) {
	var file tokenFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	if file.Version > tokensFileVer {
		return nil, false, fmt.Errorf("parse %s: file version %d is newer than this build (%d)", path, file.Version, tokensFileVer)
	}
	if len(file.Tokens) > MaxTokens {
		return nil, false, fmt.Errorf("parse %s: %d tokens, want at most %d", path, len(file.Tokens), MaxTokens)
	}
	seen := make(map[string]bool, len(file.Tokens))
	tokens := make([]Token, 0, len(file.Tokens))
	for i := range file.Tokens {
		token := file.Tokens[i]
		if err := validateStoredToken(&token); err != nil {
			return nil, false, fmt.Errorf("parse %s: token %q: %w", path, token.Name, err)
		}
		if seen[token.ID] {
			return nil, false, fmt.Errorf("parse %s: duplicate token id %q", path, token.ID)
		}
		seen[token.ID] = true
		tokens = append(tokens, token)
	}
	return tokens, file.Disabled, nil
}

func validTokenID(id string) bool {
	if len(id) != tokenIDLength {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func validateTokenName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("the token name cannot be empty")
	}
	if len(name) > 64 {
		return "", errors.New("the token name must be at most 64 characters")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("the token name cannot contain control characters")
		}
	}
	return name, nil
}

// KnownPermission reports whether permission is one this build knows.
func KnownPermission(permission string) bool {
	for _, known := range allPermissions {
		if known == permission {
			return true
		}
	}
	return false
}

func cleanTokenPermissions(perms []string) ([]string, error) {
	if len(perms) == 0 {
		return nil, errors.New("choose at least one permission")
	}
	seen := make(map[string]bool, len(perms))
	out := make([]string, 0, len(perms))
	for _, permission := range perms {
		if !KnownPermission(permission) {
			return nil, fmt.Errorf("unknown permission %q", permission)
		}
		if !seen[permission] {
			seen[permission] = true
			out = append(out, permission)
		}
	}
	return out, nil
}

func cleanTokenZones(ids []uint64) ([]uint64, error) {
	seen := make(map[uint64]bool, len(ids))
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, errors.New("zone ids must be positive")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func validateStoredToken(t *Token) error {
	if !validTokenID(t.ID) {
		return errors.New("id is not a 16-character hex string")
	}
	if _, err := validateTokenName(t.Name); err != nil {
		return err
	}
	if raw, err := hex.DecodeString(t.Hash); err != nil || len(raw) != sha256.Size {
		return errors.New("hash is not a SHA-256 hex string")
	}
	if len(t.Permissions) == 0 {
		return errors.New("permissions are empty")
	}
	seen := make(map[string]bool, len(t.Permissions))
	for _, permission := range t.Permissions {
		if !KnownPermission(permission) {
			return fmt.Errorf("unknown permission %q", permission)
		}
		if seen[permission] {
			return fmt.Errorf("permission %q is listed twice", permission)
		}
		seen[permission] = true
	}
	if err := validateScopeIDs(t.HeadscaleUserIDs); err != nil {
		return err
	}
	if t.ExpiresAt < 0 || t.CreatedAt <= 0 || t.LastUsedAt < 0 {
		return errors.New("timestamps are invalid")
	}
	return nil
}

// TokenCreateInput is what creating an AI token needs.
type TokenCreateInput struct {
	Name             string
	Permissions      []string
	HeadscaleUserIDs []uint64
	ExpiresAt        time.Time
}

// Create stores a new token and returns its record and the one-time full
// value. The secret never touches disk; only its SHA-256 is saved.
func (s *TokenStore) Create(in TokenCreateInput) (Token, string, error) {
	name, err := validateTokenName(in.Name)
	if err != nil {
		return Token{}, "", fmt.Errorf("%w: %s", ErrTokenInvalid, err)
	}
	perms, err := cleanTokenPermissions(in.Permissions)
	if err != nil {
		return Token{}, "", fmt.Errorf("%w: %s", ErrTokenInvalid, err)
	}
	zones, err := cleanTokenZones(in.HeadscaleUserIDs)
	if err != nil {
		return Token{}, "", fmt.Errorf("%w: %s", ErrTokenInvalid, err)
	}
	now := s.now()
	var expires int64
	if !in.ExpiresAt.IsZero() {
		if !in.ExpiresAt.After(now) {
			return Token{}, "", fmt.Errorf("%w: the expiry must be in the future", ErrTokenInvalid)
		}
		expires = in.ExpiresAt.Unix()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tokens) >= MaxTokens {
		return Token{}, "", fmt.Errorf("%w: at most %d tokens", ErrTokenConflict, MaxTokens)
	}
	id, err := s.newIDLocked()
	if err != nil {
		return Token{}, "", err
	}
	secret, err := randomToken(32)
	if err != nil {
		return Token{}, "", err
	}
	sum := sha256.Sum256([]byte(secret))
	token := Token{
		ID:               id,
		Name:             name,
		Hash:             hex.EncodeToString(sum[:]),
		Permissions:      perms,
		HeadscaleUserIDs: zones,
		ExpiresAt:        expires,
		CreatedAt:        now.Unix(),
	}
	s.tokens = append(s.tokens, token)
	if err := s.saveLocked(); err != nil {
		s.tokens = s.tokens[:len(s.tokens)-1]
		return Token{}, "", err
	}
	return token.clone(), TokenPrefix + id + "_" + secret, nil
}

func (s *TokenStore) newIDLocked() (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		buf := make([]byte, tokenIDLength/2)
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate token id: %w", err)
		}
		id := hex.EncodeToString(buf)
		free := true
		for i := range s.tokens {
			if s.tokens[i].ID == id {
				free = false
				break
			}
		}
		if free {
			return id, nil
		}
	}
	return "", errors.New("could not allocate a token id")
}

// Enabled reports whether token access is globally allowed.
func (s *TokenStore) Enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.disabled
}

// SetEnabled flips the global AI access switch. When disabled every Bearer
// token is refused; the tokens themselves stay stored and work again once
// access is re-enabled.
func (s *TokenStore) SetEnabled(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled == !enabled {
		return nil
	}
	s.disabled = !enabled
	if err := s.saveLocked(); err != nil {
		s.disabled = enabled
		return err
	}
	return nil
}

// List returns every token, copied, without exposing the hash to callers that
// build a response from it inadvertently (the HTTP layer still strips Hash).
func (s *TokenStore) List() []Token {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Token, len(s.tokens))
	for i := range s.tokens {
		out[i] = s.tokens[i].clone()
	}
	return out
}

// Delete revokes one token.
func (s *TokenStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.tokens {
		if s.tokens[i].ID == id {
			removed := s.tokens[i]
			s.tokens = append(s.tokens[:i], s.tokens[i+1:]...)
			if err := s.saveLocked(); err != nil {
				s.tokens = append(s.tokens, Token{})
				copy(s.tokens[i+1:], s.tokens[i:])
				s.tokens[i] = removed
				return err
			}
			return nil
		}
	}
	return ErrTokenNotFound
}

func splitToken(raw string) (id, secret string, ok bool) {
	if !strings.HasPrefix(raw, TokenPrefix) {
		return "", "", false
	}
	rest := raw[len(TokenPrefix):]
	id, secret, found := strings.Cut(rest, "_")
	if !found || !validTokenID(id) || len(secret) < 20 || len(secret) > 128 {
		return "", "", false
	}
	return id, secret, true
}

// Authenticate resolves a Bearer value to the token's principal. Every stored
// token ID is compared in constant time, then the secret is checked with a
// constant-time comparison against the matching (or dummy) hash, so neither
// lookup nor hash verification ends early on a miss. An expired token is
// refused. A successful use refreshes last_used_at at most once a minute.
func (s *TokenStore) Authenticate(raw string, now time.Time) (Principal, bool) {
	id, secret, ok := splitToken(raw)
	if !ok {
		return Principal{}, false
	}
	sum := sha256.Sum256([]byte(secret))
	wanted := hex.EncodeToString(sum[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled {
		return Principal{}, false
	}
	var found *Token
	for i := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(id), []byte(s.tokens[i].ID)) == 1 {
			found = &s.tokens[i]
		}
	}
	candidate := dummyTokenHash
	if found != nil {
		candidate = found.Hash
	}
	if subtle.ConstantTimeCompare([]byte(wanted), []byte(candidate)) != 1 || found == nil {
		return Principal{}, false
	}
	token := found
	if token.Expired(now) {
		return Principal{}, false
	}
	if now.Unix()-token.LastUsedAt >= tokenUpdateEach {
		previous := token.LastUsedAt
		token.LastUsedAt = now.Unix()
		if err := s.saveLocked(); err != nil {
			token.LastUsedAt = previous
		}
	}
	return Principal{
		Username:         token.Name,
		UserID:           "token:" + token.ID,
		Role:             RoleToken,
		Permissions:      append([]string(nil), token.Permissions...),
		HeadscaleUserIDs: append([]uint64(nil), token.HeadscaleUserIDs...),
	}, true
}

func (s *TokenStore) saveLocked() error {
	data, err := json.MarshalIndent(tokenFile{Version: tokensFileVer, Disabled: s.disabled, Tokens: s.tokens}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeFileAtomic(s.path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", s.path, err)
	}
	return nil
}

// bearerValue extracts the token from "Authorization: Bearer hsp_...".
func bearerValue(header string) (string, bool) {
	const scheme = "Bearer "
	if len(header) <= len(scheme) || !strings.EqualFold(header[:len(scheme)], scheme) {
		return "", false
	}
	token := strings.TrimSpace(header[len(scheme):])
	if token == "" {
		return "", false
	}
	return token, true
}

// bearerCredential validates a Bearer header. status is 0 on success,
// 401 for a missing/malformed/unknown/expired token, and 403 when the global
// AI access switch is off.
func (a *Auth) bearerCredential(c fiber.Ctx) (Principal, int) {
	token, ok := bearerValue(c.Get(fiber.HeaderAuthorization))
	if !ok {
		return Principal{}, fiber.StatusUnauthorized
	}
	store := a.state.Tokens()
	if !store.Enabled() {
		return Principal{}, fiber.StatusForbidden
	}
	principal, ok := store.Authenticate(token, a.now())
	if !ok {
		return Principal{}, fiber.StatusUnauthorized
	}
	return principal, 0
}

func bearerFailure(c fiber.Ctx, status int) error {
	if status == fiber.StatusForbidden {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "AI access is disabled"})
	}
	return unauthorized(c, true)
}

func unauthorized(c fiber.Ctx, bearer bool) error {
	if bearer {
		c.Set(fiber.HeaderWWWAuthenticate, `Bearer realm="headscale-panel"`)
	}
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "authentication required"})
}

// APIAuth guards /api/*: a Bearer token is validated on its own (no cookie,
// no CSRF), otherwise the ordinary session cookie is used. Both put the same
// Principal into the request so authorization and handlers stay shared.
func (a *Auth) APIAuth() fiber.Handler {
	return func(c fiber.Ctx) error {
		if header := c.Get(fiber.HeaderAuthorization); header != "" {
			principal, status := a.bearerCredential(c)
			if status != 0 {
				return bearerFailure(c, status)
			}
			c.Locals(principalKey, principal)
			return c.Next()
		}
		if a.state.SetupPending() {
			return unauthorized(c, false)
		}
		if principal, ok := a.sessionPrincipal(c.Cookies(CookieSession)); ok {
			c.Locals(principalKey, principal)
			return c.Next()
		}
		return unauthorized(c, false)
	}
}

// Bearer guards routes that accept token credentials only, such as /mcp.
func (a *Auth) Bearer() fiber.Handler {
	return func(c fiber.Ctx) error {
		principal, status := a.bearerCredential(c)
		if status != 0 {
			return bearerFailure(c, status)
		}
		c.Locals(principalKey, principal)
		return c.Next()
	}
}
