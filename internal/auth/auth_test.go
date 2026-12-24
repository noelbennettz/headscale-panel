package auth

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHashPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyHash(hash, "correct horse battery") {
		t.Fatal("the right password did not verify")
	}
	if verifyHash(hash, "wrong password") {
		t.Fatal("a wrong password verified")
	}
	if verifyHash("not a hash", "anything") {
		t.Fatal("a malformed hash verified")
	}
}

func TestStateSetupAndLogin(t *testing.T) {
	dir := t.TempDir()
	state, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !state.SetupPending() {
		t.Fatal("a fresh state must be pending")
	}
	token := state.SetupLinkToken()
	if len(token) < 32 {
		t.Fatalf("setup token is too short: %d", len(token))
	}
	if !state.SetupVerify(token) || state.SetupVerify("wrong") {
		t.Fatal("setup token verification is wrong")
	}

	if err := state.CompleteSetup("alice", "long-enough-password"); err != nil {
		t.Fatal(err)
	}
	if state.SetupPending() {
		t.Fatal("setup is still pending after completion")
	}
	if state.AdminUser() != "alice" {
		t.Fatalf("user = %q", state.AdminUser())
	}
	if !state.VerifyPassword("long-enough-password") || state.VerifyPassword("nope") {
		t.Fatal("password verification is wrong")
	}
	if state.SetupVerify(token) {
		t.Fatal("the setup token must stop working")
	}

	info, err := os.Stat(filepath.Join(dir, hashFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("admin.hash mode = %o, want 600", info.Mode().Perm())
	}

	// A reopened state keeps everything on disk.
	reopened, err := OpenState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.SetupPending() || reopened.AdminUser() != "alice" || !reopened.VerifyPassword("long-enough-password") {
		t.Fatal("state did not survive a restart")
	}
}

func TestSessionToken(t *testing.T) {
	state, err := OpenState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := state.CompleteSetup("admin", "long-enough-password"); err != nil {
		t.Fatal(err)
	}
	a := New(state, "/0123456789abcdef", "nonce")
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }

	token := a.issueFor(BuiltinPrincipal("admin"))
	if _, ok := a.sessionPrincipal(token); !ok {
		t.Fatal("fresh token rejected")
	}
	encoded, _, _ := strings.Cut(token, ".")
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !strings.HasPrefix(string(decoded), "v3|builtin|") {
		t.Fatalf("builtin payload = %q (err %v), want the v3 builtin format", decoded, err)
	}
	if _, ok := a.sessionPrincipal(token + "x"); ok {
		t.Fatal("malformed token accepted")
	}
	if _, ok := a.sessionPrincipal(""); ok {
		t.Fatal("empty token accepted")
	}
	if _, ok := a.sessionPrincipal("garbage"); ok {
		t.Fatal("garbage token accepted")
	}
	// Signed legacy and malformed payloads must not be accepted through a
	// second parsing path.
	deadline := strconv.FormatInt(now.Add(SessionTTL).Unix(), 10)
	user := base64.RawURLEncoding.EncodeToString([]byte("admin"))
	for _, payload := range []string{
		"admin|" + deadline + "|nonce",
		"admin|" + deadline,
		"v2|" + user + "|" + deadline + "|nonce|1|0123456789abcdef0123456789abcdef",
		"v3|builtin|" + user + "|" + deadline + "|nonce|1|",
		"v3|builtin|" + user + "|" + deadline + "|nonce||extra|",
		"v3|other|" + user + "|" + deadline + "|nonce||",
		"v3|account|" + user + "|" + deadline + "|nonce|1|0123456789abcdef0123456789abcdef",
	} {
		signed := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + a.sign(payload)
		if _, ok := a.sessionPrincipal(signed); ok {
			t.Fatalf("signed payload %q accepted", payload)
		}
	}
	a.now = func() time.Time { return now.Add(SessionTTL + time.Second) }
	if _, ok := a.sessionPrincipal(token); ok {
		t.Fatal("expired token accepted")
	}

	// Changing the password rotates the session key and ends old sessions.
	a.now = func() time.Time { return now }
	if err := state.ChangePassword("long-enough-password", "another-long-password"); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.sessionPrincipal(token); ok {
		t.Fatal("session survived a password change")
	}
}

func TestPasswordLengthCaps(t *testing.T) {
	state, err := OpenState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := state.SetPassword(strings.Repeat("a", MaxPasswordLength+1)); err == nil {
		t.Fatal("oversized password was accepted")
	}
	if err := state.CompleteSetup("admin", "long-enough-password"); err != nil {
		t.Fatal(err)
	}
	a := New(state, "/0123456789abcdef", "nonce")
	if _, ok := a.authenticate("admin", strings.Repeat("a", MaxPasswordLength+1)); ok {
		t.Fatal("oversized login password was accepted")
	}
	if _, ok := a.authenticate(strings.Repeat("u", MaxUserName+1), "long-enough-password"); ok {
		t.Fatal("oversized username was accepted")
	}
}

func TestLimiterLocksAfterFiveFailures(t *testing.T) {
	state, err := OpenState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := New(state, "/0123456789abcdef", "nonce")
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }

	for i := 0; i < maxFailures; i++ {
		if wait := a.retryAfter("192.0.2.1"); wait != 0 {
			t.Fatalf("locked early at attempt %d", i)
		}
		a.fail("192.0.2.1")
	}
	if wait := a.retryAfter("192.0.2.1"); wait <= 0 {
		t.Fatal("address not locked after five failures")
	}
	if wait := a.retryAfter("192.0.2.2"); wait != 0 {
		t.Fatal("another address was locked")
	}
	a.now = func() time.Time { return now.Add(lockout + time.Second) }
	if wait := a.retryAfter("192.0.2.1"); wait != 0 {
		t.Fatal("lock did not expire")
	}
}

func TestValidateUserName(t *testing.T) {
	if err := ValidateUserName("admin"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "a b", "a:b", "a|b", string(make([]byte, 65))} {
		if err := ValidateUserName(bad); err == nil {
			t.Errorf("ValidateUserName(%q) passed", bad)
		}
	}
}
