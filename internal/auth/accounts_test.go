package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func newTestState(t *testing.T) (*State, string) {
	t.Helper()
	dir := t.TempDir()
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := state.CompleteSetup("admin", "long-enough-password"); err != nil {
		t.Fatal(err)
	}
	return state, dir
}

func TestAccountStoreCRUDAndRoles(t *testing.T) {
	state, dir := newTestState(t)
	store := state.Accounts()

	if got := PermissionsFor(RoleAdmin); len(got) != len(allPermissions) {
		t.Fatalf("admin permissions = %v", got)
	}
	viewer := PermissionsFor(RoleViewer)
	for _, unwanted := range []string{PermNodesManage, PermPolicyManage, PermDNSManage, PermSettingsManage, PermAccountsManage} {
		for _, perm := range viewer {
			if perm == unwanted {
				t.Fatalf("viewer carries %s", unwanted)
			}
		}
	}
	for _, wanted := range []string{PermNodesView, PermHeadscaleUsersView, PermKeysView, PermPolicyView, PermDNSView, PermSettingsView} {
		found := false
		for _, perm := range viewer {
			if perm == wanted {
				found = true
			}
		}
		if !found {
			t.Fatalf("viewer misses %s", wanted)
		}
	}
	operator := PermissionsFor(RoleOperator)
	for _, wanted := range []string{PermNodesManage, PermKeysManage, PermHeadscaleUsersView} {
		found := false
		for _, perm := range operator {
			if perm == wanted {
				found = true
			}
		}
		if !found {
			t.Fatalf("operator misses %s", wanted)
		}
	}

	if _, err := store.Create(CreateInput{Username: "op-no-scope", Password: "operator-pass-123", Role: RoleOperator}); !errors.Is(err, ErrAccountInvalid) {
		t.Fatalf("operator without scope err = %v", err)
	}
	if _, err := store.Create(CreateInput{Username: "viewer1", Password: "short", Role: RoleViewer}); !errors.Is(err, ErrAccountInvalid) {
		t.Fatalf("short password err = %v", err)
	}
	if _, err := store.Create(CreateInput{Username: "viewer1", Password: "viewer-pass-123", Role: "owner"}); !errors.Is(err, ErrAccountInvalid) {
		t.Fatalf("unknown role err = %v", err)
	}

	viewerAccount, err := store.Create(CreateInput{Username: "viewer1", Password: "viewer-pass-123", Role: RoleViewer, HeadscaleUserIDs: []uint64{1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(viewerAccount.HeadscaleUserIDs) != 0 {
		t.Fatalf("viewer scope = %v, want cleared", viewerAccount.HeadscaleUserIDs)
	}
	if !viewerAccount.Verify("viewer-pass-123") || viewerAccount.Verify("nope") {
		t.Fatal("account password verification is wrong")
	}
	if _, err := store.Create(CreateInput{Username: "VIEWER1", Password: "viewer-pass-456", Role: RoleViewer}); !errors.Is(err, ErrAccountConflict) {
		t.Fatalf("duplicate username err = %v", err)
	}

	op, err := store.Create(CreateInput{Username: "alice-op", Password: "operator-pass-123", Role: RoleOperator, HeadscaleUserIDs: []uint64{2, 1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	if len(op.HeadscaleUserIDs) != 2 || op.HeadscaleUserIDs[0] != 2 || op.HeadscaleUserIDs[1] != 1 {
		t.Fatalf("operator scope = %v", op.HeadscaleUserIDs)
	}
	if !op.Principal().CanAccessHeadscaleUser(1) || op.Principal().CanAccessHeadscaleUser(3) || op.Principal().AllowsAllHeadscaleUsers() {
		t.Fatal("operator scope checks are wrong")
	}
	if !viewerAccount.Principal().AllowsAllHeadscaleUsers() {
		t.Fatal("viewer should see every headscale user")
	}

	newRole := RoleViewer
	updated, err := store.Update(op.ID, UpdateInput{Role: &newRole})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != RoleViewer || len(updated.HeadscaleUserIDs) != 0 {
		t.Fatalf("role change left scope: %+v", updated)
	}
	if updated.SessionVersion <= op.SessionVersion {
		t.Fatalf("session version did not advance: %d -> %d", op.SessionVersion, updated.SessionVersion)
	}
	newRole = RoleOperator
	ids := []uint64{}
	if _, err := store.Update(op.ID, UpdateInput{Role: &newRole, HeadscaleUserIDs: &ids}); !errors.Is(err, ErrAccountInvalid) {
		t.Fatalf("operator with empty scope err = %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, accountsFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("accounts.json mode = %o, want 600", info.Mode().Perm())
	}

	// Reopening keeps the accounts and the forward-only generation counter.
	reopened, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Accounts().Find("alice-op"); !ok {
		t.Fatal("account missing after reopen")
	}
	if err := reopened.Accounts().Delete(viewerAccount.ID); err != nil {
		t.Fatal(err)
	}
	again, err := reopened.Accounts().Create(CreateInput{Username: "viewer1", Password: "viewer-pass-789", Role: RoleViewer})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID == viewerAccount.ID || again.SessionVersion <= updated.SessionVersion {
		t.Fatalf("recreated account reused identity or version: %+v", again)
	}
}

func TestManagedLoginAndSession(t *testing.T) {
	state, _ := newTestState(t)
	store := state.Accounts()
	account, err := store.Create(CreateInput{Username: "alice-op", Password: "operator-pass-123", Role: RoleOperator, HeadscaleUserIDs: []uint64{1}})
	if err != nil {
		t.Fatal(err)
	}
	a := New(state, "/0123456789abcdef", "nonce")
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }

	principal, ok := a.authenticate("alice-op", "operator-pass-123")
	if !ok || principal.Role != RoleOperator || principal.Username != "alice-op" {
		t.Fatalf("managed login = %+v ok=%v", principal, ok)
	}
	if _, ok := a.authenticate("alice-op", "wrong-password"); ok {
		t.Fatal("wrong managed password accepted")
	}
	if _, ok := a.authenticate("nobody", "operator-pass-123"); ok {
		t.Fatal("unknown account accepted")
	}

	token := a.issueFor(principal)
	got, ok := a.sessionPrincipal(token)
	if !ok || got.UserID != account.ID || got.Role != RoleOperator || !got.CanAccessHeadscaleUser(1) || got.CanAccessHeadscaleUser(2) {
		t.Fatalf("managed session = %+v ok=%v", got, ok)
	}
	// The old v2 format for the same account is no longer on a parsing path.
	expiry := strconv.FormatInt(now.Add(SessionTTL).Unix(), 10)
	legacy := "v2|" + base64.RawURLEncoding.EncodeToString([]byte(account.Username)) + "|" + expiry + "|nonce|" +
		strconv.FormatUint(account.SessionVersion, 10) + "|" + account.ID
	signedLegacy := base64.RawURLEncoding.EncodeToString([]byte(legacy)) + "." + a.sign(legacy)
	if _, ok := a.sessionPrincipal(signedLegacy); ok {
		t.Fatal("legacy v2 managed cookie accepted")
	}

	// Editing the account bumps its version and ends the old cookie at once.
	name := "alice-renamed"
	if _, err := store.Update(account.ID, UpdateInput{Username: &name}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.sessionPrincipal(token); ok {
		t.Fatal("old cookie survived an account update")
	}
	refreshed, _ := store.ByID(account.ID)
	fresh := a.issueFor(refreshed.Principal())
	if _, ok := a.sessionPrincipal(fresh); !ok {
		t.Fatal("reissued cookie rejected")
	}

	disabled := true
	if _, err := store.Update(account.ID, UpdateInput{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.sessionPrincipal(fresh); ok {
		t.Fatal("cookie survived disabling the account")
	}
	if _, ok := a.authenticate("alice-renamed", "operator-pass-123"); ok {
		t.Fatal("disabled account logged in")
	}
	disabled = false
	if _, err := store.Update(account.ID, UpdateInput{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	current, _ := store.ByID(account.ID)
	if p, ok := a.authenticate("alice-renamed", "operator-pass-123"); !ok || p.UserID != account.ID {
		t.Fatal("re-enabled account could not log in")
	}
	live := a.issueFor(current.Principal())
	if err := store.Delete(account.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.sessionPrincipal(live); ok {
		t.Fatal("cookie survived deleting the account")
	}

	// The built-in administrator still logs in and its cookie survives
	// managed-account changes.
	builtin, ok := a.authenticate("admin", "long-enough-password")
	if !ok || !builtin.Builtin || builtin.Role != RoleAdmin {
		t.Fatalf("builtin login = %+v ok=%v", builtin, ok)
	}
	if _, ok := a.sessionPrincipal(a.issueFor(builtin)); !ok {
		t.Fatal("builtin cookie rejected")
	}
}

func TestStateSetUserRejectsManagedName(t *testing.T) {
	state, _ := newTestState(t)
	if _, err := state.Accounts().Create(CreateInput{Username: "bob", Password: "viewer-pass-123", Role: RoleViewer}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetUser("Bob"); err == nil {
		t.Fatal("built-in username collided with a managed account")
	}
	if err := state.SetUser("boss"); err != nil {
		t.Fatal(err)
	}
	if state.AdminUser() != "boss" {
		t.Fatalf("admin user = %q", state.AdminUser())
	}
}

func TestAccountsFileRejectsBrokenContent(t *testing.T) {
	dir := t.TempDir()
	cases := []string{
		`{`,
		`{"version":2,"accounts":[]}`,
		`{"version":1,"accounts":[{"id":"bad","username":"x","password_hash":"nope","role":"viewer"}]}`,
		`{"version":1,"accounts":[{"id":"0123456789abcdef0123456789abcdef","username":"x","password_hash":"$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0$aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","role":"owner"}]}`,
	}
	for _, content := range cases {
		if err := os.WriteFile(filepath.Join(dir, accountsFileName), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenState(dir); err == nil {
			t.Errorf("broken accounts.json accepted: %s", content)
		}
	}
	raw, _ := json.Marshal(accountFile{Version: accountsFileVer, Accounts: []Account{}})
	if err := os.WriteFile(filepath.Join(dir, accountsFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenState(dir); err != nil {
		t.Fatalf("valid account file rejected: %v", err)
	}
}
