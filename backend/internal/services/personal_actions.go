package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
)

// Personal fork (docs/PERSONAL.md): actions of integrations, such as a
// webhook call, a Proxmox VM switch or a Raindrop sync.

// actionTimeout bounds one action. Long jobs return at once and go on in
// the background.
const actionTimeout = 60 * time.Second

// ActionRunner runs the actions of one kind for the kinds whose actions
// need more than the app's API, like writing to the dashboard
type ActionRunner func(ctx context.Context, integration *models.Integration, conn *integrations.Conn, action string) (string, error)

// SetActionRunner makes runner run the actions of a kind, in place of the
// kind's own Run
func (s *IntegrationService) SetActionRunner(kind string, runner ActionRunner) {
	s.actionRunners.Store(kind, runner)
}

// RunAction runs an action of one of the user's integrations and returns
// its message. Errors are redacted.
func (s *IntegrationService) RunAction(ctx context.Context, id, userID, action string) (string, error) {
	integration, err := s.repo.GetByID(ctx, id, userID)
	if err != nil {
		return "", err
	}
	impl, ok := integrations.Get(integration.Kind)
	if !ok {
		return "", fmt.Errorf("integration kind %q is not available", integration.Kind)
	}
	actor, isActor := impl.(integrations.Actor)
	if !isActor || !integrations.HasAction(impl, action) {
		return "", invalid("%s has no action %q", impl.Meta().Name, action)
	}
	conn, err := s.Conn(ctx, integration)
	if err != nil {
		if errors.Is(err, errMissingCredentials) {
			return "", invalid("Enter the credentials of this integration first")
		}
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	message, err := runAction(ctx, func(ctx context.Context) (string, error) {
		if runner, ok := s.actionRunners.Load(integration.Kind); ok {
			return runner.(ActionRunner)(ctx, integration, conn, action)
		}
		return actor.Run(ctx, conn, action)
	})
	if err != nil {
		// What went wrong is the user's to read, without the secrets
		return "", invalid("%s", redactSecrets(err.Error(), conn.Creds))
	}
	// The numbers of the kind may have changed
	kick(s.poller)
	return message, nil
}

// runAction turns a panic in an action into an error
func runAction(ctx context.Context, run func(context.Context) (string, error)) (message string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the action crashed: %v", r)
		}
	}()
	return run(ctx)
}
