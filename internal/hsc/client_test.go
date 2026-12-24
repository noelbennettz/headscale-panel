package hsc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeHeadscale = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$FAKE_LOG"
if [[ ${1:-} == "--config" ]]; then shift 2; fi
cmd="$1 ${2:-}"
cmd=${cmd% }
case "$cmd" in
  "nodes list")
    if [[ -n "${FAKE_FAIL:-}" ]]; then
      printf 'Error: listing nodes: rpc error: code = Unknown desc = user not found\n' >&2
      exit 1
    fi
    printf '%s\n' "${FAKE_NODES:-null}"
    ;;
  "users list") printf '%s\n' '[{"id":1,"name":"alice","display_name":"Alice","created_at":{"seconds":1767000000}}]' ;;
  "preauthkeys list") printf '%s\n' '[{"id":4,"key":"hskey-auth-xx-***","user":{"id":1,"name":"alice"},"reusable":true,"expiration":{"seconds":1767312000},"acl_tags":["tag:mobile"]}]' ;;
  "preauthkeys create") printf '%s\n' '{"id":5,"key":"hskey-auth-full-secret"}' ;;
  version) printf 'headscale version v0.29.7\ncommit: abc\n' ;;
  "policy get") printf '{"acls":[]}\n' ;;
  "policy check") printf 'Policy is valid\n' ;;
  "policy set") printf 'Policy updated.\n' ;;
  *) printf 'ok\n' ;;
esac
`

func newTestClient(t *testing.T, mode string) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "headscale")
	if err := os.WriteFile(bin, []byte(fakeHeadscale), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_LOG", log)
	if mode == "fail" {
		t.Setenv("FAKE_FAIL", "1")
	}
	if mode == "nodes" {
		t.Setenv("FAKE_NODES", `[{"id":1,"name":"laptop-hp","given_name":"laptop","user":{"id":1,"name":"alice"},"ip_addresses":["100.64.0.1"],"online":true,"last_seen":{"seconds":1767225600},"expiry":{"seconds":1800000000},"tags":["tag:mobile"],"approved_routes":["192.168.1.0/24"]}]`)
	}
	return New(bin, "/etc/headscale/config.yaml", 2*time.Second, dir), log
}

func TestReadsAndTimestamps(t *testing.T) {
	client, log := newTestClient(t, "nodes")
	nodes, err := client.Nodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].DisplayName() != "laptop" || nodes[0].User.Name != "alice" {
		t.Fatalf("unexpected nodes: %+v", nodes)
	}
	if Epoch(nodes[0].LastSeen) != 1767225600 {
		t.Fatalf("last_seen = %d", Epoch(nodes[0].LastSeen))
	}
	if Epoch(nodes[0].CreatedAt) != 0 {
		t.Fatalf("missing created_at should be 0, got %d", Epoch(nodes[0].CreatedAt))
	}

	users, err := client.Users(context.Background())
	if err != nil || len(users) != 1 || users[0].DisplayName != "Alice" {
		t.Fatalf("users = %+v, err = %v", users, err)
	}
	keys, err := client.PreAuthKeys(context.Background())
	if err != nil || len(keys) != 1 || !keys[0].Reusable || keys[0].User.Name != "alice" {
		t.Fatalf("keys = %+v, err = %v", keys, err)
	}
	version, err := client.Version(context.Background())
	if err != nil || version != "v0.29.7" {
		t.Fatalf("version = %q, err = %v", version, err)
	}

	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(string(raw), "\n", 2)[0]
	if first != "--config /etc/headscale/config.yaml nodes list -o json" {
		t.Fatalf("argv = %q", first)
	}
}

func TestNullListAndErrors(t *testing.T) {
	client, _ := newTestClient(t, "")
	nodes, err := client.Nodes(context.Background())
	if err != nil || len(nodes) != 0 {
		t.Fatalf("null list: nodes=%v err=%v", nodes, err)
	}

	failing, _ := newTestClient(t, "fail")
	if _, err := failing.Nodes(context.Background()); err == nil || err.Error() != "user not found" {
		t.Fatalf("error = %v, want the gRPC description", err)
	}
}

func TestExtractErrorFormats(t *testing.T) {
	cases := []struct {
		name           string
		stderr, stdout string
		want           string
	}{
		{
			name:   "anchored Error line wins over embedded text",
			stderr: "time=\"t\" level=info msg=\"wrapper said Error: not this\"\nError: real failure\n",
			want:   "real failure",
		},
		{
			name:   "logrus error with escaped quotes",
			stderr: `time="t" level=error msg="startup failed" error="open \"/etc/headscale/config.yaml\": permission denied"` + "\n",
			want:   `open "/etc/headscale/config.yaml": permission denied`,
		},
		{
			name:   "logrus fatal message without error field",
			stderr: `time="t" level=fatal msg="cannot start server"` + "\n",
			want:   "cannot start server",
		},
		{
			name:   "gRPC description",
			stdout: "rpc error: code = Unknown desc = user not found\n",
			want:   "user not found",
		},
		{
			name:   "plain fallback",
			stdout: "plain failure\n",
			want:   "plain failure",
		},
	}
	for _, tc := range cases {
		if got := extractError(tc.stderr, tc.stdout); got != tc.want {
			t.Errorf("%s: extractError = %q, want %q", tc.name, got, tc.want)
		}
	}
	if value, ok := logfmtValue(`someerror="wrong" error="right"`, "error"); !ok || value != "right" {
		t.Fatalf("logfmtValue = %q, %v; want right, true", value, ok)
	}
}

func TestRunRedactsInternalDetails(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "headscale")
	script := `#!/usr/bin/env bash
if [[ ${1:-} == --config ]]; then shift 2; fi
if [[ "$1 $2" == "users list" ]]; then
  printf '%s\n' 'time="t" level=error msg="x" error="open \"/secret/config.yaml\": denied"' >&2
  exit 1
fi
if [[ "$1 $2" == "policy check" ]]; then
  printf 'Error: cannot read %s\n' "$4" >&2
  exit 1
fi
exit 4
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client := New(bin, "/secret/config.yaml", 2*time.Second, dir)
	_, err := client.Users(context.Background())
	if err == nil || strings.Contains(err.Error(), "/secret/config.yaml") || !strings.Contains(err.Error(), `open "the headscale config": denied`) {
		t.Fatalf("users error = %v, want redacted config path", err)
	}
	err = client.PolicyCheck(context.Background(), `{"acls":[]}`)
	if err == nil || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "policy-") || !strings.Contains(err.Error(), "the policy file") {
		t.Fatalf("policy error = %v, want redacted policy path", err)
	}
	_, err = client.Version(context.Background())
	if err == nil || err.Error() != "headscale command failed" {
		t.Fatalf("silent failure error = %v, want generic message", err)
	}
}
