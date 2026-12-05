package widgets

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Personal fork (docs/PERSONAL.md): a button that runs an action of an
// integration, such as a webhook or a Proxmox VM switch. The widget only
// names the action; POST /integrations/:id/actions/:action runs it for the
// integration's owner, so a viewer of a shared board can't.

var actionKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// actionIntegrationKinds are the kinds with actions (integrations.Actor).
// A literal list: this package's init can't count on theirs having run.
var actionIntegrationKinds = []string{"proxmox_switch", "raindrop", "webhook"}

type actionConfig struct {
	// Action is the key of one of the integration's actions
	Action string `json:"action"`
	// Label replaces the action's own label on the button
	Label string `json:"label"`
}

type action struct{}

func init() { Register(action{}) }

func (action) Type() string { return "action" }

func (action) Meta() Meta {
	return Meta{
		Name:             "Action button",
		Category:         CategoryGeneral,
		DefaultSize:      "1x1",
		AllowedSizes:     serviceSizes,
		Static:           true,
		IntegrationKinds: actionIntegrationKinds,
		// The kinds it needs are admin only, or change the dashboard
		AdminOnly: true,
	}
}

func (action) Validate(config json.RawMessage) (json.RawMessage, error) {
	cfg, err := decodeConfig[actionConfig](config)
	if err != nil {
		return nil, err
	}
	cfg.Action = strings.TrimSpace(cfg.Action)
	if !actionKey.MatchString(cfg.Action) {
		return nil, errors.New("pick an action")
	}
	cfg.Label = strings.TrimSpace(cfg.Label)
	if utf8.RuneCountInString(cfg.Label) > 40 {
		return nil, errors.New("the label must be 40 characters or less")
	}
	return encodeConfig(cfg)
}
