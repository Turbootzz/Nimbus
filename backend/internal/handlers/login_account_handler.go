package handlers

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/repository"
)

// Personal fork (docs/PERSONAL.md).

const maxLoginAccountsBytes = 256 * 1024

// LoginAccountHandler serves the accounts the caller signs in to their
// services with: a label, an email and a color each, and which service
// uses which, as one JSON document that the dashboard and the MCP tools
// read. It is always the caller's own: whoever looks at a board somebody
// shares, a LAN guest included, never gets the emails of its owner.
type LoginAccountHandler struct {
	accounts *repository.LoginAccountRepository
}

func NewLoginAccountHandler(accounts *repository.LoginAccountRepository) *LoginAccountHandler {
	return &LoginAccountHandler{accounts: accounts}
}

// Get returns the document of the caller; an empty object when there is
// none, or when what is stored no longer parses
func (h *LoginAccountHandler) Get(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	document, err := h.accounts.Get(c.Context(), userID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve the login accounts"})
	}
	if document == "" || !json.Valid([]byte(document)) {
		return c.JSON(fiber.Map{})
	}
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	return c.SendString(document)
}

// Set saves the document of the caller. The body is the document: a JSON object.
func (h *LoginAccountHandler) Set(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	body := c.Body()
	if len(body) > maxLoginAccountsBytes {
		return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "The list of accounts is too large"})
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(body, &document); err != nil || document == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "The accounts must be a JSON object"})
	}
	if err := h.accounts.Set(c.Context(), userID, string(body)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save the login accounts"})
	}
	return c.JSON(fiber.Map{"saved": true})
}
