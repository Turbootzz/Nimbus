package handlers

import (
	"encoding/json"
	"errors"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
)

// DashboardChangesHandler shows a user what AI assistants changed on their
// dashboard, and undoes it. Assistants themselves use the MCP tools.
type DashboardChangesHandler struct {
	editor *services.DashboardEditor
}

func NewDashboardChangesHandler(editor *services.DashboardEditor) *DashboardChangesHandler {
	return &DashboardChangesHandler{editor: editor}
}

// List returns the changes that can still be undone, newest first
func (h *DashboardChangesHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}
	changes, err := h.editor.Changes(c.Context(), userID)
	if err != nil {
		return serviceError(c, err, "list changes", nil)
	}
	return c.JSON(changes)
}

// Undo puts back what a change did, Redo does it again. When that would
// overwrite newer edits they answer 409 with the conflicts in details and do
// nothing;
// {"force": true} overwrites them.
func (h *DashboardChangesHandler) Undo(c *fiber.Ctx) error { return h.revert(c, false) }

func (h *DashboardChangesHandler) Redo(c *fiber.Ctx) error { return h.revert(c, true) }

func (h *DashboardChangesHandler) revert(c *fiber.Ctx, redo bool) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}
	id, err := RequireUUIDParam(c, "id")
	if err != nil {
		return err
	}
	// A form posted from another site is not JSON
	var req struct {
		Force bool `json:"force"`
	}
	if !c.Is("json") || json.Unmarshal(c.Body(), &req) != nil {
		return BadRequest(c, "Invalid request body")
	}

	conflict := func(message, code string) error {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": message, "code": code})
	}
	change, conflicts, err := h.editor.Revert(c.Context(), userID, id, redo, req.Force)
	switch {
	case errors.Is(err, services.ErrConfigLocked):
		return conflict(middleware.ConfigReadOnlyMessage, "config_read_only")
	case errors.Is(err, repository.ErrActionState):
		return conflict("This was done already", "already_done")
	case errors.Is(err, repository.ErrDashboardChanged):
		return conflict("The dashboard was edited at the same moment. Try again.", "try_again")
	case errors.Is(err, repository.ErrActionNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Change not found", "code": "not_found"})
	case err != nil:
		return serviceError(c, err, "undo the change", nil)
	case len(conflicts) > 0:
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Newer edits are in the way", "code": "conflicts", "details": conflicts,
		})
	}
	return c.JSON(change)
}
