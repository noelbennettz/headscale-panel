package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

const (
	auditFileName = "audit.log"
	auditMaxRead  = 512 * 1024
	auditMaxSize  = 5 * 1024 * 1024
)

// tokenView is the API shape of a token: never the hash or the secret.
type tokenView struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Permissions      []string `json:"permissions"`
	HeadscaleUserIDs []uint64 `json:"headscale_user_ids"`
	ExpiresAt        int64    `json:"expires_at"`
	CreatedAt        int64    `json:"created_at"`
	LastUsedAt       int64    `json:"last_used_at"`
	Expired          bool     `json:"expired"`
}

func toTokenView(token auth.Token, now time.Time) tokenView {
	ids := token.HeadscaleUserIDs
	if ids == nil {
		ids = []uint64{}
	}
	perms := token.Permissions
	if perms == nil {
		perms = []string{}
	}
	return tokenView{
		ID:               token.ID,
		Name:             token.Name,
		Permissions:      perms,
		HeadscaleUserIDs: ids,
		ExpiresAt:        token.ExpiresAt,
		CreatedAt:        token.CreatedAt,
		LastUsedAt:       token.LastUsedAt,
		Expired:          token.Expired(now),
	}
}

func tokenFail(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, auth.ErrTokenInvalid):
		return fail(c, fiber.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrTokenNotFound):
		return fail(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, auth.ErrTokenConflict):
		return fail(c, fiber.StatusConflict, err.Error())
	default:
		return fail(c, fiber.StatusInternalServerError, err.Error())
	}
}

// aiAccessGet and aiAccessSet are the global AI access switch. Turning it off
// refuses every Bearer token (REST and /mcp) without deleting tokens; browser
// sessions keep working so an administrator can turn it back on.
func (h *handlers) aiAccessGet(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"enabled": h.state.Tokens().Enabled()})
}

func (h *handlers) aiAccessSet(c fiber.Ctx) error {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if body.Enabled == nil {
		return fail(c, fiber.StatusBadRequest, "enabled is required")
	}
	if err := h.state.Tokens().SetEnabled(*body.Enabled); err != nil {
		return fail(c, fiber.StatusInternalServerError, err.Error())
	}
	return c.JSON(fiber.Map{"ok": true, "enabled": *body.Enabled})
}

func (h *handlers) tokenList(c fiber.Ctx) error {
	list := h.state.Tokens().List()
	now := time.Now()
	views := make([]tokenView, 0, len(list))
	for _, token := range list {
		views = append(views, toTokenView(token, now))
	}
	return c.JSON(fiber.Map{"tokens": views})
}

func (h *handlers) tokenCreate(c fiber.Ctx) error {
	var body struct {
		Name             string   `json:"name"`
		Permissions      []string `json:"permissions"`
		HeadscaleUserIDs []uint64 `json:"headscale_user_ids"`
		ExpiresAt        string   `json:"expires_at"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	var expiresAt time.Time
	if strings.TrimSpace(body.ExpiresAt) != "" {
		parsed, err := parseExpiryTime(body.ExpiresAt)
		if err != nil {
			return fail(c, fiber.StatusBadRequest, err.Error())
		}
		expiresAt = parsed
	}
	if len(body.HeadscaleUserIDs) > 0 {
		users, err := h.hs.Users(c.Context())
		if err != nil {
			return fail(c, fiber.StatusBadGateway, err.Error())
		}
		known := make(map[uint64]bool, len(users))
		for _, user := range users {
			known[user.ID] = true
		}
		for _, id := range body.HeadscaleUserIDs {
			if id == 0 || !known[id] {
				return fail(c, fiber.StatusBadRequest, fmt.Sprintf("headscale user %d does not exist", id))
			}
		}
	}
	token, full, err := h.state.Tokens().Create(auth.TokenCreateInput{
		Name:             body.Name,
		Permissions:      body.Permissions,
		HeadscaleUserIDs: body.HeadscaleUserIDs,
		ExpiresAt:        expiresAt,
	})
	if err != nil {
		return tokenFail(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"token":  full,
		"record": toTokenView(token, time.Now()),
	})
}

func (h *handlers) tokenDelete(c fiber.Ctx) error {
	id := c.Params("id")
	if err := h.state.Tokens().Delete(id); err != nil {
		return tokenFail(c, err)
	}
	return c.JSON(fiber.Map{"ok": true})
}

// auditEntry is one recorded AI tool call. Arguments and results are never
// logged, so pre-auth keys and policy text do not leak into the log.
type auditEntry struct {
	Time       string `json:"time"`
	TokenID    string `json:"token_id"`
	TokenName  string `json:"token_name"`
	Tool       string `json:"tool"`
	DryRun     bool   `json:"dry_run,omitempty"`
	OK         bool   `json:"ok"`
	Status     int    `json:"status,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

func (h *handlers) auditPath() string {
	return filepath.Join(h.cfg.StateDir, auditFileName)
}

func (h *handlers) recordAudit(entry auditEntry) {
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	data = append(data, '\n')
	h.auditMu.Lock()
	defer h.auditMu.Unlock()
	path := h.auditPath()
	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(data)) > auditMaxSize {
		_ = os.Rename(path, path+".1")
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = file.Write(data)
	_ = file.Close()
}

func (h *handlers) auditList(c fiber.Ctx) error {
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 500 {
			return fail(c, fiber.StatusBadRequest, "limit must be a number from 1 to 500")
		}
		limit = parsed
	}
	entries := []auditEntry{}
	file, err := os.Open(h.auditPath())
	if err == nil {
		defer file.Close()
		if info, statErr := file.Stat(); statErr == nil && info.Size() > 0 {
			size := info.Size()
			readSize := size
			if readSize > auditMaxRead {
				readSize = auditMaxRead
			}
			buf := make([]byte, readSize)
			if _, readErr := file.ReadAt(buf, size-readSize); readErr == nil || errors.Is(readErr, io.EOF) {
				if readSize < size {
					if cut := strings.IndexByte(string(buf), '\n'); cut >= 0 {
						buf = buf[cut+1:]
					}
				}
				lines := strings.Split(strings.TrimSpace(string(buf)), "\n")
				start := 0
				if len(lines) > limit {
					start = len(lines) - limit
				}
				for _, line := range lines[start:] {
					var entry auditEntry
					if json.Unmarshal([]byte(line), &entry) == nil {
						entries = append(entries, entry)
					}
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(c, fiber.StatusInternalServerError, err.Error())
	}
	return c.JSON(fiber.Map{"entries": entries})
}

// toolsManifest lists the tools this token may call.
func (h *handlers) toolsManifest(c fiber.Ctx) error {
	principal := principalOf(c)
	tools := make([]fiber.Map, 0, len(operations))
	for _, tool := range operations {
		if !operationAllowed(principal, tool) {
			continue
		}
		tools = append(tools, fiber.Map{
			"name":         tool.Name,
			"description":  tool.Description,
			"permission":   tool.Permission,
			"read_only":    tool.ReadOnly,
			"input_schema": tool.Schema,
		})
	}
	return c.JSON(fiber.Map{"tools": tools})
}

// callTool is the unified JSON entry: {"tool": "...", "arguments": {...}}.
func (h *handlers) callTool(c fiber.Ctx) error {
	var body struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	name := strings.TrimSpace(body.Tool)
	if name == "" {
		return fail(c, fiber.StatusBadRequest, "tool is required")
	}
	tool, ok := operationByName(name)
	if !ok {
		return fail(c, fiber.StatusBadRequest, "unknown tool "+strconv.Quote(name))
	}
	result, err := h.invokeOperation(principalOf(c), tool, body.Arguments)
	if err != nil {
		status, message := opErrorStatus(err)
		return c.Status(status).JSON(fiber.Map{"ok": false, "error": message})
	}
	return c.JSON(fiber.Map{"ok": true, "result": result})
}
