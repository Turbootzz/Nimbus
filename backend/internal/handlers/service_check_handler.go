package handlers

import (
	"database/sql"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
)

// ServiceCheckHandler serves how each service is checked: check type,
// interval, accepted status codes and maintenance (personal fork)
type ServiceCheckHandler struct {
	checks   *repository.ServiceCheckRepository
	services repository.ServiceRepositoryInterface
	scope    *BoardScope
}

func NewServiceCheckHandler(checks *repository.ServiceCheckRepository, services repository.ServiceRepositoryInterface, scope *BoardScope) *ServiceCheckHandler {
	return &ServiceCheckHandler{checks: checks, services: services, scope: scope}
}

// ownService returns the service in :id when it belongs to the caller.
// Shared with the other personal handlers that hang data on a service.
func ownService(c *fiber.Ctx, services repository.ServiceRepositoryInterface) (*models.Service, error) {
	userID, err := RequireUserID(c)
	if err != nil {
		return nil, err
	}
	serviceID, err := RequireUUIDParam(c, "id")
	if err != nil {
		return nil, err
	}
	service, err := services.GetByID(c.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fiber.NewError(fiber.StatusNotFound, "Service not found")
		}
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to retrieve service")
	}
	if service.UserID != userID {
		// The same answer as for a service that does not exist
		return nil, fiber.NewError(fiber.StatusNotFound, "Service not found")
	}
	return service, nil
}

// jsonError answers a fiber.Error from a helper as {"error": ...}, like
// the rest of the API
func jsonError(c *fiber.Ctx, err error) error {
	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		return c.Status(fiberErr.Code).JSON(fiber.Map{"error": fiberErr.Message})
	}
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Internal error"})
}

// List returns the checks of the caller's services that have one. With
// ?board=<id> of a board someone else shares: those of the services on it,
// with what the tiles show (maintenance, certificate) and not how they are
// checked.
func (h *ServiceCheckHandler) List(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	scope, err := h.scope.of(c, userID)
	if err != nil {
		return serviceError(c, err, "retrieve checks", boardNotFound)
	}
	all, err := h.checks.ListByUserID(c.Context(), scope.OwnerID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve checks"})
	}
	checks := make([]models.ServiceCheck, 0, len(all))
	for _, check := range all {
		if !scope.has(check.ServiceID) {
			continue
		}
		if scope.Viewer {
			check = models.ServiceCheck{
				ServiceID:        check.ServiceID,
				CheckType:        models.CheckTypeHTTP,
				MaintenanceUntil: check.MaintenanceUntil,
				CertExpiresAt:    check.CertExpiresAt,
				LastCheckedAt:    check.LastCheckedAt,
			}
		}
		checks = append(checks, check)
	}
	return c.JSON(checks)
}

// Get returns the check of one service; the defaults when it has none
func (h *ServiceCheckHandler) Get(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	return h.respond(c, service.ID)
}

func (h *ServiceCheckHandler) respond(c *fiber.Ctx, serviceID string) error {
	check, err := h.checks.Get(c.Context(), serviceID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to retrieve check"})
	}
	if check == nil {
		check = models.DefaultServiceCheck(serviceID)
	}
	return c.JSON(check)
}

// Update sets how one service is checked
func (h *ServiceCheckHandler) Update(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	var req models.ServiceCheckRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}
	if err := req.Normalize(); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.checks.SaveSettings(c.Context(), service.ID, req); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save check"})
	}
	return h.respond(c, service.ID)
}

// maintenanceRequest asks for a pause of the periodic checks; 0 ends it
type maintenanceRequest struct {
	Minutes int `json:"minutes"`
}

// maintenanceUntil reads the body: nil ends the maintenance
func maintenanceUntil(c *fiber.Ctx) (*time.Time, error) {
	var req maintenanceRequest
	if err := c.BodyParser(&req); err != nil {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}
	if req.Minutes < 0 || req.Minutes > models.MaxMaintenanceMinutes {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Maintenance lasts 1 minute to 7 days; 0 ends it")
	}
	if req.Minutes == 0 {
		return nil, nil
	}
	until := time.Now().Add(time.Duration(req.Minutes) * time.Minute)
	return &until, nil
}

// SetMaintenance pauses or resumes the periodic checks of one service
func (h *ServiceCheckHandler) SetMaintenance(c *fiber.Ctx) error {
	service, err := ownService(c, h.services)
	if err != nil {
		return jsonError(c, err)
	}
	until, err := maintenanceUntil(c)
	if err != nil {
		return jsonError(c, err)
	}
	if err := h.checks.SetMaintenance(c.Context(), service.ID, until); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to set maintenance"})
	}
	return h.respond(c, service.ID)
}

// SetMaintenanceAll pauses or resumes the periodic checks of all of the
// caller's services
func (h *ServiceCheckHandler) SetMaintenanceAll(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return jsonError(c, err)
	}
	until, err := maintenanceUntil(c)
	if err != nil {
		return jsonError(c, err)
	}
	services, err := h.checks.SetMaintenanceForUser(c.Context(), userID, until)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to set maintenance"})
	}
	return c.JSON(fiber.Map{"services": services, "maintenance_until": until})
}
