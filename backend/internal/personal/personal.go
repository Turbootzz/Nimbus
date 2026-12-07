// Package personal wires everything this personal fork adds to Nimbus: its
// routes and its workers. main.go only calls Register. See docs/PERSONAL.md.
package personal

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/handlers"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/workers"
)

// Deps is what the additions of this fork need from main
type Deps struct {
	Database *sql.DB
	V1       fiber.Router

	ServiceRepo        *repository.ServiceRepository
	GroupRepo          *repository.GroupRepository
	UserRepo           *repository.UserRepository
	HealthCheckService *services.HealthCheckService
	IntegrationService *services.IntegrationService
	AuthService        *services.AuthService
	BoardService       *services.BoardService

	// ReadServices lets sessions in, and API tokens with read:services
	// (write:services for anything but a read)
	ReadServices fiber.Handler
	// SessionAuth and SessionOnly together let only sessions in
	SessionAuth fiber.Handler
	SessionOnly fiber.Handler
	// LockDashboard refuses edits of a dashboard a config file manages
	LockDashboard fiber.Handler
}

const (
	releaseWorkerInterval  = time.Hour
	raindropWorkerInterval = 6 * time.Hour
)

// Register adds the fork's routes and starts its workers. It must run
// before the health monitor starts and before the 404 handler is added.
// The returned func stops what it started.
func Register(deps Deps) (stop func()) {
	// Per-service checks: type, interval, accepted status codes, maintenance
	checkRepo := repository.NewServiceCheckRepository(deps.Database)
	deps.HealthCheckService.SetCheckStore(checkRepo)
	// The lists follow the board on screen, also one somebody else shares
	scope := handlers.NewBoardScope(deps.BoardService, deps.ServiceRepo, deps.GroupRepo)
	checkHandler := handlers.NewServiceCheckHandler(checkRepo, deps.ServiceRepo, scope)

	// Tags, and the GitHub release of the app behind a service
	tagHandler := handlers.NewServiceTagHandler(repository.NewServiceTagRepository(deps.Database), deps.ServiceRepo, scope)
	releaseRepo := repository.NewServiceReleaseRepository(deps.Database)
	releaseChecker := services.NewReleaseChecker(releaseRepo)
	releaseHandler := handlers.NewServiceReleaseHandler(releaseRepo, deps.ServiceRepo, releaseChecker, scope)

	serviceRoutes := deps.V1.Group("/services", deps.ReadServices, deps.LockDashboard)
	serviceRoutes.Get("/checks", checkHandler.List)
	serviceRoutes.Put("/maintenance", checkHandler.SetMaintenanceAll)
	serviceRoutes.Get("/tags", tagHandler.List)
	serviceRoutes.Get("/releases", releaseHandler.List)
	serviceRoutes.Get("/:id<guid>/checks", checkHandler.Get)
	serviceRoutes.Put("/:id<guid>/checks", checkHandler.Update)
	serviceRoutes.Put("/:id<guid>/maintenance", checkHandler.SetMaintenance)
	serviceRoutes.Put("/:id<guid>/tags", tagHandler.Set)
	serviceRoutes.Put("/:id<guid>/release", releaseHandler.SetRepo)
	serviceRoutes.Post("/:id<guid>/release/seen", releaseHandler.MarkSeen)

	// Groups inside groups
	parentHandler := handlers.NewGroupParentHandler(repository.NewGroupParentRepository(deps.Database), deps.GroupRepo, scope)
	groupRoutes := deps.V1.Group("/groups", deps.ReadServices, deps.LockDashboard)
	groupRoutes.Get("/parents", parentHandler.List)
	groupRoutes.Put("/:id<guid>/parent", parentHandler.Set)

	// The free layout of a tab
	layoutHandler := handlers.NewGroupLayoutHandler(repository.NewGroupLayoutRepository(deps.Database), deps.GroupRepo, scope)
	groupRoutes.Get("/layouts", layoutHandler.List)
	groupRoutes.Put("/:id<guid>/layout", layoutHandler.Set)
	groupRoutes.Delete("/:id<guid>/layout", layoutHandler.Delete)

	// The accounts the user signs in to their services with. Always the
	// caller's own, so there is no board to follow.
	accountHandler := handlers.NewLoginAccountHandler(repository.NewLoginAccountRepository(deps.Database))
	deps.V1.Get("/login-accounts", deps.ReadServices, accountHandler.Get)
	deps.V1.Put("/login-accounts", deps.ReadServices, accountHandler.Set)

	// Actions of integrations. The Raindrop ones write to the dashboard,
	// so the server runs them instead of the kind.
	raindropLinks := repository.NewRaindropLinkRepository(deps.Database)
	raindropSync := services.NewRaindropSync(raindropLinks, deps.ServiceRepo, deps.GroupRepo)
	deps.IntegrationService.SetActionRunner("raindrop", raindropSync.Run)
	actionHandler := handlers.NewIntegrationActionHandler(deps.IntegrationService)
	deps.V1.Post("/integrations/:id<guid>/actions/:action", deps.SessionAuth, deps.SessionOnly, deps.LockDashboard, actionHandler.Run)

	// A read-only session for browsers on the home network. Not under
	// /auth: the routes added there after main's protected group would all
	// need a session.
	guest, err := services.NewLANGuestFromEnv()
	if err != nil {
		log.Printf("WARNING: LAN guest access is off: %v", err)
		guest = nil
	} else if guest != nil {
		log.Printf("LAN guest access is on for the account %s", guest.Email)
	}
	guestHandler := handlers.NewLANGuestHandler(guest, deps.UserRepo, deps.AuthService, deps.BoardService)
	deps.V1.Get("/guest/session", guestHandler.Status)
	deps.V1.Post("/guest/session", guestHandler.Login)

	releaseWorker := workers.NewPeriodicWorker(workers.PeriodicJob{
		Name:     "release check",
		Interval: releaseWorkerInterval,
		Delay:    2 * time.Minute,
		Run: func(ctx context.Context) error {
			_, err := releaseChecker.CheckDue(ctx)
			return err
		},
	})
	raindropWorker := workers.NewPeriodicWorker(workers.PeriodicJob{
		Name:     "raindrop sync",
		Interval: raindropWorkerInterval,
		Delay:    10 * time.Minute,
		Run: func(ctx context.Context) error {
			return syncRaindropAccounts(ctx, raindropLinks, deps.IntegrationService)
		},
	})
	releaseWorker.Start()
	raindropWorker.Start()

	return func() {
		releaseWorker.Stop()
		raindropWorker.Stop()
	}
}

// syncRaindropAccounts runs "sync" for every Raindrop integration whose
// "auto" option is yes. One that fails is logged; the others still run.
func syncRaindropAccounts(ctx context.Context, links *repository.RaindropLinkRepository, integrationService *services.IntegrationService) error {
	accounts, err := links.Integrations(ctx)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		integration, err := integrationService.Get(ctx, account.ID, account.UserID)
		if err != nil {
			continue
		}
		var options struct {
			Auto string `json:"auto"`
		}
		if json.Unmarshal(integration.Options, &options) != nil || options.Auto != "yes" {
			continue
		}
		message, err := integrationService.RunAction(ctx, account.ID, account.UserID, "sync")
		if err != nil {
			log.Printf("Raindrop sync of integration %s failed: %v", account.ID, err)
			continue
		}
		log.Printf("Raindrop sync of integration %s: %s", account.ID, message)
	}
	return nil
}
