package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nimbus/backend/internal/dashdoc"
	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	svc "github.com/nimbus/backend/internal/services"
	widgettypes "github.com/nimbus/backend/internal/widgets"
)

// dashboardView is the result of get_dashboard: items as update_dashboard
// takes them, with what only Nimbus sets next to it. Its tool has no output
// schema: that would repeat the input schema of update_dashboard.
type dashboardView struct {
	Boards       []boardView          `json:"boards"`
	Groups       []groupView          `json:"groups"`
	Integrations []integrationView    `json:"integrations"`
	Services     []svc.ServiceEdit    `json:"services"`
	Widgets      []svc.WidgetEdit     `json:"widgets"`
	Preferences  *svc.PreferencesEdit `json:"preferences"`
}

type boardView struct {
	svc.BoardEdit
	Default bool `json:"default,omitempty"`
	Shared  bool `json:"shared,omitempty"`
}

type groupView struct {
	svc.GroupEdit
	Default bool `json:"default,omitempty"`
}

type integrationView struct {
	svc.IntegrationEdit
	HasCredentials bool   `json:"has_credentials"`
	Status         string `json:"status"`
}

type widgetTypeInfo struct {
	widgettypes.Meta
	ConfigHelp string `json:"config"`
}

type kindsInput struct {
	Kinds []string `json:"kinds,omitempty" jsonschema:"kinds to describe in full: auth types, options and the numbers they have; leave out for a list of all kinds"`
}

type integrationIDInput struct {
	ID string `json:"id" jsonschema:"integration ID"`
}

type changeInput struct {
	ID string `json:"id" jsonschema:"change ID from update_dashboard or list_changes"`
}

// IntegrationTest is the result of test_integration
type IntegrationTest struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

// ChangeList is the result of list_changes
type ChangeList struct {
	Changes []svc.DashboardChange `json:"changes" jsonschema:"newest first"`
}

func (t *tools) registerEdit(server *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	notDestructive := false

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_dashboard",
		Description: "Everything on the user's own boards, with IDs and settings, to change it with update_dashboard. A tile without a group is shown in the default group of its board. Needs the write:dashboard scope.",
		Annotations: readOnly,
	}, t.getDashboard)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_widget_types",
		Description: "The types of widgets, their sizes, and what the config of each looks like.",
		Annotations: readOnly,
	}, t.listWidgetTypes)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_integration_kinds",
		Description: "The apps Nimbus can connect to. With kinds: how to set those up, and the numbers they can show.",
		Annotations: readOnly,
	}, t.listIntegrationKinds)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_dashboard",
		Description: "Create, change and delete anything on the user's own boards, and change the look. Only what is given changes. Everything in one call is saved together or not at all, and can be undone together. Needs the write:dashboard scope.",
	}, t.updateDashboard)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "test_integration",
		Description: "Test whether Nimbus can connect to an app with the settings and credentials it has. Needs the write:dashboard scope.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true},
	}, t.testIntegration)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_changes",
		Description: "What AI assistants changed on the dashboard in the last 7 days, and whether it was undone. Needs the write:dashboard scope.",
		Annotations: readOnly,
	}, t.listChanges)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "undo_change",
		Description: "Undo one change of an AI assistant. Edits made since are not overwritten: it then does nothing and says what is in the way. Needs the write:dashboard scope.",
	}, t.undoChange)
}

// editorOf is callerOf for a tool that needs the write:dashboard scope
func editorOf(extra *mcp.RequestExtra) (caller, error) {
	who, err := callerOf(extra)
	if err == nil && !slices.Contains(who.scopes, models.ScopeWriteDashboard) {
		err = errors.New("this connection can only read; to let you change the dashboard, the user connects again and allows changes, or gives you an API token with the write:dashboard scope")
	}
	return who, err
}

func (t *tools) getDashboard(ctx context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	who, err := editorOf(req.Extra)
	if err != nil {
		return nil, nil, err
	}
	d, err := t.deps.Editor.Read(ctx, who.userID)
	if err != nil {
		return nil, nil, internalError("load the dashboard", err)
	}
	view, err := viewDashboard(d)
	if err != nil {
		return nil, nil, internalError("load the dashboard", err)
	}
	return nil, view, nil
}

func viewDashboard(d *svc.Dashboard) (*dashboardView, error) {
	view := &dashboardView{
		Boards: make([]boardView, len(d.Boards)), Groups: make([]groupView, len(d.Groups)), Integrations: make([]integrationView, len(d.Integrations)),
		Services: make([]svc.ServiceEdit, len(d.Services)), Widgets: make([]svc.WidgetEdit, len(d.Widgets)),
	}
	for i, b := range d.Boards {
		view.Boards[i] = boardView{BoardEdit: svc.BoardEdit{ItemEdit: svc.ItemEdit{ID: b.ID}, Name: &b.Name, Slug: &b.Slug, Position: &b.Position}, Default: b.IsDefault, Shared: b.IsShared}
	}
	for i, g := range d.Groups {
		view.Groups[i] = groupView{GroupEdit: svc.GroupEdit{
			ItemEdit: svc.ItemEdit{ID: g.ID}, Board: &g.BoardID, Name: &g.Name, Color: &g.Color,
			TileStyle: &g.TileStyle, Position: &g.Position, MonitoringEnabled: &g.MonitoringEnabled,
		}, Default: g.IsDefault}
	}
	exists := map[string]bool{}
	for i := range d.Integrations {
		in := &d.Integrations[i]
		exists[in.ID] = true
		var options map[string]string
		if err := json.Unmarshal(in.Options, &options); err != nil {
			return nil, fmt.Errorf("integration %s: %w", in.ID, err)
		}
		view.Integrations[i] = integrationView{IntegrationEdit: svc.IntegrationEdit{
			ItemEdit: svc.ItemEdit{ID: in.ID}, Kind: in.Kind, Name: &in.Name, BaseURL: &in.BaseURL, AuthType: in.AuthType,
			VerifyTLS: &in.VerifyTLS, Options: options, RefreshSeconds: &in.RefreshSeconds,
		}, HasCredentials: in.HasCredentials, Status: integrationStatus(in)}
	}
	for i, s := range d.Services {
		view.Services[i] = svc.ServiceEdit{
			ItemEdit: svc.ItemEdit{ID: s.ID},
			TileEdit: svc.TileEdit{Board: &s.BoardID, Group: s.GroupID, Integration: s.IntegrationID, CardSize: &s.CardSize, Position: &s.Position},
			Name:     &s.Name, URL: &s.URL, Description: &s.Description, Icon: &s.Icon, MonitoringEnabled: &s.MonitoringEnabled,
		}
		if s.IconType != models.IconTypeEmoji {
			view.Services[i].IconURL = &s.IconImagePath
		}
	}
	for i := range d.Widgets {
		w := &d.Widgets[i]
		exists[w.ID] = true
		config, _ := decodeJSON(w.Config).(map[string]any)
		view.Widgets[i] = svc.WidgetEdit{
			ItemEdit: svc.ItemEdit{ID: w.ID},
			TileEdit: svc.TileEdit{Board: &w.BoardID, Group: w.GroupID, Integration: w.IntegrationID, CardSize: &w.CardSize, Position: &w.Position},
			Type:     w.Type, Title: &w.Title, Config: config, RefreshSeconds: &w.RefreshSeconds, Enabled: &w.Enabled,
		}
	}

	// The same fields under the same names, except in the chips
	raw, err := json.Marshal(d.Preferences)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &view.Preferences); err != nil {
		return nil, err
	}
	chips := []svc.ChipEdit{}
	for _, chip := range d.Preferences.StatusStrip.Chips {
		// A chip of something deleted since shows nothing
		if exists[chip.ID] {
			chips = append(chips, svc.ChipEdit{Source: chip.Source, Ref: chip.ID, KPI: chip.KPI})
		}
	}
	view.Preferences.StatusStrip.Chips = chips
	return view, nil
}

func (t *tools) listWidgetTypes(_ context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
	if _, err := callerOf(req.Extra); err != nil {
		return nil, nil, err
	}
	types := []widgetTypeInfo{}
	for _, meta := range widgettypes.Types() {
		types = append(types, widgetTypeInfo{Meta: meta, ConfigHelp: meta.ConfigHelp})
	}
	return nil, map[string]any{"widget_types": types}, nil
}

func (t *tools) listIntegrationKinds(_ context.Context, req *mcp.CallToolRequest, in kindsInput) (*mcp.CallToolResult, any, error) {
	if _, err := callerOf(req.Extra); err != nil {
		return nil, nil, err
	}
	names, details := map[string]string{}, []integrations.Meta{}
	for _, meta := range integrations.Kinds() {
		names[meta.Kind] = meta.Name
		if slices.ContainsFunc(in.Kinds, func(kind string) bool {
			return strings.EqualFold(kind, meta.Kind) || strings.EqualFold(kind, meta.Name)
		}) {
			details = append(details, meta)
		}
	}
	if len(details) > 0 {
		return nil, map[string]any{"integration_kinds": details}, nil
	}
	// Also for a kind that doesn't exist: the answer is in the list
	return nil, map[string]any{"integration_kinds": names}, nil
}

func (t *tools) updateDashboard(ctx context.Context, req *mcp.CallToolRequest, in svc.DashboardEdit) (*mcp.CallToolResult, *svc.EditResult, error) {
	who, err := editorOf(req.Extra)
	if err != nil {
		return nil, nil, err
	}
	result, err := t.deps.Editor.Edit(ctx, who.userID, who.client, &in)
	if err != nil {
		return nil, nil, editFailure("change the dashboard", err)
	}
	return nil, result, nil
}

func (t *tools) testIntegration(ctx context.Context, req *mcp.CallToolRequest, in integrationIDInput) (*mcp.CallToolResult, IntegrationTest, error) {
	who, err := editorOf(req.Extra)
	if err != nil {
		return nil, IntegrationTest{}, err
	}
	id, err := uuid.Parse(strings.TrimSpace(in.ID))
	if err != nil {
		return nil, IntegrationTest{}, editFailure("", repository.ErrIntegrationNotFound)
	}
	result, err := t.deps.Editor.IntegrationService.TestSaved(ctx, id.String(), who.userID)
	if err != nil {
		return nil, IntegrationTest{}, editFailure("test the integration", err)
	}
	return nil, IntegrationTest(*result), nil
}

func (t *tools) listChanges(ctx context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, ChangeList, error) {
	who, err := editorOf(req.Extra)
	if err != nil {
		return nil, ChangeList{}, err
	}
	changes, err := t.deps.Editor.Changes(ctx, who.userID)
	if err != nil {
		return nil, ChangeList{}, internalError("load the changes", err)
	}
	return nil, ChangeList{Changes: changes}, nil
}

func (t *tools) undoChange(ctx context.Context, req *mcp.CallToolRequest, in changeInput) (*mcp.CallToolResult, *svc.DashboardChange, error) {
	who, err := editorOf(req.Extra)
	if err != nil {
		return nil, nil, err
	}
	id, err := uuid.Parse(strings.TrimSpace(in.ID))
	if err != nil {
		return nil, nil, editFailure("", repository.ErrActionNotFound)
	}
	// Never forced: overwriting what the user did since is theirs to decide
	change, conflicts, err := t.deps.Editor.Revert(ctx, who.userID, id.String(), false, false)
	if err != nil {
		return nil, nil, editFailure("undo the change", err)
	}
	if len(conflicts) > 0 {
		lines := make([]string, len(conflicts))
		for i, conflict := range conflicts {
			lines[i] = "- " + conflictText(conflict)
		}
		return nil, nil, fmt.Errorf("nothing was undone, because:\n%s\nThe user can look at this in Settings > AI assistants", strings.Join(lines, "\n"))
	}
	return nil, change, nil
}

func conflictText(c models.ActionConflict) string {
	item := fmt.Sprintf("%s %q", c.Kind, c.Name)
	switch c.Reason {
	case models.ConflictChanged:
		return item + " was edited again since; undoing would overwrite that"
	case models.ConflictInUse:
		return item + " would be removed, but other tiles use it now"
	case models.ConflictBoardNotEmpty:
		return item + " would be removed, but things were added to it since"
	case models.ConflictSlugTaken:
		return item + " can't come back: another board has its address now"
	}
	return "there is no room to put everything back: the user has the most integrations, widgets or boards allowed"
}

// editFailure words an error for the assistant; one it can do nothing about
// is logged instead
func editFailure(action string, err error) error {
	var document *dashdoc.ValidationError
	var invalid *svc.ValidationError
	switch {
	case errors.As(err, &document):
		lines := make([]string, len(document.Issues))
		for i, issue := range document.Issues {
			lines[i] = "- " + issue.Path + ": " + issue.Message
		}
		return fmt.Errorf("nothing was changed. Fix this and send the whole call again:\n%s", strings.Join(lines, "\n"))
	case errors.As(err, &invalid):
		return fmt.Errorf("nothing was changed. %s", invalid.Message)
	case errors.Is(err, svc.ErrConfigLocked):
		return errors.New(middleware.ConfigReadOnlyMessage)
	case errors.Is(err, repository.ErrDashboardChanged):
		return errors.New("nothing was changed: the dashboard was edited at the same moment. Read it again with get_dashboard and retry")
	case errors.Is(err, repository.ErrIntegrationNotFound):
		return errors.New("the user has no integration with this ID; see get_dashboard")
	case errors.Is(err, repository.ErrActionNotFound):
		return errors.New("no change with this ID can be undone; see list_changes")
	case errors.Is(err, repository.ErrActionState):
		return errors.New("this change was undone already")
	}
	return internalError(action, err)
}
