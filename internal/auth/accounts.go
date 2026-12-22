package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	accountsFileName  = "accounts.json"
	accountsFileVer   = 1
	MaxAccounts       = 256
	MaxPasswordLength = 1024
)

// Roles the panel knows. The built-in administrator and every managed
// administrator carry the same permissions; an operator is restricted to the
// headscale users (zones) listed on the account; a viewer can only read.
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// The permissions a route can require, shared by the API guard and the page.
const (
	PermNodesView            = "nodes.view"
	PermNodesManage          = "nodes.manage"
	PermHeadscaleUsersView   = "headscale_users.view"
	PermHeadscaleUsersManage = "headscale_users.manage"
	PermKeysView             = "keys.view"
	PermKeysManage           = "keys.manage"
	PermPolicyView           = "policy.view"
	PermPolicyManage         = "policy.manage"
	PermDNSView              = "dns.view"
	PermDNSManage            = "dns.manage"
	PermSettingsView         = "settings.view"
	PermSettingsManage       = "settings.manage"
	PermAccountsManage       = "accounts.manage"
)

var allPermissions = []string{
	PermNodesView, PermNodesManage,
	PermHeadscaleUsersView, PermHeadscaleUsersManage,
	PermKeysView, PermKeysManage,
	PermPolicyView, PermPolicyManage,
	PermDNSView, PermDNSManage,
	PermSettingsView, PermSettingsManage,
	PermAccountsManage,
}

var rolePermissions = map[string][]string{
	RoleAdmin: allPermissions,
	RoleOperator: {
		PermNodesView, PermNodesManage,
		PermHeadscaleUsersView,
		PermKeysView, PermKeysManage,
	},
	RoleViewer: {
		PermNodesView,
		PermHeadscaleUsersView,
		PermKeysView,
		PermPolicyView,
		PermDNSView,
		PermSettingsView,
	},
}

// Account errors the HTTP layer maps to 400, 404 and 409.
var (
	ErrAccountInvalid  = errors.New("invalid account")
	ErrAccountConflict = errors.New("account conflict")
	ErrAccountNotFound = errors.New("account not found")
)

// Roles lists every role in the order the interface offers it.
var Roles = []string{RoleAdmin, RoleOperator, RoleViewer}

// ValidRole reports whether role is one this build knows.
func ValidRole(role string) bool {
	for _, candidate := range Roles {
		if candidate == role {
			return true
		}
	}
	return false
}

// PermissionsFor returns the effective permission set of a role.
func PermissionsFor(role string) []string {
	perms, ok := rolePermissions[role]
	if !ok {
		return nil
	}
	out := make([]string, len(perms))
	copy(out, perms)
	return out
}

// Principal is one authenticated identity as authorization sees it. It is
// rebuilt from the stored account on every request, so a changed role,
// password, scope or a disabled account applies on the next call.
type Principal struct {
	Username         string   `json:"username"`
	UserID           string   `json:"user_id,omitempty"`
	Role             string   `json:"role"`
	Permissions      []string `json:"permissions"`
	HeadscaleUserIDs []uint64 `json:"headscale_user_ids,omitempty"`
	Builtin          bool     `json:"builtin,omitempty"`

	SessionVersion uint64 `json:"-"`
}

// Has reports whether the principal carries permission p.
func (p Principal) Has(permission string) bool {
	for _, held := range p.Permissions {
		if held == permission {
			return true
		}
	}
	return false
}

// AllowsAllHeadscaleUsers reports whether the principal is not restricted to
// selected headscale users.
func (p Principal) AllowsAllHeadscaleUsers() bool { return len(p.HeadscaleUserIDs) == 0 }

// CanAccessHeadscaleUser reports whether id is inside the principal's scope.
func (p Principal) CanAccessHeadscaleUser(id uint64) bool {
	if p.AllowsAllHeadscaleUsers() {
		return true
	}
	for _, allowed := range p.HeadscaleUserIDs {
		if allowed == id {
			return true
		}
	}
	return false
}

// BuiltinPrincipal is the first administrator: every permission and every
// headscale user.
func BuiltinPrincipal(username string) Principal {
	return Principal{
		Username:    username,
		UserID:      "builtin",
		Role:        RoleAdmin,
		Permissions: PermissionsFor(RoleAdmin),
		Builtin:     true,
	}
}

// Account is one managed panel account as stored.
type Account struct {
	ID               string   `json:"id"`
	Username         string   `json:"username"`
	PasswordHash     string   `json:"password_hash"`
	Role             string   `json:"role"`
	HeadscaleUserIDs []uint64 `json:"headscale_user_ids,omitempty"`
	Disabled         bool     `json:"disabled,omitempty"`
	SessionVersion   uint64   `json:"session_version,omitempty"`
	CreatedAt        int64    `json:"created_at"`
	UpdatedAt        int64    `json:"updated_at"`
}

// EffectivePermissions is the account's current permission set.
func (a *Account) EffectivePermissions() []string { return PermissionsFor(a.Role) }

// Principal projects an enabled account into an authorization identity.
func (a *Account) Principal() Principal {
	ids := make([]uint64, len(a.HeadscaleUserIDs))
	copy(ids, a.HeadscaleUserIDs)
	return Principal{
		Username:         a.Username,
		UserID:           a.ID,
		Role:             a.Role,
		Permissions:      a.EffectivePermissions(),
		HeadscaleUserIDs: ids,
		SessionVersion:   a.SessionVersion,
	}
}

func (a *Account) clone() Account {
	out := *a
	out.HeadscaleUserIDs = append([]uint64(nil), a.HeadscaleUserIDs...)
	return out
}

// Verify checks a password against the account's hash.
func (a *Account) Verify(password string) bool {
	return a.PasswordHash != "" && verifyHash(a.PasswordHash, password)
}

type accountFile struct {
	Version    int       `json:"version"`
	Generation uint64    `json:"generation,omitempty"`
	Accounts   []Account `json:"accounts"`
}

// AccountStore reads and writes the managed accounts file. The generation
// counter only moves forward and is saved with the file, so deleting and
// recreating an account cannot revive an old session cookie.
type AccountStore struct {
	path string
	now  func() time.Time

	mu         sync.Mutex
	accounts   []Account
	generation uint64
}

// OpenAccountStore reads the account file. A missing file is an installation
// with no additional accounts; a broken file refuses startup rather than
// silently locking every managed user out.
func OpenAccountStore(path string) (*AccountStore, error) {
	s := &AccountStore{path: path, now: time.Now}
	if err := s.reloadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *AccountStore) reloadLocked() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.accounts = nil
		s.generation = 0
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", s.path, err)
	}
	accounts, generation, err := parseAccounts(data, s.path)
	if err != nil {
		return err
	}
	s.accounts = accounts
	s.generation = generation
	return nil
}

func parseAccounts(data []byte, path string) ([]Account, uint64, error) {
	var file accountFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, 0, fmt.Errorf("parse %s: %w", path, err)
	}
	if file.Version > accountsFileVer {
		return nil, 0, fmt.Errorf("parse %s: file version %d is newer than this build (%d)", path, file.Version, accountsFileVer)
	}
	if len(file.Accounts) > MaxAccounts {
		return nil, 0, fmt.Errorf("parse %s: %d accounts, want at most %d", path, len(file.Accounts), MaxAccounts)
	}
	seenNames := make(map[string]bool, len(file.Accounts))
	seenIDs := make(map[string]bool, len(file.Accounts))
	accounts := make([]Account, 0, len(file.Accounts))
	generation := file.Generation
	for i := range file.Accounts {
		account := file.Accounts[i]
		if err := validateStoredAccount(&account); err != nil {
			return nil, 0, fmt.Errorf("parse %s: account %q: %w", path, account.Username, err)
		}
		if account.SessionVersion > generation {
			generation = account.SessionVersion
		}
		nameKey := strings.ToLower(account.Username)
		if seenNames[nameKey] {
			return nil, 0, fmt.Errorf("parse %s: duplicate username %q", path, account.Username)
		}
		if seenIDs[account.ID] {
			return nil, 0, fmt.Errorf("parse %s: duplicate account id %q", path, account.ID)
		}
		seenNames[nameKey] = true
		seenIDs[account.ID] = true
		accounts = append(accounts, account)
	}
	return accounts, generation, nil
}

func validAccountID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func validateStoredAccount(a *Account) error {
	if !validAccountID(a.ID) {
		return errors.New("id is not a 32-character hex string")
	}
	if err := ValidateUserName(a.Username); err != nil {
		return err
	}
	if !ValidRole(a.Role) {
		return fmt.Errorf("unknown role %q", a.Role)
	}
	if _, err := parseHash(a.PasswordHash); err != nil {
		return fmt.Errorf("password hash: %w", err)
	}
	if a.SessionVersion == 0 {
		a.SessionVersion = 1
	}
	if a.Role == RoleOperator {
		if len(a.HeadscaleUserIDs) == 0 {
			return errors.New("an operator account needs at least one zone")
		}
		if err := validateScopeIDs(a.HeadscaleUserIDs); err != nil {
			return err
		}
	} else {
		a.HeadscaleUserIDs = nil
	}
	return nil
}

func validateScopeIDs(ids []uint64) error {
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		if id == 0 {
			return errors.New("zone ids must be positive")
		}
		if seen[id] {
			return fmt.Errorf("zone %d is listed twice", id)
		}
		seen[id] = true
	}
	return nil
}

func cleanScopeIDs(ids []uint64) ([]uint64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]uint64, 0, len(ids))
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, errors.New("zone ids must be positive")
	}
	return out, nil
}

// List returns every managed account, copied.
func (s *AccountStore) List() []Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Account, len(s.accounts))
	for i := range s.accounts {
		out[i] = s.accounts[i].clone()
	}
	return out
}

// Find returns the account with this exact username.
func (s *AccountStore) Find(username string) (Account, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.accounts {
		if s.accounts[i].Username == username {
			return s.accounts[i].clone(), true
		}
	}
	return Account{}, false
}

// ByID returns the account with this ID.
func (s *AccountStore) ByID(id string) (Account, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			return s.accounts[i].clone(), true
		}
	}
	return Account{}, false
}

// UsernameTaken reports whether another managed account already uses name,
// ignoring case. skipID excludes the account being edited.
func (s *AccountStore) UsernameTaken(name, skipID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.accounts {
		if s.accounts[i].ID != skipID && strings.EqualFold(s.accounts[i].Username, name) {
			return true
		}
	}
	return false
}

// CreateInput is what creating an account needs.
type CreateInput struct {
	Username         string
	Password         string
	Role             string
	HeadscaleUserIDs []uint64
	Disabled         bool
}

// Create adds an account and writes the file.
func (s *AccountStore) Create(in CreateInput) (Account, error) {
	if err := ValidateUserName(in.Username); err != nil {
		return Account{}, fmt.Errorf("%w: %s", ErrAccountInvalid, err)
	}
	if err := validateNewPassword(in.Password); err != nil {
		return Account{}, err
	}
	if in.Role == "" {
		return Account{}, fmt.Errorf("%w: choose a role", ErrAccountInvalid)
	}
	if !ValidRole(in.Role) {
		return Account{}, fmt.Errorf("%w: unknown role %q", ErrAccountInvalid, in.Role)
	}
	ids, err := accountScope(in.Role, in.HeadscaleUserIDs)
	if err != nil {
		return Account{}, err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return Account{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.accounts) >= MaxAccounts {
		return Account{}, fmt.Errorf("%w: the panel holds at most %d accounts", ErrAccountInvalid, MaxAccounts)
	}
	if s.usernameTakenLocked(in.Username, "") {
		return Account{}, fmt.Errorf("%w: the username %q is already taken", ErrAccountConflict, in.Username)
	}
	now := s.now().Unix()
	nextVersion := s.generation + 1
	account := Account{
		ID:               newAccountID(),
		Username:         in.Username,
		PasswordHash:     hash,
		Role:             in.Role,
		HeadscaleUserIDs: ids,
		Disabled:         in.Disabled,
		SessionVersion:   nextVersion,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	next := append(append([]Account(nil), s.accounts...), account)
	s.generation = nextVersion
	if err := s.saveLocked(next); err != nil {
		s.generation = nextVersion - 1
		return Account{}, err
	}
	s.accounts = next
	return account.clone(), nil
}

// UpdateInput changes an account. Nil fields stay as they are; a non-nil
// Password replaces the stored hash.
type UpdateInput struct {
	Username         *string
	Password         *string
	Role             *string
	HeadscaleUserIDs *[]uint64
	Disabled         *bool
}

// Update edits one account and writes the file. Every update advances the
// account's session version, so old cookies stop working immediately.
func (s *AccountStore) Update(id string, in UpdateInput) (Account, error) {
	if in.Password != nil {
		if err := validateNewPassword(*in.Password); err != nil {
			return Account{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Account{}, ErrAccountNotFound
	}
	account := s.accounts[idx].clone()
	if in.Username != nil {
		if err := ValidateUserName(*in.Username); err != nil {
			return Account{}, fmt.Errorf("%w: %s", ErrAccountInvalid, err)
		}
		if s.usernameTakenLocked(*in.Username, id) {
			return Account{}, fmt.Errorf("%w: the username %q is already taken", ErrAccountConflict, *in.Username)
		}
		account.Username = *in.Username
	}
	if in.Role != nil {
		if !ValidRole(*in.Role) {
			return Account{}, fmt.Errorf("%w: unknown role %q", ErrAccountInvalid, *in.Role)
		}
		account.Role = *in.Role
	}
	rawScope := account.HeadscaleUserIDs
	if in.HeadscaleUserIDs != nil {
		rawScope = *in.HeadscaleUserIDs
	}
	ids, err := accountScope(account.Role, rawScope)
	if err != nil {
		return Account{}, err
	}
	account.HeadscaleUserIDs = ids
	if in.Disabled != nil {
		account.Disabled = *in.Disabled
	}
	if in.Password != nil {
		hash, err := HashPassword(*in.Password)
		if err != nil {
			return Account{}, err
		}
		account.PasswordHash = hash
	}
	nextVersion := s.generation + 1
	account.SessionVersion = nextVersion
	account.UpdatedAt = s.now().Unix()

	next := append([]Account(nil), s.accounts...)
	next[idx] = account
	s.generation = nextVersion
	if err := s.saveLocked(next); err != nil {
		s.generation = nextVersion - 1
		return Account{}, err
	}
	s.accounts = next
	return account.clone(), nil
}

// Delete removes one account and writes the file.
func (s *AccountStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrAccountNotFound
	}
	next := append(append([]Account(nil), s.accounts[:idx]...), s.accounts[idx+1:]...)
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.accounts = next
	return nil
}

func (s *AccountStore) usernameTakenLocked(name, skipID string) bool {
	for i := range s.accounts {
		if s.accounts[i].ID != skipID && strings.EqualFold(s.accounts[i].Username, name) {
			return true
		}
	}
	return false
}

func accountScope(role string, ids []uint64) ([]uint64, error) {
	if role != RoleOperator {
		return nil, nil
	}
	clean, err := cleanScopeIDs(ids)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrAccountInvalid, err)
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("%w: an operator account needs at least one zone", ErrAccountInvalid)
	}
	return clean, nil
}

func (s *AccountStore) saveLocked(accounts []Account) error {
	file := accountFile{Version: accountsFileVer, Generation: s.generation, Accounts: accounts}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode accounts: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(s.path, data, 0o600); err != nil {
		return fmt.Errorf("save %s: %w", s.path, err)
	}
	return nil
}

func validateNewPassword(password string) error {
	switch {
	case len(password) < MinPasswordLength:
		return fmt.Errorf("%w: the password must be at least %d characters", ErrAccountInvalid, MinPasswordLength)
	case len(password) > MaxPasswordLength:
		return fmt.Errorf("%w: the password is longer than %d bytes", ErrAccountInvalid, MaxPasswordLength)
	}
	return nil
}

func newAccountID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}
