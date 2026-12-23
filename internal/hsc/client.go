// Package hsc runs the local headscale CLI and turns its JSON into the shapes
// the panel renders. Every headscale argument is a separate argv entry; no
// request value is ever evaluated by a shell.
package hsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Client invokes one headscale binary with one fixed config path.
type Client struct {
	bin     string
	config  string
	timeout time.Duration
	tmpDir  string
}

// New returns a client. configPath may be empty to let headscale search its
// default locations; tmpDir is where policy files are written before upload.
func New(bin, configPath string, timeout time.Duration, tmpDir string) *Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{bin: bin, config: configPath, timeout: timeout, tmpDir: tmpDir}
}

// run executes headscale with args and returns trimmed stdout. Errors carry
// the sentence headscale printed, with the gRPC prefix removed.
func (c *Client) run(ctx context.Context, args ...string) (string, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	full := make([]string, 0, len(args)+2)
	if c.config != "" {
		full = append(full, "--config", c.config)
	}
	full = append(full, args...)

	cmd := exec.CommandContext(ctx, c.bin, full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("headscale did not answer within %s", c.timeout)
		}
		message := extractError(stderr.String(), stdout.String())
		if message == "" {
			message = err.Error()
		}
		return "", errors.New(message)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// extractError finds the useful sentence in headscale's stderr. Plain CLI
// failures print "Error: ..."; logrus startup failures print error="...".
func extractError(stderr, stdout string) string {
	for _, raw := range []string{stderr, stdout} {
		lines := strings.Split(raw, "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if i := strings.Index(line, "Error: "); i >= 0 {
				return cleanError(line[i+len("Error: "):])
			}
			if i := strings.Index(line, `error="`); i >= 0 {
				rest := line[i+len(`error="`):]
				if j := strings.Index(rest, `"`); j >= 0 {
					return cleanError(rest[:j])
				}
			}
		}
		for _, line := range lines {
			if line = strings.TrimSpace(line); line != "" {
				return cleanError(line)
			}
		}
	}
	return ""
}

func cleanError(message string) string {
	if i := strings.Index(message, "rpc error: code = "); i >= 0 {
		if d := strings.Index(message[i:], "desc = "); d >= 0 {
			message = message[i+d+len("desc = "):]
		}
	}
	message = strings.TrimSpace(message)
	if len(message) > 300 {
		message = message[:300] + "..."
	}
	return message
}

func decodeList[T any](raw string) ([]T, error) {
	if raw == "" || raw == "null" {
		return []T{}, nil
	}
	var out []T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("unexpected JSON from headscale: %w", err)
	}
	if out == nil {
		out = []T{}
	}
	return out, nil
}

func idArg(id uint64) (string, error) {
	if id == 0 {
		return "", errors.New("invalid identifier: 0")
	}
	return strconv.FormatUint(id, 10), nil
}

// Nodes lists every node.
func (c *Client) Nodes(ctx context.Context) ([]Node, error) {
	out, err := c.run(ctx, "nodes", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	return decodeList[Node](out)
}

// Users lists every headscale user.
func (c *Client) Users(ctx context.Context) ([]User, error) {
	out, err := c.run(ctx, "users", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	return decodeList[User](out)
}

// PreAuthKeys lists the pre-auth keys. Headscale masks the key value here.
func (c *Client) PreAuthKeys(ctx context.Context) ([]PreAuthKey, error) {
	out, err := c.run(ctx, "preauthkeys", "list", "-o", "json")
	if err != nil {
		return nil, err
	}
	return decodeList[PreAuthKey](out)
}

// Version returns the version headscale reports, e.g. "v0.29.7".
func (c *Client) Version(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "version")
	if err != nil {
		return "", err
	}
	first := strings.SplitN(out, "\n", 2)[0]
	first = strings.TrimPrefix(strings.TrimSpace(first), "headscale version")
	return strings.TrimSpace(first), nil
}

// PolicyGet returns the ACL policy as HuJSON text.
func (c *Client) PolicyGet(ctx context.Context) (string, error) {
	return c.run(ctx, "policy", "get")
}

// PolicyCheck validates HuJSON against the live server without storing it.
func (c *Client) PolicyCheck(ctx context.Context, text string) error {
	path, cleanup, err := c.writePolicyFile(text)
	if err != nil {
		return err
	}
	defer cleanup()
	_, err = c.run(ctx, "policy", "check", "-f", path)
	return err
}

// PolicySet validates the policy against the live server and stores it. It
// only succeeds when headscale runs in database policy mode.
func (c *Client) PolicySet(ctx context.Context, text string) error {
	path, cleanup, err := c.writePolicyFile(text)
	if err != nil {
		return err
	}
	defer cleanup()
	if _, err := c.run(ctx, "policy", "check", "-f", path); err != nil {
		return err
	}
	if _, err := c.run(ctx, "policy", "set", "-f", path); err != nil {
		return err
	}
	return nil
}

// writePolicyFile writes text to a temporary HuJSON file for policy check/set
// and returns its path with the cleanup that removes it.
func (c *Client) writePolicyFile(text string) (string, func(), error) {
	dir := c.tmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	file, err := os.CreateTemp(dir, "policy-*.hujson")
	if err != nil {
		return "", nil, fmt.Errorf("cannot create a temporary policy file: %w", err)
	}
	path := file.Name()
	cleanup := func() { os.Remove(path) }
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		cleanup()
		return "", nil, fmt.Errorf("cannot write the temporary policy file: %w", err)
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("cannot write the temporary policy file: %w", err)
	}
	return path, cleanup, nil
}
