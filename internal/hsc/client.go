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
	"log"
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
			log.Printf("headscale %s command failed without output: %v", argsName(args), err)
			message = "headscale command failed"
		}
		message = redactPath(message, c.config, "the headscale config")
		return "", errors.New(message)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func argsName(args []string) string {
	if len(args) >= 2 {
		return args[0] + " " + args[1]
	}
	if len(args) == 1 {
		return args[0]
	}
	return ""
}

func redactPath(message, path, replacement string) string {
	if path == "" {
		return message
	}
	return strings.ReplaceAll(message, path, replacement)
}

// extractError finds the useful sentence in headscale's stderr. It recognises
// the CLI's "Error: ..." lines (anchored at the start of a line), logrus
// error="..." fields with logfmt escaping, logrus error/fatal msg fields, and
// the gRPC "rpc error: code = ... desc = ..." form.
func extractError(stderr, stdout string) string {
	sources := []string{stderr, stdout}
	for _, raw := range sources {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "Error: ") {
				if message := cleanError(line[len("Error: "):]); message != "" {
					return message
				}
			}
		}
	}
	for _, raw := range sources {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if value, ok := logfmtValue(line, "error"); ok {
				if message := cleanError(value); message != "" {
					return message
				}
			}
		}
	}
	for _, raw := range sources {
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if level, ok := logfmtValue(line, "level"); ok && (level == "error" || level == "fatal" || level == "panic") {
				if value, ok := logfmtValue(line, "msg"); ok {
					if message := cleanError(value); message != "" {
						return message
					}
				}
			}
		}
	}
	for _, raw := range sources {
		for _, line := range strings.Split(raw, "\n") {
			if message := cleanError(strings.TrimSpace(line)); message != "" {
				return message
			}
		}
	}
	return ""
}

// logfmtValue extracts one key="quoted value" or key=value field from a
// logrus-style line. A field boundary keeps "error" from matching "someerror".
func logfmtValue(line, key string) (string, bool) {
	needle := key + "="
	for start := 0; start < len(line); {
		index := strings.Index(line[start:], needle)
		if index < 0 {
			return "", false
		}
		pos := start + index
		start = pos + len(needle)
		if pos > 0 && line[pos-1] != ' ' && line[pos-1] != '\t' {
			continue
		}
		if start >= len(line) {
			return "", false
		}
		if line[start] == '"' {
			end := start + 1
			for end < len(line) {
				switch line[end] {
				case '\\':
					end += 2
					continue
				case '"':
					if decoded, err := strconv.Unquote(line[start : end+1]); err == nil {
						return decoded, true
					}
					return line[start+1 : end], true
				}
				end++
			}
			return "", false
		}
		end := start
		for end < len(line) && line[end] != ' ' && line[end] != '\t' {
			end++
		}
		if end == start {
			return "", false
		}
		return line[start:end], true
	}
	return "", false
}

func cleanError(message string) string {
	if desc := grpcDescription(message); desc != "" {
		message = desc
	}
	message = strings.TrimSpace(message)
	if len(message) > 300 {
		message = message[:300] + "..."
	}
	return message
}

func grpcDescription(message string) string {
	i := strings.Index(message, "rpc error: code = ")
	if i < 0 {
		return ""
	}
	if d := strings.Index(message[i:], "desc = "); d >= 0 {
		return message[i+d+len("desc = "):]
	}
	return ""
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
	if _, err := c.run(ctx, "policy", "check", "-f", path); err != nil {
		return errors.New(redactPath(err.Error(), path, "the policy file"))
	}
	return nil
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
		return errors.New(redactPath(err.Error(), path, "the policy file"))
	}
	if _, err := c.run(ctx, "policy", "set", "-f", path); err != nil {
		return errors.New(redactPath(err.Error(), path, "the policy file"))
	}
	return nil
}

// writePolicyFile writes text to a temporary HuJSON file for policy check/set
// and returns its path with the cleanup that removes it. Failures never expose
// the internal path or write error to callers.
func (c *Client) writePolicyFile(text string) (string, func(), error) {
	dir := c.tmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	file, err := os.CreateTemp(dir, "policy-*.hujson")
	if err != nil {
		log.Printf("create temporary policy file: %v", err)
		return "", nil, errors.New("cannot create a temporary policy file")
	}
	path := file.Name()
	cleanup := func() { os.Remove(path) }
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		cleanup()
		log.Printf("write temporary policy file: %v", err)
		return "", nil, errors.New("cannot write the temporary policy file")
	}
	if err := file.Close(); err != nil {
		cleanup()
		log.Printf("close temporary policy file: %v", err)
		return "", nil, errors.New("cannot write the temporary policy file")
	}
	return path, cleanup, nil
}
