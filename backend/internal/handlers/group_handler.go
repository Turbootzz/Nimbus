package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
)

type GroupHandler struct {
	groupRepo *repository.GroupRepository
	boards    *services.BoardService // nil: one dashboard per user
}

// SetBoards makes the handler board-aware: the list takes ?board=, and a
// group can be created on another board of the user
func (h *GroupHandler) SetBoards(boards *services.BoardService) {
	h.boards = boards
}

func NewGroupHandler(groupRepo *repository.GroupRepository) *GroupHandler {
	return &GroupHandler{
		groupRepo: groupRepo,
	}
}

// CreateGroup handles group creation
func (h *GroupHandler) CreateGroup(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	var req models.GroupCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	group, err := services.NewGroupFromRequest(&req)
	if err != nil {
		return serviceError(c, err, "create group", nil)
	}
	board, err := h.boards.ResolveOwned(c.Context(), userID, req.BoardID)
	if err != nil {
		return serviceError(c, err, "create group", boardNotFound)
	}
	group.UserID = userID
	group.BoardID = board.ID()

	if err := h.groupRepo.Create(c.Context(), group); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create group",
		})
	}

	return c.Status(fiber.StatusCreated).JSON(group.ToResponse())
}

// GetGroups retrieves the groups of one board: ?board=<id>, or the user's
// default board
func (h *GroupHandler) GetGroups(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}
	board, err := requestBoard(c, h.boards, userID)
	if err != nil {
		return serviceError(c, err, "retrieve groups", boardNotFound)
	}

	// Ensure default group exists; a viewer of someone's board creates nothing
	if board.CanEdit {
		if _, err = h.groupRepo.EnsureDefaultGroupOn(c.Context(), userID, board.ID()); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to ensure default group",
			})
		}
	}

	var groups []*models.Group
	if board.Board == nil {
		groups, err = h.groupRepo.GetAllByUserID(c.Context(), userID)
	} else {
		groups, err = h.groupRepo.GetAllByBoardID(c.Context(), board.Board.ID)
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to retrieve groups",
		})
	}

	response := make([]models.GroupResponse, 0, len(groups))
	for _, group := range groups {
		response = append(response, group.ToResponse())
	}

	return c.JSON(response)
}

// GetGroup retrieves a single group by ID
func (h *GroupHandler) GetGroup(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	groupID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return err
	}

	group, err := h.groupRepo.GetByID(c.Context(), groupID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Group not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to retrieve group",
		})
	}

	if group.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Access denied",
		})
	}

	return c.JSON(group.ToResponse())
}

// UpdateGroup handles group updates (name, color, monitoring and tile style)
func (h *GroupHandler) UpdateGroup(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	groupID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return err
	}

	var req models.GroupUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get existing group
	existingGroup, err := h.groupRepo.GetByID(c.Context(), groupID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Group not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to retrieve group",
		})
	}

	if existingGroup.UserID != userID {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Access denied",
		})
	}

	// Validate and apply name if provided
	if req.Name != "" {
		if len(req.Name) > models.MaxGroupNameLen {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("Name must be %d characters or less", models.MaxGroupNameLen),
			})
		}
		existingGroup.Name = req.Name
	}

	// Validate and apply color if provided
	if req.Color != "" {
		if !models.IsValidHexColor(req.Color) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid color format. Must be hex format #RRGGBB",
			})
		}
		existingGroup.Color = req.Color
	}

	// Validate and apply tile style if provided
	if req.TileStyle != "" {
		if !models.IsValidTileStyle(req.TileStyle) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid tile style. Must be cards or chips",
			})
		}
		existingGroup.TileStyle = req.TileStyle
	}

	// Update monitoring_enabled if provided
	if req.MonitoringEnabled != nil {
		existingGroup.MonitoringEnabled = *req.MonitoringEnabled
	}

	existingGroup.UpdatedAt = time.Now()

	if err := h.groupRepo.Update(c.Context(), existingGroup); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update group",
		})
	}

	return c.JSON(existingGroup.ToResponse())
}

// DeleteGroup handles group deletion (default group cannot be deleted)
// Query param: delete_services=true to also delete all services in the group
func (h *GroupHandler) DeleteGroup(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	groupID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return err
	}

	// Check if services should be deleted with the group
	deleteServices := c.Query("delete_services") == "true"

	if err := h.groupRepo.Delete(c.Context(), groupID, userID, deleteServices); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Group not found or access denied",
			})
		}
		if errors.Is(err, repository.ErrCannotDeleteDefaultGroup) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot delete default group",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete group",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Group deleted successfully",
	})
}

// ReorderGroups handles bulk position updates for groups
func (h *GroupHandler) ReorderGroups(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	var req models.GroupReorderRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if len(req.Groups) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "At least one group position is required",
		})
	}

	// Get group count for bounds validation (efficient COUNT query)
	groupCount, err := h.groupRepo.CountByUserID(c.Context(), userID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch groups",
		})
	}

	positions := make(map[string]int)
	for _, gp := range req.Groups {
		if gp.ID == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Group ID cannot be empty",
			})
		}
		// Reject non-UUID group IDs before they reach SQL.
		id, err := uuid.Parse(gp.ID)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Group ID must be a UUID",
			})
		}
		if gp.Position < 0 || gp.Position >= groupCount {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("Position must be between 0 and %d", groupCount-1),
			})
		}
		positions[id.String()] = gp.Position // as Postgres writes it: Parse also takes urn:uuid:
	}

	if err := h.groupRepo.UpdatePositions(c.Context(), userID, positions); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "One or more groups not found or access denied",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update group positions",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Group positions updated successfully",
	})
}
