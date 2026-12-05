package handlers

import (
	"context"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/services"
)

// Personal fork (docs/PERSONAL.md): the lists of the personal handlers
// follow the board on screen. Without ?board they are about the caller's
// own services and groups. With ?board=<id> of a board someone else shares
// they are about what is on that board, so its marks, tags and nesting
// show to whoever looks at it, a LAN guest included.

// BoardScope works out whose data a list request is about
type BoardScope struct {
	boards   *services.BoardService
	services interface {
		GetAllByBoardID(ctx context.Context, boardID string) ([]*models.Service, error)
	}
	groups interface {
		GetAllByBoardID(ctx context.Context, boardID string) ([]*models.Group, error)
	}
}

func NewBoardScope(boards *services.BoardService, serviceRepo interface {
	GetAllByBoardID(ctx context.Context, boardID string) ([]*models.Service, error)
}, groupRepo interface {
	GetAllByBoardID(ctx context.Context, boardID string) ([]*models.Group, error)
}) *BoardScope {
	return &BoardScope{boards: boards, services: serviceRepo, groups: groupRepo}
}

// listScope is whose data one request lists
type listScope struct {
	// OwnerID owns the data: the caller, or the owner of the shared board
	OwnerID string
	// Viewer: the caller looks at someone else's board, and gets what is
	// on it without its settings
	Viewer bool
	on     map[string]bool // Viewer: the services and groups on the board
}

// has reports whether a service or group is part of the list
func (s listScope) has(id string) bool {
	return !s.Viewer || s.on[id]
}

// of resolves the scope of a request. A board the caller may not see is
// repository.ErrBoardNotFound, like everywhere else.
func (b *BoardScope) of(c *fiber.Ctx, userID string) (listScope, error) {
	own := listScope{OwnerID: userID}
	if b == nil || b.boards == nil || c.Query("board") == "" {
		return own, nil
	}
	access, err := requestBoard(c, b.boards, userID)
	if err != nil {
		return own, err
	}
	if access.CanEdit || access.Board == nil {
		return own, nil
	}
	scope := listScope{OwnerID: access.Board.UserID, Viewer: true, on: map[string]bool{}}
	boardServices, err := b.services.GetAllByBoardID(c.Context(), access.Board.ID)
	if err != nil {
		return own, err
	}
	for _, service := range boardServices {
		scope.on[service.ID] = true
	}
	boardGroups, err := b.groups.GetAllByBoardID(c.Context(), access.Board.ID)
	if err != nil {
		return own, err
	}
	for _, group := range boardGroups {
		scope.on[group.ID] = true
	}
	return scope, nil
}
