package handlers

import (
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/utils"
)

// Personal fork (docs/PERSONAL.md): tags, subgroups, release tracking,
// integration actions and the LAN guest session. Check settings are in
// service_check_handler.go.

// ServiceTagHandler serves the tags of services
type ServiceTagHandler struct {
	tags     *repository.ServiceTagRepository
	services repository.ServiceRepositoryInterface
	scope    *BoardScope
}

func NewServiceTagHandler(tags *repository.ServiceTagRepository, services repository.ServiceRepositoryInterface, scope *BoardScope) *ServiceTagHandler {
	return &ServiceTagHandler{tags: tags, services: services, scope: scope}
}

// List returns the tags of the caller's services, by service ID
func (h *ServiceTagHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	scope, err := h.scope.of(c, userID)
	if err != nil {
		return serviceError(c, err, "retrieve tags", boardNotFound)
	}
	tags, err := h.tags.ListByUserID(c.Context(), scope.OwnerID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve tags"})
	}
	for serviceID := range tags {
		if !scope.has(serviceID) {
			delete(tags, serviceID)
		}
	}
	return c.JSON(tags)
}

// Set replaces the tags of one service
func (h *ServiceTagHandler) Set(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	var req struct {
		Tags []string `json:"tags"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	tags, err := models.NormalizeTags(req.Tags)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.tags.Set(c.Context(), service.ID, tags); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save tags"})
	}
	return c.JSON(fiber.Map{"service_id": service.ID, "tags": tags})
}

// GroupParentHandler serves which group sits under which
type GroupParentHandler struct {
	parents *repository.GroupParentRepository
	groups  *repository.GroupRepository
	scope   *BoardScope
}

func NewGroupParentHandler(parents *repository.GroupParentRepository, groups *repository.GroupRepository, scope *BoardScope) *GroupParentHandler {
	return &GroupParentHandler{parents: parents, groups: groups, scope: scope}
}

// List returns the parent of each of the caller's groups that has one
func (h *GroupParentHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	scope, err := h.scope.of(c, userID)
	if err != nil {
		return serviceError(c, err, "retrieve group parents", boardNotFound)
	}
	parents, err := h.parents.ListByUserID(c.Context(), scope.OwnerID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve group parents"})
	}
	for groupID := range parents {
		if !scope.has(groupID) {
			delete(parents, groupID)
		}
	}
	return c.JSON(parents)
}

// Set puts a group under another one, or makes it top-level again with an
// empty parent. Groups nest one level deep, on one board.
func (h *GroupParentHandler) Set(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	groupID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return jsonError(c, err)
	}
	var req struct {
		ParentID string `json:"parent_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	bad := func(message string) error {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": message})
	}

	group, err := h.groups.GetByID(c.Context(), groupID)
	if err != nil || group.UserID != userID {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Group not found"})
	}
	if req.ParentID != "" {
		if req.ParentID == groupID {
			return bad("A group can't be its own parent")
		}
		parent, err := h.groups.GetByID(c.Context(), req.ParentID)
		if err != nil || parent.UserID != userID {
			return bad("The parent group was not found")
		}
		if parent.BoardID != group.BoardID {
			return bad("The parent group is on another board")
		}
		parents, err := h.parents.ListByUserID(c.Context(), userID)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve group parents"})
		}
		if _, nested := parents[req.ParentID]; nested {
			return bad("Groups nest one level deep: the parent is itself inside a group")
		}
		for _, parentID := range parents {
			if parentID == groupID {
				return bad("Groups nest one level deep: this group has groups inside it")
			}
		}
	}
	if err := h.parents.Set(c.Context(), groupID, req.ParentID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save the group parent"})
	}
	return c.JSON(fiber.Map{"group_id": groupID, "parent_id": req.ParentID})
}

// maxGroupLayoutBytes bounds a layout document. A tab with a few hundred
// tiles and some notes stays well under it.
const maxGroupLayoutBytes = 256 * 1024

// GroupLayoutHandler serves the free layout of tabs: the width of each
// section and the place of each tile, as one JSON document per group that
// only the dashboard reads
type GroupLayoutHandler struct {
	layouts *repository.GroupLayoutRepository
	groups  *repository.GroupRepository
	scope   *BoardScope
}

func NewGroupLayoutHandler(layouts *repository.GroupLayoutRepository, groups *repository.GroupRepository, scope *BoardScope) *GroupLayoutHandler {
	return &GroupLayoutHandler{layouts: layouts, groups: groups, scope: scope}
}

// List returns the layout of each of the caller's groups that has one
func (h *GroupLayoutHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	scope, err := h.scope.of(c, userID)
	if err != nil {
		return serviceError(c, err, "retrieve group layouts", boardNotFound)
	}
	layouts, err := h.layouts.ListByUserID(c.Context(), scope.OwnerID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve group layouts"})
	}
	out := make(map[string]json.RawMessage, len(layouts))
	for groupID, layout := range layouts {
		// A stored document that no longer parses is left out: the tab
		// falls back to the standard grid
		if scope.has(groupID) && json.Valid([]byte(layout)) {
			out[groupID] = json.RawMessage(layout)
		}
	}
	return c.JSON(out)
}

// owned answers 404 unless the group in the path is the caller's
func (h *GroupLayoutHandler) owned(c *fiber.Ctx) (string, error) {
	userID, err := RequireUserID(c)
	if err != nil {
		return "", jsonError(c, err)
	}
	groupID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return "", jsonError(c, err)
	}
	group, err := h.groups.GetByID(c.Context(), groupID)
	if err != nil || group.UserID != userID {
		return "", c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Group not found"})
	}
	return groupID, nil
}

// Set saves the layout of a group. The body is the document: a JSON object.
func (h *GroupLayoutHandler) Set(c *fiber.Ctx) error {
	groupID, err := h.owned(c)
	if groupID == "" {
		return err
	}
	body := c.Body()
	if len(body) > maxGroupLayoutBytes {
		return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "The layout is too large"})
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(body, &document); err != nil || document == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "The layout must be a JSON object"})
	}
	if err := h.layouts.Set(c.Context(), groupID, string(body)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save the group layout"})
	}
	return c.JSON(fiber.Map{"group_id": groupID})
}

// Delete removes the layout of a group
func (h *GroupLayoutHandler) Delete(c *fiber.Ctx) error {
	groupID, err := h.owned(c)
	if groupID == "" {
		return err
	}
	if err := h.layouts.Delete(c.Context(), groupID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete the group layout"})
	}
	return c.JSON(fiber.Map{"group_id": groupID})
}

// ServiceReleaseHandler serves the repository a service tracks and the
// newest release seen there
type ServiceReleaseHandler struct {
	releases *repository.ServiceReleaseRepository
	services repository.ServiceRepositoryInterface
	checker  *services.ReleaseChecker
	scope    *BoardScope
}

func NewServiceReleaseHandler(releases *repository.ServiceReleaseRepository, serviceRepo repository.ServiceRepositoryInterface, checker *services.ReleaseChecker, scope *BoardScope) *ServiceReleaseHandler {
	return &ServiceReleaseHandler{releases: releases, services: serviceRepo, checker: checker, scope: scope}
}

// List returns the releases of the caller's services that track a repository
func (h *ServiceReleaseHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	scope, err := h.scope.of(c, userID)
	if err != nil {
		return serviceError(c, err, "retrieve releases", boardNotFound)
	}
	all, err := h.releases.ListByUserID(c.Context(), scope.OwnerID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve releases"})
	}
	releases := make([]models.ServiceRelease, 0, len(all))
	for _, release := range all {
		if !scope.has(release.ServiceID) {
			continue
		}
		if scope.Viewer {
			// Why a lookup failed is the owner's to read
			release.LastError = ""
		}
		releases = append(releases, release)
	}
	return c.JSON(releases)
}

func (h *ServiceReleaseHandler) respond(c *fiber.Ctx, serviceID string) error {
	release, err := h.releases.Get(c.Context(), serviceID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve release"})
	}
	if release == nil {
		release = &models.ServiceRelease{ServiceID: serviceID}
	}
	return c.JSON(release)
}

// SetRepo makes a service track a GitHub repository, or none with an empty
// one, and looks at it right away
func (h *ServiceReleaseHandler) SetRepo(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	var req struct {
		Repo string `json:"repo"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	repo, err := models.NormalizeGitHubRepo(req.Repo)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.releases.SetRepo(c.Context(), service.ID, repo); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save the repository"})
	}
	if repo != "" && h.checker != nil {
		// UserContext: outgoing requests must not hold on to fasthttp's recycled RequestCtx
		h.checker.Check(c.UserContext(), service.ID, repo)
	}
	return h.respond(c, service.ID)
}

// MarkSeen acknowledges the newest release of a service
func (h *ServiceReleaseHandler) MarkSeen(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	if err := h.releases.MarkSeen(c.Context(), service.ID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to acknowledge the release"})
	}
	return h.respond(c, service.ID)
}

// IntegrationActionHandler runs the actions of integrations
type IntegrationActionHandler struct {
	service *services.IntegrationService
}

func NewIntegrationActionHandler(service *services.IntegrationService) *IntegrationActionHandler {
	return &IntegrationActionHandler{service: service}
}

// Run runs one action of one of the caller's integrations
func (h *IntegrationActionHandler) Run(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	// UserContext: outgoing requests must not hold on to fasthttp's recycled RequestCtx
	message, err := h.service.RunAction(c.UserContext(), c.Params("id"), userID, c.Params("action"))
	if err != nil {
		return integrationError(c, err, "run the action")
	}
	return c.JSON(fiber.Map{"message": message})
}

// lanGuestSession is how long a guest session lasts. The browser asks for a
// new one by itself, so it can be short.
const lanGuestSession = 24 * time.Hour

// LANGuestHandler lets a browser on the home network in as a read-only guest
type LANGuestHandler struct {
	guest  *services.LANGuest // nil: the feature is off
	users  *repository.UserRepository
	auth   *services.AuthService
	boards *services.BoardService
	cookie utils.CookieConfig
}

func NewLANGuestHandler(guest *services.LANGuest, users *repository.UserRepository, auth *services.AuthService, boards *services.BoardService) *LANGuestHandler {
	return &LANGuestHandler{guest: guest, users: users, auth: auth, boards: boards, cookie: utils.GetCookieConfig()}
}

func (h *LANGuestHandler) allowed(c *fiber.Ctx) bool {
	return h.guest != nil && h.guest.Allowed(h.guest.ClientIP(c.IP(), c.Get(fiber.HeaderXForwardedFor)))
}

// Status tells the login page whether this browser would be let in as a guest
func (h *LANGuestHandler) Status(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"available": h.allowed(c)})
}

// Login starts a guest session for a browser on the home network. The
// answer names the page to open: the first board shared with everyone.
func (h *LANGuestHandler) Login(c *fiber.Ctx) error {
	// Only the login page may ask. This request needs no secret, so another
	// site could otherwise make a browser at home send it (a form, a no-cors
	// fetch) and swap the session it had for a guest one. Neither of those
	// can send JSON.
	if !strings.HasPrefix(strings.ToLower(c.Get(fiber.HeaderContentType)), fiber.MIMEApplicationJSON) ||
		strings.EqualFold(c.Get("Sec-Fetch-Site"), "cross-site") {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Guest access is only started from the login page"})
	}
	if !h.allowed(c) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Guest access is not available from here"})
	}
	user, err := h.users.GetByEmail(h.guest.Email)
	if err != nil {
		log.Printf("LAN guest: the account %s was not found", h.guest.Email)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "The guest account does not exist"})
	}
	if user.Role == "admin" {
		log.Printf("LAN guest: %s is an admin; guests are never signed in as one", h.guest.Email)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "The guest account must not be an admin"})
	}
	token, err := h.auth.GenerateTokenWithExpiration(user.ID, user.Email, models.SessionRoleGuest, lanGuestSession)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate token"})
	}
	// A session cookie: gone when the browser closes
	c.Cookie(utils.NewAuthCookie(token, 0, h.cookie))

	redirect := "/dashboard"
	if boards, err := h.boards.List(c.Context(), user.ID); err == nil {
		for _, board := range boards {
			if board.IsShared && board.UserID != user.ID {
				redirect = "/board/" + board.Slug
				break
			}
		}
	}
	return c.JSON(fiber.Map{"user": user.ToResponse(), "redirect": redirect})
}
