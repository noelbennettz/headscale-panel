package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTokenStoreLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	store, err := OpenTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	store.now = func() time.Time { return now }

	token, full, err := store.Create(TokenCreateInput{
		Name:             "  automation  ",
		Permissions:      []string{PermNodesView, PermNodesManage, PermNodesView},
		HeadscaleUserIDs: []uint64{2, 1, 2},
		ExpiresAt:        now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if token.Name != "automation" || len(token.Permissions) != 2 || len(token.HeadscaleUserIDs) != 2 {
		t.Fatalf("stored token = %+v", token)
	}
	if !strings.HasPrefix(full, TokenPrefix+token.ID+"_") {
		t.Fatalf("full value = %q", full)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.TrimPrefix(full, TokenPrefix+token.ID+"_")
	if strings.Contains(string(raw), full) || strings.Contains(string(raw), secret) {
		t.Fatal("tokens.json contains the secret")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("tokens.json mode = %v, want 0600", info.Mode().Perm())
	}

	principal, ok := store.Authenticate(full, now)
	if !ok {
		t.Fatal("fresh token did not authenticate")
	}
	if principal.Role != RoleToken || principal.UserID != "token:"+token.ID || principal.Username != "automation" {
		t.Fatalf("principal = %+v", principal)
	}
	if !principal.Has(PermNodesView) || !principal.CanAccessHeadscaleUser(1) || principal.CanAccessHeadscaleUser(3) {
		t.Fatalf("principal permissions/scope = %+v", principal)
	}
	for _, bad := range []string{"", "hsp_", "hsp_" + token.ID + "_wrong-secret-value-123456", full + "x", "Bearer " + full} {
		if _, ok := store.Authenticate(bad, now); ok {
			t.Fatalf("bad token %q authenticated", bad)
		}
	}

	// last_used_at is persisted at most once a minute.
	store2, err := OpenTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(2 * time.Minute)
	if _, ok := store2.Authenticate(full, later); !ok {
		t.Fatal("reopened store rejected the token")
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), `"last_used_at": 1800000120`) {
		t.Fatalf("last_used_at not persisted:\n%s", raw)
	}

	if _, ok := store2.Authenticate(full, now.Add(time.Hour)); ok {
		t.Fatal("expired token authenticated")
	}

	if err := store2.Delete(token.ID); err != nil {
		t.Fatal(err)
	}
	if err := store2.Delete(token.ID); !errors.Is(err, ErrTokenNotFound) {
		t.Fatalf("second delete = %v", err)
	}
	if _, ok := store2.Authenticate(full, later); ok {
		t.Fatal("deleted token authenticated")
	}
}

func TestTokenStoreValidation(t *testing.T) {
	store, err := OpenTokenStore(filepath.Join(t.TempDir(), "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	store.now = func() time.Time { return now }
	cases := []struct {
		name string
		in   TokenCreateInput
	}{
		{"empty name", TokenCreateInput{Permissions: []string{PermNodesView}}},
		{"long name", TokenCreateInput{Name: strings.Repeat("a", 65), Permissions: []string{PermNodesView}}},
		{"control char", TokenCreateInput{Name: "bad\nname", Permissions: []string{PermNodesView}}},
		{"no permissions", TokenCreateInput{Name: "x"}},
		{"unknown permission", TokenCreateInput{Name: "x", Permissions: []string{"root.everything"}}},
		{"zero zone", TokenCreateInput{Name: "x", Permissions: []string{PermNodesView}, HeadscaleUserIDs: []uint64{0}}},
		{"past expiry", TokenCreateInput{Name: "x", Permissions: []string{PermNodesView}, ExpiresAt: now.Add(-time.Second)}},
	}
	for _, tc := range cases {
		if _, _, err := store.Create(tc.in); !errors.Is(err, ErrTokenInvalid) {
			t.Errorf("%s: err = %v, want ErrTokenInvalid", tc.name, err)
		}
	}
	if got := len(store.List()); got != 0 {
		t.Fatalf("invalid creates left %d tokens", got)
	}

	// A token without expiry never expires.
	_, full, err := store.Create(TokenCreateInput{Name: "forever", Permissions: []string{PermNodesView}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Authenticate(full, now.AddDate(100, 0, 0)); !ok {
		t.Fatal("expiry-free token expired")
	}
}

func TestBearerValueHotPath(t *testing.T) {
	header := "Bearer hsp_0123456789abcdef_" + strings.Repeat("a", 43)
	if allocs := testing.AllocsPerRun(100, func() { _, _ = bearerValue(header) }); allocs != 0 {
		t.Errorf("bearerValue allocates %.1f times per call", allocs)
	}
	for _, tc := range []struct {
		header string
		ok     bool
	}{
		{"", false},
		{"Bearer ", false},
		{"Bearer   ", false},
		{"Basic abc", false},
		{"bearer tok", true},
		{"Bearer tok", true},
	} {
		if _, ok := bearerValue(tc.header); ok != tc.ok {
			t.Errorf("bearerValue(%q) ok = %v, want %v", tc.header, ok, tc.ok)
		}
	}
}

func TestOpenTokenStoreRejectsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tokens.json")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, content := range []string{
		`not json`,
		`{"version":2,"tokens":[]}`,
		`{"version":1,"tokens":[{"id":"short","name":"x","hash":"00","permissions":["nodes.view"],"created_at":1}]}`,
		`{"version":1,"tokens":[{"id":"0123456789abcdef","name":"x","hash":"` + strings.Repeat("0", 64) + `","permissions":["nope"],"created_at":1}]}`,
		`{"version":1,"tokens":[{"id":"0123456789abcdef","name":"x","hash":"` + strings.Repeat("0", 64) + `","permissions":["nodes.view"],"created_at":0}]}`,
	} {
		write(content)
		if _, err := OpenTokenStore(path); err == nil {
			t.Errorf("broken tokens file accepted: %s", content)
		}
	}
}

func TestTokenStoreGlobalSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	store, err := OpenTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	store.now = func() time.Time { return now }
	token, full, err := store.Create(TokenCreateInput{Name: "switch", Permissions: []string{PermNodesView}})
	if err != nil {
		t.Fatal(err)
	}
	if !store.Enabled() {
		t.Fatal("new store should be enabled")
	}
	if err := store.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if store.Enabled() {
		t.Fatal("store still enabled after SetEnabled(false)")
	}
	if _, ok := store.Authenticate(full, now); ok {
		t.Fatal("token authenticated while AI access is disabled")
	}
	reopened, err := OpenTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Enabled() {
		t.Fatal("disabled state was not persisted")
	}
	if _, ok := reopened.Authenticate(full, now); ok {
		t.Fatal("reopened store authenticated a token while disabled")
	}
	if len(reopened.List()) != 1 || reopened.List()[0].ID != token.ID {
		t.Fatal("tokens were lost while disabled")
	}
	if err := reopened.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Authenticate(full, now); !ok {
		t.Fatal("token did not work again after re-enabling")
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"disabled":true`) {
		t.Fatalf("disabled flag left in file: %s", raw)
	}
}
