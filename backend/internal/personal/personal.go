// Package personal wires everything this personal fork adds to Nimbus: its
// routes and its workers. main.go only calls Register. See docs/PERSONAL.md.
package personal

import (
	"database/sql"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/handlers"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
)

// Deps is what the additions of this fork need from main
type Deps struct {
	Database *sql.DB
	V1       fiber.Router

	ServiceRepo        *repository.ServiceRepository
	HealthCheckService *services.HealthCheckService

	// ReadServices lets sessions in, and API tokens with read:services
	// (write:services for anything but a read)
	ReadServices fiber.Handler
	// LockDashboard refuses edits of a dashboard a config file manages
	LockDashboard fiber.Handler
}

// Register adds the fork's routes and starts its workers. It must
// run before the health monitor starts and before the 404 handler is
// added. The returned func stops what it started.
func Register(deps Deps) (stop func()) {
	// Per-service checks: type, interval, accepted status codes, maintenance
	checkRepo := repository.NewServiceCheckRepository(deps.Database)
	deps.HealthCheckService.SetCheckStore(checkRepo)
	checkHandler := handlers.NewServiceCheckHandler(checkRepo, deps.ServiceRepo)

	serviceRoutes := deps.V1.Group("/services", deps.ReadServices, deps.LockDashboard)
	serviceRoutes.Get("/checks", checkHandler.List)
	serviceRoutes.Put("/maintenance", checkHandler.SetMaintenanceAll)
	serviceRoutes.Get("/:id<guid>/checks", checkHandler.Get)
	serviceRoutes.Put("/:id<guid>/checks", checkHandler.Update)
	serviceRoutes.Put("/:id<guid>/maintenance", checkHandler.SetMaintenance)

	return func() {}
}
