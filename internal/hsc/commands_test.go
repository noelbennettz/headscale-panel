package hsc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWritesBuildArgvAndPolicyFiles(t *testing.T) {
	client, log := newTestClient(t, "")
	ctx := context.Background()

	if err := client.NodeRename(ctx, 3, "new-name"); err != nil {
		t.Fatal(err)
	}
	if err := client.NodeDelete(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := client.NodeSetTags(ctx, 3, []string{"tag:a", "tag:b"}); err != nil {
		t.Fatal(err)
	}
	if err := client.NodeApproveRoutes(ctx, 3, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.NodeExpireAt(ctx, 3, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := client.NodeSetTags(ctx, 3, nil); err == nil {
		t.Fatal("empty tags must be refused")
	}

	key, err := client.KeyCreate(ctx, 1, "24h", true, false, []string{"tag:mobile"})
	if err != nil || key != "hskey-auth-full-secret" {
		t.Fatalf("key = %q err = %v", key, err)
	}

	if err := client.PolicySet(ctx, `{"acls":[]}`); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PolicyGet(ctx); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	want := []string{
		"--config /etc/headscale/config.yaml nodes rename -i 3 new-name",
		"--config /etc/headscale/config.yaml nodes delete -i 3 --force",
		"--config /etc/headscale/config.yaml nodes tag -i 3 -t tag:a -t tag:b",
		"--config /etc/headscale/config.yaml nodes approve-routes -i 3 -r ",
		"--config /etc/headscale/config.yaml nodes expire -i 3 -e 2026-02-01T00:00:00Z",
		"--config /etc/headscale/config.yaml preauthkeys create -u 1 -e 24h -o json --reusable --tags tag:mobile",
	}
	for i, prefix := range want {
		if i >= len(lines) || lines[i] != prefix {
			t.Fatalf("line %d = %q, want %q", i, lineAt(lines, i), prefix)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "policy check -f ") || !strings.Contains(joined, "policy set -f ") {
		t.Fatalf("policy commands missing: %s", joined)
	}
	if strings.Index(joined, "policy check -f ") > strings.Index(joined, "policy set -f ") {
		t.Fatal("policy check ran after policy set")
	}
}

func lineAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "<missing>"
}

func TestTimeout(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "headscale")
	if err := os.WriteFile(bin, []byte("#!/usr/bin/env bash\nexec sleep 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	client := New(bin, "", 150*time.Millisecond, dir)
	_, err := client.Users(context.Background())
	if err == nil || !strings.Contains(err.Error(), "did not answer within") {
		t.Fatalf("timeout error = %v", err)
	}
}
