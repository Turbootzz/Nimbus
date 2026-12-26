package services

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/widgets"
)

// What a change did to an item
const (
	ItemCreated = "created"
	ItemChanged = "changed"
	ItemDeleted = "deleted"
)

// ItemChange is one item a change touched, without the values: those can be
// secrets
type ItemChange struct {
	Kind   string `json:"kind" jsonschema:"board, group, integration, service, widget or preferences"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Action string `json:"action" jsonschema:"created, changed or deleted"`
	// Fields say what changed, for an item that already existed
	Fields []string `json:"fields,omitempty"`
}

// DashboardChange is one change an assistant made, as the user sees it
type DashboardChange struct {
	ID        string       `json:"id"`
	Client    string       `json:"client" jsonschema:"the app that made it"`
	Note      string       `json:"note"`
	Items     []ItemChange `json:"items"`
	CreatedAt time.Time    `json:"created_at"`
	// UndoneAt is set while the change is undone
	UndoneAt *time.Time `json:"undone_at"`
	// ExpiresAt is when it can't be undone anymore
	ExpiresAt time.Time `json:"expires_at"`
}

// fieldNames groups the columns a user would call the same thing. A column
// that is not listed is a setting.
var fieldNames = map[string]string{
	"name": "name", "title": "name",
	"url": "address", "base_url": "address", "slug": "address",
	"icon": "icon", "icon_type": "icon", "icon_image_path": "icon",
	"description":     "description",
	"position":        "position",
	"card_size":       "size",
	"group_id":        "group",
	"board_id":        "board",
	"integration_id":  "integration",
	"credentials_enc": "credentials", "auth_type": "credentials",
	"monitoring_enabled": "monitoring",
	"color":              "style", "tile_style": "style",
	"theme_mode": "theme", "theme_preset": "theme", "theme_accent_color": "theme", "theme_font": "theme", "kpi_mono": "theme",
	"theme_background": "wallpaper", "wallpaper_blur": "wallpaper", "wallpaper_dim": "wallpaper",
	"card_opacity": "tiles", "card_blur": "tiles", "card_scale": "tiles", "enable_card_resizing": "tiles",
	"layout_mode": "layout", "group_display": "layout", "view_mode": "layout", "enable_service_grouping": "layout",
	"status_strip": "status_strip",
	"custom_css":   "custom_css",
	"language":     "language",
}

const fieldSettings = "settings"

// DescribeChanges says what changed without the values
func DescribeChanges(changes []models.RowChange) []ItemChange {
	items := make([]ItemChange, len(changes))
	for i, change := range changes {
		item := ItemChange{Kind: repository.ItemKind(change.Table), ID: change.ID, Name: repository.RowName(change.Table, change.After), Action: ItemChanged}
		switch {
		case change.Before == nil:
			item.Action = ItemCreated
		case change.After == nil:
			item.Action, item.Name = ItemDeleted, repository.RowName(change.Table, change.Before)
		default:
			for _, column := range repository.ChangedColumns(change.Before, change.After) {
				field, ok := fieldNames[column]
				if !ok {
					field = fieldSettings
				}
				if !slices.Contains(item.Fields, field) {
					item.Fields = append(item.Fields, field)
				}
			}
			slices.Sort(item.Fields)
		}
		items[i] = item
	}
	return items
}

func describeAction(action *models.DashboardAction) DashboardChange {
	return DashboardChange{
		ID: action.ID, Client: action.Client, Note: action.Note, Items: DescribeChanges(action.Changes),
		CreatedAt: action.CreatedAt, UndoneAt: action.UndoneAt, ExpiresAt: action.CreatedAt.Add(models.DashboardActionRetention),
	}
}

// Changes lists what assistants changed on the user's dashboard and can
// still be undone, newest first
func (e *DashboardEditor) Changes(ctx context.Context, userID string) ([]DashboardChange, error) {
	actions, err := e.Dashboard.ListActions(ctx, userID, maxListedActions)
	if err != nil {
		return nil, err
	}
	changes := make([]DashboardChange, len(actions))
	for i, action := range actions {
		changes[i] = describeAction(action)
	}
	return changes, nil
}

// Revert undoes a change of the user, or does it again (redo). When that
// would overwrite something, nothing happens and it returns the conflicts;
// force overwrites, except for blocking ones.
func (e *DashboardEditor) Revert(ctx context.Context, userID, changeID string, redo, force bool) (*DashboardChange, []models.ActionConflict, error) {
	action, err := e.Dashboard.GetAction(ctx, userID, changeID)
	if err != nil {
		return nil, nil, err
	}
	var tiles, preferences bool
	var connections []string
	for _, change := range action.Changes {
		preferences = preferences || change.Table == repository.TablePreferences
		tiles = tiles || change.Table != repository.TablePreferences
		if change.Table == repository.TableIntegrations {
			connections = append(connections, change.ID)
		}
	}
	if err := e.checkLocked(userID, tiles, preferences); err != nil {
		return nil, nil, err
	}
	if err := e.checkAdminOnly(userID, action.Changes, redo); err != nil {
		return nil, nil, err
	}
	endSessions := func() {}
	if len(connections) > 0 {
		list, err := e.Integrations.ListByUserID(ctx, userID)
		if err != nil {
			return nil, nil, err
		}
		endSessions = e.endSessions(ctx, list, connections)
	}

	action, conflicts, err := e.Dashboard.Revert(ctx, userID, changeID, redo, force, dashboardLimits)
	if err != nil {
		return nil, nil, err
	}
	if len(conflicts) == 0 {
		endSessions()
		e.changed(userID)
	}
	change := describeAction(action)
	return &change, conflicts, nil
}

// checkAdminOnly refuses to put back what only an admin may set up: the user
// can have lost that role since
func (e *DashboardEditor) checkAdminOnly(userID string, changes []models.RowChange, redo bool) error {
	name := ""
	for _, change := range changes {
		from, to := change.After, change.Before
		if redo {
			from, to = to, from
		}
		var kind string
		if raw := to[adminOnlyColumn[change.Table]]; raw == nil || json.Unmarshal(raw, &kind) != nil {
			continue
		}
		if change.Table == repository.TableIntegrations {
			if integration, ok := integrations.Get(kind); ok && integration.Meta().AdminOnly {
				name = integration.Meta().Name + " integrations"
			}
		} else if widget, ok := widgets.Get(kind); ok && widget.Meta().AdminOnly && !sameJSON(from["config"], to["config"]) {
			name = widget.Meta().Name + " widgets"
		}
	}
	if name == "" {
		return nil
	}
	user, err := e.Users.GetByID(userID)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}
	if user.Role != "admin" {
		return invalid("Only admins can set up %s", name)
	}
	return nil
}

// adminOnlyColumn says what a row is, for the tables where some are only for
// admins
var adminOnlyColumn = map[string]string{repository.TableIntegrations: "kind", repository.TableWidgets: "type"}

// PruneChanges forgets changes that are too old to undo, and deletes the
// images only they still used. It returns how many.
func (e *DashboardEditor) PruneChanges(ctx context.Context) (int, error) {
	deleted, icons, err := e.Dashboard.PruneActions(ctx)
	if deleted > 0 {
		e.RemoveIcons(ctx, icons)
		e.Images.PruneWallpapers(ctx)
	}
	return deleted, err
}
