// Package auth guards the panel: the built-in admin credential, managed panel
// accounts with roles and zones, a first-run setup token, signed session
// cookies and a double-submit CSRF token.
//
// The panel serves TLS itself, so every cookie is Secure without a mode to
// configure. The admin password is stored as an argon2id hash in the state
// directory; the session key is derived from that hash, so changing the
// password ends every existing session.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	hashFileName      = "admin.hash"
	userFileName      = "admin.user"
	DefaultAdminUser  = "admin"
	MaxUserName       = 64
	MinPasswordLength = 12
	SetupTokenTTL     = time.Hour
)

// State is the on-disk credential: admin.hash, admin.user and the pending
// first-run token, which lives only in memory and dies with the process.
type State struct {
	dir string

	mu              sync.Mutex
	hash            string
	sessionKeyValue []byte
	user            string
	accounts        *AccountStore
	tokens          *TokenStore
	setupToken      string
	setupExpires    time.Time
	now             func() time.Time
}

// OpenState creates the state directory if needed and loads what is stored.
func OpenState(dir string) (*State, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create state directory %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("protect state directory %s: %w", dir, err)
	}
	s := &State{dir: dir, user: DefaultAdminUser, now: time.Now}
	accounts, err := OpenAccountStore(filepath.Join(dir, accountsFileName))
	if err != nil {
		return nil, err
	}
	s.accounts = accounts
	tokens, err := OpenTokenStore(filepath.Join(dir, tokensFileName))
	if err != nil {
		return nil, err
	}
	s.tokens = tokens

	if raw, err := os.ReadFile(filepath.Join(dir, hashFileName)); err == nil {
		s.hash = strings.TrimSpace(string(raw))
		if _, err := parseHash(s.hash); err != nil {
			return nil, fmt.Errorf("%s: %w", hashFileName, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", hashFileName, err)
	}

	if raw, err := os.ReadFile(filepath.Join(dir, userFileName)); err == nil {
		name := strings.TrimSpace(string(raw))
		if err := ValidateUserName(name); err != nil {
			return nil, fmt.Errorf("%s: %w", userFileName, err)
		}
		s.user = name
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", userFileName, err)
	}
	s.sessionKeyValue = deriveSessionKey(s.hash)

	if s.hash == "" {
		token, err := randomToken(32)
		if err != nil {
			return nil, err
		}
		s.setupToken = token
		s.setupExpires = s.now().Add(SetupTokenTTL)
	}
	return s, nil
}

// ValidateUserName checks the admin name, which is used in a form and in the
// session payload.
func ValidateUserName(name string) error {
	switch {
	case name == "":
		return errors.New("the login name cannot be empty")
	case len(name) > MaxUserName:
		return fmt.Errorf("the login name is %d bytes, want at most %d", len(name), MaxUserName)
	case strings.ContainsAny(name, ":| \t\r\n"):
		return errors.New("the login name cannot contain a colon, pipe or whitespace")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return errors.New("the login name cannot contain control characters")
		}
	}
	return nil
}

// SetupPending reports whether no password has been chosen yet.
func (s *State) SetupPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hash == ""
}

// SetupLinkToken returns the token printed at startup.
func (s *State) SetupLinkToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setupToken
}

// SetupVerify checks a token from the first-run page.
func (s *State) SetupVerify(token string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setupToken == "" || s.now().After(s.setupExpires) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.setupToken)) == 1
}

// CompleteSetup stores the chosen login name and password and closes the
// first-run window.
func (s *State) CompleteSetup(name, password string) error {
	if name != "" {
		if err := s.SetUser(name); err != nil {
			return err
		}
	}
	if err := s.SetPassword(password); err != nil {
		return err
	}
	s.mu.Lock()
	s.setupToken = ""
	s.mu.Unlock()
	return nil
}

// AdminUser returns the login name in force.
func (s *State) AdminUser() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.user
}

// Accounts returns the store of additional panel accounts.
func (s *State) Accounts() *AccountStore {
	return s.accounts
}

// Tokens returns the store of AI access tokens.
func (s *State) Tokens() *TokenStore {
	return s.tokens
}

// SetUser stores the built-in administrator's login name. A managed account
// cannot share it, ignoring case, because login resolves names uniquely.
func (s *State) SetUser(name string) error {
	if err := ValidateUserName(name); err != nil {
		return err
	}
	if s.accounts != nil && s.accounts.UsernameTaken(name, "") {
		return fmt.Errorf("the login name %q is already used by a panel user", name)
	}
	if err := writeFileAtomic(filepath.Join(s.dir, userFileName), []byte(name+"\n"), 0o600); err != nil {
		log.Printf("write %s: %v", userFileName, err)
		return errors.New("the login name could not be saved")
	}
	s.mu.Lock()
	s.user = name
	s.mu.Unlock()
	return nil
}

// VerifyPassword checks a login attempt against the stored hash.
func (s *State) VerifyPassword(password string) bool {
	s.mu.Lock()
	hash := s.hash
	s.mu.Unlock()
	if hash == "" {
		return false
	}
	return verifyHash(hash, password)
}

// SetPassword hashes and stores a new password.
func (s *State) SetPassword(password string) error {
	if len(password) < MinPasswordLength {
		return fmt.Errorf("the password must be at least %d characters", MinPasswordLength)
	}
	if len(password) > MaxPasswordLength {
		return fmt.Errorf("the password is longer than %d bytes", MaxPasswordLength)
	}
	encoded, err := HashPassword(password)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(s.dir, hashFileName), []byte(encoded+"\n"), 0o600); err != nil {
		log.Printf("write %s: %v", hashFileName, err)
		return errors.New("the password could not be saved")
	}
	s.mu.Lock()
	s.hash = encoded
	s.sessionKeyValue = deriveSessionKey(encoded)
	s.mu.Unlock()
	return nil
}

// ChangePassword checks the current password before replacing it.
func (s *State) ChangePassword(current, next string) error {
	if !s.VerifyPassword(current) {
		return errors.New("the current password is incorrect")
	}
	if next == current {
		return errors.New("the new password must differ from the current one")
	}
	return s.SetPassword(next)
}

// sessionKey is derived from the stored hash: a password change rotates it and
// invalidates every cookie signed under the old password. It is cached on load
// and rotation so verifying a request costs no extra hash.
func (s *State) sessionKey() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionKeyValue
}

func deriveSessionKey(hash string) []byte {
	sum := sha256.Sum256([]byte("headscale-panel session key v1\x00" + hash))
	return sum[:]
}
