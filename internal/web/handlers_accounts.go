package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
)

var errScopeLookup = errors.New("headscale user lookup failed")

type accountView struct {
	ID               string   `json:"id"`
	Username         string   `json:"username"`
	Role             string   `json:"role"`
	HeadscaleUserIDs []uint64 `json:"headscale_user_ids"`
	Disabled         bool     `json:"disabled"`
	Builtin          bool     `json:"builtin"`
	CreatedAt        int64    `json:"created_at"`
	UpdatedAt        int64    `json:"updated_at"`
}

func toAccountView(account auth.Account) accountView {
	ids := account.HeadscaleUserIDs
	if ids == nil {
		ids = []uint64{}
	}
	return accountView{
		ID:               account.ID,
		Username:         account.Username,
		Role:             account.Role,
		HeadscaleUserIDs: ids,
		Disabled:         account.Disabled,
		CreatedAt:        account.CreatedAt,
		UpdatedAt:        account.UpdatedAt,
	}
}

func (h *handlers) me(c fiber.Ctx) error {
	principal := principalOf(c)
	ids := principal.HeadscaleUserIDs
	if ids == nil {
		ids = []uint64{}
	}
	permissions := principal.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	return c.JSON(fiber.Map{
		"username":            principal.Username,
		"user_id":             principal.UserID,
		"role":                principal.Role,
		"permissions":         permissions,
		"headscale_user_ids":  ids,
		"all_headscale_users": principal.AllowsAllHeadscaleUsers(),
		"builtin":             principal.Builtin,
	})
}

func (h *handlers) accounts(c fiber.Ctx) error {
	store := h.state.Accounts()
	list := store.List()
	views := make([]accountView, 0, len(list)+1)
	views = append(views, accountView{
		ID:               "builtin",
		Username:         h.state.AdminUser(),
		Role:             auth.RoleAdmin,
		HeadscaleUserIDs: []uint64{},
		Builtin:          true,
	})
	for _, account := range list {
		views = append(views, toAccountView(account))
	}
	return c.JSON(fiber.Map{"accounts": views})
}

func accountFail(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, errScopeLookup):
		log.Printf("account scope lookup: %v", err)
		return fail(c, fiber.StatusBadGateway, errScopeLookup.Error())
	case errors.Is(err, auth.ErrAccountInvalid):
		return fail(c, fiber.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrAccountConflict):
		return fail(c, fiber.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrAccountNotFound):
		return fail(c, fiber.StatusNotFound, err.Error())
	default:
		return internalError(c, "account operation", err)
	}
}

// validateScopeUsers checks that every zone named by an operator account is a
// headscale user that currently exists.
func (h *handlers) validateScopeUsers(role string, ids []uint64) error {
	if role != auth.RoleOperator {
		return nil
	}
	users, err := h.hs.Users(context.Background())
	if err != nil {
		return fmt.Errorf("%w: %v", errScopeLookup, err)
	}
	known := make(map[uint64]bool, len(users))
	for _, user := range users {
		known[user.ID] = true
	}
	for _, id := range ids {
		if !known[id] {
			return fmt.Errorf("%w: headscale user %d does not exist", auth.ErrAccountInvalid, id)
		}
	}
	return nil
}

func (h *handlers) accountCreate(c fiber.Ctx) error {
	var body struct {
		Username         string   `json:"username"`
		Password         string   `json:"password"`
		Role             string   `json:"role"`
		HeadscaleUserIDs []uint64 `json:"headscale_user_ids"`
		Disabled         bool     `json:"disabled"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if strings.EqualFold(strings.TrimSpace(body.Username), h.state.AdminUser()) {
		return fail(c, fiber.StatusConflict, fmt.Sprintf("the username %q belongs to the built-in administrator", body.Username))
	}
	if err := h.validateScopeUsers(body.Role, body.HeadscaleUserIDs); err != nil {
		return accountFail(c, err)
	}
	account, err := h.state.Accounts().Create(auth.CreateInput{
		Username:         body.Username,
		Password:         body.Password,
		Role:             body.Role,
		HeadscaleUserIDs: body.HeadscaleUserIDs,
		Disabled:         body.Disabled,
	})
	if err != nil {
		return accountFail(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(toAccountView(account))
}

func (h *handlers) accountUpdate(c fiber.Ctx) error {
	id := c.Params("id")
	if id == "builtin" {
		return fail(c, fiber.StatusBadRequest, "the built-in administrator is changed in Settings or My account")
	}
	var body struct {
		Username         *string   `json:"username"`
		Password         *string   `json:"password"`
		Role             *string   `json:"role"`
		HeadscaleUserIDs *[]uint64 `json:"headscale_user_ids"`
		Disabled         *bool     `json:"disabled"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	if body.Password != nil && *body.Password == "" {
		body.Password = nil
	}
	if body.Username != nil && strings.EqualFold(strings.TrimSpace(*body.Username), h.state.AdminUser()) {
		return fail(c, fiber.StatusConflict, fmt.Sprintf("the username %q belongs to the built-in administrator", *body.Username))
	}
	current, found := h.state.Accounts().ByID(id)
	if !found {
		return fail(c, fiber.StatusNotFound, auth.ErrAccountNotFound.Error())
	}
	principal := principalOf(c)
	if principal.UserID == id {
		if body.Disabled != nil && *body.Disabled {
			return fail(c, fiber.StatusBadRequest, "you cannot disable your own account")
		}
		if body.Role != nil && *body.Role != principal.Role {
			return fail(c, fiber.StatusBadRequest, "you cannot change your own role")
		}
	}
	effectiveRole := current.Role
	if body.Role != nil {
		effectiveRole = *body.Role
	}
	if body.HeadscaleUserIDs != nil || effectiveRole != current.Role {
		scope := current.HeadscaleUserIDs
		if body.HeadscaleUserIDs != nil {
			scope = *body.HeadscaleUserIDs
		}
		if err := h.validateScopeUsers(effectiveRole, scope); err != nil {
			return accountFail(c, err)
		}
	}
	account, err := h.state.Accounts().Update(id, auth.UpdateInput{
		Username:         body.Username,
		Password:         body.Password,
		Role:             body.Role,
		HeadscaleUserIDs: body.HeadscaleUserIDs,
		Disabled:         body.Disabled,
	})
	if err != nil {
		return accountFail(c, err)
	}
	return c.JSON(toAccountView(account))
}

func (h *handlers) accountDelete(c fiber.Ctx) error {
	id := c.Params("id")
	if id == "builtin" {
		return fail(c, fiber.StatusBadRequest, "the built-in administrator cannot be deleted")
	}
	if principal := principalOf(c); principal.UserID == id {
		return fail(c, fiber.StatusBadRequest, "you cannot delete your own account")
	}
	if err := h.state.Accounts().Delete(id); err != nil {
		return accountFail(c, err)
	}
	return c.JSON(fiber.Map{"ok": true})
}

// changeOwnPassword replaces the signed-in account's password after proving
// the current one. A managed account's session version advances, ending every
// cookie it held; the built-in administrator's password change rotates the
// session key and signs every account out.
func (h *handlers) changeOwnPassword(c fiber.Ctx) error {
	if principalOf(c).Role == auth.RoleToken {
		return fail(c, fiber.StatusForbidden, "this endpoint requires a signed-in session")
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := c.Bind().Body(&body); err != nil {
		return fail(c, fiber.StatusBadRequest, "invalid request body")
	}
	principal := principalOf(c)
	if principal.Builtin {
		if err := h.state.ChangePassword(body.Current, body.New); err != nil {
			return fail(c, fiber.StatusBadRequest, err.Error())
		}
	} else {
		account, found := h.state.Accounts().ByID(principal.UserID)
		if !found {
			return fail(c, fiber.StatusUnauthorized, "account not found")
		}
		if !account.Verify(body.Current) {
			return fail(c, fiber.StatusBadRequest, "the current password is incorrect")
		}
		if body.New == body.Current {
			return fail(c, fiber.StatusBadRequest, "the new password must differ from the current one")
		}
		password := body.New
		if _, err := h.state.Accounts().Update(account.ID, auth.UpdateInput{Password: &password}); err != nil {
			return accountFail(c, err)
		}
	}
	h.clearSession(c)
	return c.JSON(fiber.Map{"ok": true})
}
