package services

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/nimbus/backend/internal/dashdoc"
	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/widgets"
)

const (
	maxActionNoteRunes   = 500
	maxActionClientRunes = 200
	maxListedActions     = 100
	editAttempts         = 5
)

// ErrConfigLocked: the config file manages this dashboard, so nothing else
// may change it (NIMBUS_CONFIG_READONLY)
var ErrConfigLocked = errors.New("the dashboard is read-only")

// The jsonschema tags below are what an AI assistant reads about a field.

// DashboardEdit is a set of changes to a dashboard, stored together or not
// at all
type DashboardEdit struct {
	Note         string            `json:"note,omitempty" jsonschema:"one short sentence for the user on what this changes; it is shown in their list of changes"`
	DryRun       bool              `json:"dry_run,omitempty" jsonschema:"true checks everything and returns what would change, without saving"`
	Boards       []BoardEdit       `json:"boards,omitempty"`
	Groups       []GroupEdit       `json:"groups,omitempty"`
	Integrations []IntegrationEdit `json:"integrations,omitempty" jsonschema:"connections to apps, for the numbers on service tiles and for widgets"`
	Services     []ServiceEdit     `json:"services,omitempty" jsonschema:"tiles that link to an app"`
	Widgets      []WidgetEdit      `json:"widgets,omitempty" jsonschema:"tiles that are not a link, like a clock or the weather"`
	Preferences  *PreferencesEdit  `json:"preferences,omitempty" jsonschema:"look and layout of all boards; only the fields given change"`
}

// ItemEdit says which item an entry is about
type ItemEdit struct {
	ID     string `json:"id,omitempty" jsonschema:"ID of the item to change; leave it out to create a new item"`
	Ref    string `json:"ref,omitempty" jsonschema:"for a new item: a name you make up, so other items in this call can point at it before it has an ID"`
	Delete bool   `json:"delete,omitempty" jsonschema:"true deletes the item with this id"`
}

// TileEdit is what services and widgets share
type TileEdit struct {
	Board       *string `json:"board,omitempty" jsonschema:"ID or ref of the board the tile is on; default for a new tile: the board of its group, or else the default board"`
	Group       *string `json:"group,omitempty" jsonschema:"ID or ref of the group; an empty string takes the tile out of its group"`
	Integration *string `json:"integration,omitempty" jsonschema:"ID or ref of the integration whose numbers the tile shows; an empty string unlinks it"`
	CardSize    *string `json:"card_size,omitempty" jsonschema:"width x height: 1x1, 2x1 (default for services) or 2x2; some widgets also take 1x2"`
	Position    *int    `json:"position,omitempty" jsonschema:"order of the tile, lower comes first; services and widgets share one order, so number both; default for a new tile: last"`
}

type BoardEdit struct {
	ItemEdit
	Name     *string `json:"name,omitempty"`
	Slug     *string `json:"slug,omitempty" jsonschema:"address of the board, /board/<slug>; default: from the name"`
	Position *int    `json:"position,omitempty" jsonschema:"order of the boards, lower comes first"`
	// What get_dashboard adds, so that its result can be sent back as it is
	Default bool `json:"default,omitempty" jsonschema:"read-only: the board that opens first"`
	Shared  bool `json:"shared,omitempty" jsonschema:"read-only: every user of this Nimbus sees the board"`
}

type GroupEdit struct {
	ItemEdit
	Board             *string `json:"board,omitempty" jsonschema:"for a new group: ID or ref of its board; default: the default board"`
	Name              *string `json:"name,omitempty"`
	Color             *string `json:"color,omitempty" jsonschema:"#RRGGBB"`
	TileStyle         *string `json:"tile_style,omitempty" jsonschema:"cards, or chips for a row of small links"`
	Position          *int    `json:"position,omitempty" jsonschema:"order of the groups, lower comes first"`
	MonitoringEnabled *bool   `json:"monitoring_enabled,omitempty" jsonschema:"false stops health checks for every service in the group"`
	Default           bool    `json:"default,omitempty" jsonschema:"read-only: where tiles without a group are shown"`
}

type IntegrationEdit struct {
	ItemEdit
	Kind           string            `json:"kind,omitempty" jsonschema:"for a new integration: a kind from list_integration_kinds"`
	Name           *string           `json:"name,omitempty"`
	BaseURL        *string           `json:"base_url,omitempty" jsonschema:"address of the app as the Nimbus server reaches it, like http://192.168.1.10:8989"`
	AuthType       string            `json:"auth_type,omitempty" jsonschema:"one of the kind's auth_types; default: the first"`
	Credentials    *CredentialsEdit  `json:"credentials,omitempty" jsonschema:"can be written but never read; without them the user enters them in Settings > Integrations"`
	VerifyTLS      *bool             `json:"verify_tls,omitempty" jsonschema:"false accepts a self-signed certificate; default true"`
	Options        map[string]string `json:"options,omitzero" jsonschema:"the kind's options; replaces all options the integration has"`
	RefreshSeconds *int              `json:"refresh_seconds,omitempty" jsonschema:"how often to fetch, default 60"`
	HasCredentials bool              `json:"has_credentials,omitempty" jsonschema:"read-only"`
	Status         string            `json:"status,omitempty" jsonschema:"read-only: result of the last test"`
}

type CredentialsEdit struct {
	APIKey   string `json:"api_key,omitempty" jsonschema:"for auth type api_key"`
	Username string `json:"username,omitempty" jsonschema:"for auth type basic"`
	Password string `json:"password,omitempty" jsonschema:"for auth type basic"`
	Token    string `json:"token,omitempty" jsonschema:"for auth type token"`
}

type ServiceEdit struct {
	ItemEdit
	TileEdit
	Name              *string `json:"name,omitempty"`
	URL               *string `json:"url,omitempty" jsonschema:"where the tile links to, and what the health check requests"`
	Description       *string `json:"description,omitempty"`
	Icon              *string `json:"icon,omitempty" jsonschema:"an emoji; replaces an image unless icon_url is given too"`
	IconURL           *string `json:"icon_url,omitempty" jsonschema:"address of an image, or the bare file name of an uploaded one the service has already; an empty string goes back to the emoji"`
	MonitoringEnabled *bool   `json:"monitoring_enabled,omitempty" jsonschema:"whether Nimbus health checks the service; default true"`
}

type WidgetEdit struct {
	ItemEdit
	TileEdit
	Type           string         `json:"type,omitempty" jsonschema:"for a new widget: a type from list_widget_types"`
	Title          *string        `json:"title,omitempty"`
	Config         map[string]any `json:"config,omitzero" jsonschema:"settings of the widget type, see list_widget_types; replaces the whole config, so send every field"`
	RefreshSeconds *int           `json:"refresh_seconds,omitempty" jsonschema:"how often to fetch new data"`
	Enabled        *bool          `json:"enabled,omitempty" jsonschema:"false hides the widget"`
}

// PreferencesEdit has the fields of dashdoc.Preferences an assistant can
// change, under the same names
type PreferencesEdit struct {
	ThemeMode             *string          `json:"theme_mode,omitempty" jsonschema:"light, dark or auto; a theme_preset has its own mode, so choosing another one drops the preset"`
	ThemePreset           *string          `json:"theme_preset,omitempty" jsonschema:"default, or one of the dark presets catppuccin-mocha, nord, dracula, gruvbox-dark, tokyo-night or the light ones catppuccin-latte, gruvbox-light"`
	ThemeAccentColor      *string          `json:"theme_accent_color,omitempty" jsonschema:"#RRGGBB; an empty string is the color of the theme"`
	ThemeFont             *string          `json:"theme_font,omitempty" jsonschema:"default, system, inter or jetbrains-mono"`
	KpiMono               *bool            `json:"kpi_mono,omitempty" jsonschema:"numbers on tiles in a monospace font"`
	ThemeBackground       *string          `json:"theme_background,omitempty" jsonschema:"address of a wallpaper image; an empty string removes the wallpaper"`
	WallpaperBlur         *int             `json:"wallpaper_blur,omitempty" jsonschema:"0 to 20 pixels"`
	WallpaperDim          *int             `json:"wallpaper_dim,omitempty" jsonschema:"0 to 80 percent darker"`
	CardOpacity           *int             `json:"card_opacity,omitempty" jsonschema:"0 to 100 percent"`
	CardBlur              *int             `json:"card_blur,omitempty" jsonschema:"0 to 40 pixels, of the wallpaper behind a tile"`
	LayoutMode            *string          `json:"layout_mode,omitempty" jsonschema:"classic (sidebar) or canvas (full width with a top bar)"`
	GroupDisplay          *string          `json:"group_display,omitempty" jsonschema:"tabs or sections; an empty string follows the layout: tabs in classic, sections in canvas"`
	ViewMode              *string          `json:"view_mode,omitempty" jsonschema:"grid or list"`
	CardScale             *string          `json:"card_scale,omitempty" jsonschema:"small, medium or large tiles"`
	EnableCardResizing    *bool            `json:"enable_card_resizing,omitempty" jsonschema:"false gives every tile the same size"`
	EnableServiceGrouping *bool            `json:"enable_service_grouping,omitempty" jsonschema:"false shows all tiles together, without groups"`
	OpenInNewTab          *bool            `json:"open_in_new_tab,omitempty"`
	StatusStrip           *StatusStripEdit `json:"status_strip,omitempty" jsonschema:"row of numbers at the top of the dashboard"`
	IconSource            *string          `json:"icon_source,omitempty" jsonschema:"where Nimbus looks up icons itself: dashboard-icons-svg, dashboard-icons-png, dashboard-icons-webp or selfhst"`
	CustomCSS             *string          `json:"custom_css,omitempty" jsonschema:"the user's own CSS, all of it; an empty string removes it"`
	Language              *string          `json:"language,omitempty" jsonschema:"en, nl, de, fr or es; an empty string follows the browser"`
}

type StatusStripEdit struct {
	Enabled bool       `json:"enabled"`
	Chips   []ChipEdit `json:"chips" jsonschema:"at most 6, in this order; replaces all chips"`
}

type ChipEdit struct {
	Source string `json:"source" jsonschema:"integration, or widget for a custom_api widget"`
	Ref    string `json:"ref" jsonschema:"ID or ref of the integration or widget"`
	KPI    string `json:"kpi" jsonschema:"key of a number of the integration's kind, or the label of a value of the widget"`
}

// EditResult is what an edit did, or would do
type EditResult struct {
	// ChangeID is empty for a dry run, and when nothing changed
	ChangeID string       `json:"change_id,omitempty" jsonschema:"what undo_change takes"`
	DryRun   bool         `json:"dry_run,omitempty"`
	Changes  []ItemChange `json:"changes" jsonschema:"empty when everything already was like this"`
	// Created is by list, as a board and a group may have the same ref
	Created map[string]map[string]string `json:"created,omitempty" jsonschema:"ID of each new item by its list and ref, such as created.boards.media"`
	// NeedsCredentials names integrations that can't connect yet
	NeedsCredentials []string `json:"needs_credentials,omitempty" jsonschema:"integrations without credentials; the user enters them in Settings > Integrations"`
}

// Dashboard is everything on a user's own boards
type Dashboard struct {
	Boards       []*models.Board
	Groups       []*models.Group
	Integrations []models.Integration
	Services     []*models.Service
	Widgets      []models.Widget
	Preferences  *models.UserPreferences
}

// DashboardEditor changes a user's dashboard for an AI assistant, and undoes
// that again. Everything goes through the checks the REST API runs, and
// every edit is stored as an action (repository.DashboardRepository.Edit).
type DashboardEditor struct {
	*DashboardTransferService
	hub *SSEHub
	// Whether the config file locks the user's tiles or preferences
	locked, preferencesLocked func(userID string) bool
	editing                   sync.Map // user ID to the *sync.Mutex of their edits
}

func NewDashboardEditor(transfer *DashboardTransferService, hub *SSEHub, locked, preferencesLocked func(userID string) bool) *DashboardEditor {
	return &DashboardEditor{DashboardTransferService: transfer, hub: hub, locked: locked, preferencesLocked: preferencesLocked}
}

// load reads the dashboard as it is stored, with secrets in widget configs,
// and the rows it comes from
func (e *DashboardEditor) load(ctx context.Context, userID string) (*Dashboard, repository.StoredRows, error) {
	d, rows, err := e.read(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	// Made when the user first opens Nimbus or a board, which may not have
	// happened yet
	created, err := e.createMissing(ctx, userID, d)
	if err != nil {
		return nil, nil, err
	}
	if created {
		return e.read(ctx, userID)
	}
	return d, rows, nil
}

func (e *DashboardEditor) read(ctx context.Context, userID string) (*Dashboard, repository.StoredRows, error) {
	rows, err := e.Dashboard.Rows(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	var d Dashboard
	var preferences []*models.UserPreferences
	err = errors.Join(
		decodeRows(rows, repository.TableBoards, &d.Boards),
		decodeRows(rows, repository.TableGroups, &d.Groups),
		decodeRows(rows, repository.TableIntegrations, &d.Integrations),
		decodeRows(rows, repository.TableServices, &d.Services),
		decodeRows(rows, repository.TableWidgets, &d.Widgets),
		decodeRows(rows, repository.TablePreferences, &preferences),
	)
	if err != nil {
		return nil, nil, err
	}
	if len(preferences) > 0 {
		d.Preferences = preferences[0]
	}
	return &d, rows, nil
}

// decodeRows reads the rows of one table into models: their JSON names are
// the names of the columns (see rowColumns)
func decodeRows[R any](rows repository.StoredRows, table string, into *[]R) error {
	columns := rows.Table(table)
	for i, row := range columns {
		row = maps.Clone(row)
		row["has_credentials"] = json.RawMessage(strconv.FormatBool(row["credentials_enc"] != nil && string(row["credentials_enc"]) != "null"))
		// Not used here, and without a time zone in one table
		delete(row, "created_at")
		delete(row, "updated_at")
		columns[i] = row
	}
	raw, err := json.Marshal(columns)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		return fmt.Errorf("failed to decode %s: %w", table, err)
	}
	return nil
}

func (e *DashboardEditor) createMissing(ctx context.Context, userID string, d *Dashboard) (created bool, err error) {
	boards := make([]string, 0, len(d.Boards)+1)
	hasDefault := false
	for _, board := range d.Boards {
		boards = append(boards, board.ID)
		hasDefault = hasDefault || board.IsDefault
	}
	if !hasDefault {
		board, err := e.Boards.EnsureDefault(ctx, userID)
		if err != nil {
			return false, err
		}
		boards, created = append(boards, board.ID), true
	}
	for _, id := range boards {
		if slices.ContainsFunc(d.Groups, func(g *models.Group) bool { return g.IsDefault && g.BoardID == id }) {
			continue
		}
		if _, err := e.Groups.EnsureDefaultGroupOn(ctx, userID, id); err != nil {
			return false, fmt.Errorf("failed to ensure default group: %w", err)
		}
		created = true
	}
	if d.Preferences == nil {
		if err := e.Preferences.Upsert(ctx, userID, &models.PreferencesUpdateRequest{}); err != nil {
			return false, fmt.Errorf("failed to create preferences: %w", err)
		}
		created = true
	}
	return created, nil
}

// Read returns the user's dashboard as an assistant may see it: with
// secrets masked, and without the query and user info of URLs, which often
// hold keys. Sent back unchanged, both keep their stored value.
func (e *DashboardEditor) Read(ctx context.Context, userID string) (*Dashboard, error) {
	d, _, err := e.load(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, service := range d.Services {
		service.URL = stripped(service.URL)
		service.IconImagePath = stripped(service.IconImagePath)
	}
	for i := range d.Widgets {
		d.Widgets[i].Config = shownConfig(d.Widgets[i])
	}
	if background := d.Preferences.ThemeBackground; background != nil {
		d.Preferences.ThemeBackground = new(stripped(*background))
	}
	return d, nil
}

// shownConfig is the config of a widget as an assistant sees it
func shownConfig(widget models.Widget) json.RawMessage {
	redact(&widget)
	return mapConfig(widget.Config, widgets.ShowURLs)
}

func stripped(url string) string {
	return widgets.StripURLSecrets(url).(string)
}

// restored is the value to store for one an assistant sends: the stored one
// when it sent back what it was shown
func restored(given, stored string) string {
	return widgets.RestoreURLSecrets(given, stored).(string)
}

// mapConfig applies f to a decoded config; one that is not JSON becomes {}
func mapConfig(config json.RawMessage, f func(any) any) json.RawMessage {
	var value any
	if json.Unmarshal(config, &value) == nil {
		if out, err := json.Marshal(f(value)); err == nil {
			return out
		}
	}
	return json.RawMessage(`{}`)
}

// Edit applies in to the user's dashboard, all of it or nothing. client is
// the app that asks, as the user knows it. Mistakes come back together, as
// one *dashdoc.ValidationError with paths like services[2].group.
func (e *DashboardEditor) Edit(ctx context.Context, userID, client string, in *DashboardEdit) (*EditResult, error) {
	tiles := len(in.Boards)+len(in.Groups)+len(in.Integrations)+len(in.Services)+len(in.Widgets) > 0
	if err := e.checkLocked(userID, tiles, in.Preferences != nil); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(in)
	if err != nil || hasNUL(raw) {
		return nil, (dashdoc.Issues{{Path: "edit", Message: `nothing may hold the character \u0000, which can not be stored`}}).Err()
	}
	user, err := e.Users.GetByID(userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	// Assistants send calls at the same time: those wait for each other. What
	// the user or an undo changes meanwhile has the edit worked out again.
	lock, _ := e.editing.LoadOrStore(userID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()
	var result *EditResult
	for range editAttempts {
		var given DashboardEdit // working it out changes it
		if err := json.Unmarshal(raw, &given); err != nil {
			return nil, fmt.Errorf("failed to copy the edit: %w", err)
		}
		if result, err = e.tryEdit(ctx, user, client, &given); !errors.Is(err, repository.ErrDashboardChanged) {
			break
		}
	}
	return result, err
}

func (e *DashboardEditor) tryEdit(ctx context.Context, user *models.User, client string, in *DashboardEdit) (*EditResult, error) {
	stored, rows, err := e.load(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	run := newEditRun(ctx, e, user, stored)
	run.apply(in)
	if run.err != nil {
		return nil, run.err
	}
	if err := run.issues.Err(); err != nil {
		return nil, err
	}
	writes, err := run.writes()
	if err != nil {
		return nil, err
	}

	endSessions := func() {}
	if !in.DryRun {
		// Prepared before the write: logging out needs the old credentials
		var touched []string
		for _, w := range writes {
			if w.Table == repository.TableIntegrations && w.Kind != repository.RowInsert {
				touched = append(touched, w.ID)
			}
		}
		endSessions = e.endSessions(ctx, stored.Integrations, touched)
	}
	action := &models.DashboardAction{UserID: user.ID, Client: truncate(client, maxActionClientRunes), Note: truncate(strings.TrimSpace(in.Note), maxActionNoteRunes)}
	if err := e.Dashboard.Edit(ctx, action, rows, writes, dashboardLimits, in.DryRun); err != nil {
		return nil, editError(err)
	}
	if action.ID != "" {
		endSessions()
		e.changed(user.ID)
	}

	result := &EditResult{ChangeID: action.ID, DryRun: in.DryRun, Changes: DescribeChanges(action.Changes)}
	if !in.DryRun {
		result.Created = run.created()
	}
	for _, integration := range run.integrations.after {
		if integration.AuthType != models.IntegrationAuthNone && !integration.HasCredentials {
			result.NeedsCredentials = append(result.NeedsCredentials, integration.Name)
		}
	}
	slices.Sort(result.NeedsCredentials)
	return result, nil
}

// checkLocked refuses a change to what the config file manages
func (e *DashboardEditor) checkLocked(userID string, tiles, preferences bool) error {
	if (tiles && e.locked(userID)) || (preferences && e.preferencesLocked(userID)) {
		return ErrConfigLocked
	}
	return nil
}

// changed tells the rest of Nimbus the dashboard is another one now
func (e *DashboardEditor) changed(userID string) {
	kick(e.poller)
	e.hub.Publish(userID, Event{Name: EventDashboardChanged, Data: struct{}{}})
}

// endSessions prepares ending the sessions of the integrations with these IDs
func (e *DashboardEditor) endSessions(ctx context.Context, list []models.Integration, ids []string) func() {
	return e.IntegrationService.forget(ctx, slices.DeleteFunc(slices.Clone(list), func(i models.Integration) bool {
		return !slices.Contains(ids, i.ID)
	}))
}

// editError words the errors a user can do something about
func editError(err error) error {
	switch {
	case errors.Is(err, repository.ErrIntegrationLimitReached):
		return invalid("This would go over the limit of %d integrations", maxIntegrationsPerUser)
	case errors.Is(err, repository.ErrWidgetLimitReached):
		return invalid("This would go over the limit of %d widgets", maxWidgetsPerUser)
	case errors.Is(err, repository.ErrBoardLimitReached):
		return invalid("This would go over the limit of %d boards", models.MaxBoardsPerUser)
	}
	return err
}

// rowSet is one kind of row, as stored and as the edit leaves it. Rows are
// never changed in place: after gets a changed copy.
type rowSet[R any] struct {
	table         string
	before, after map[string]*R
	refs          map[string]string // ID of each new row by its ref
	seen          map[string]bool   // rows the edit has an entry for
}

func newRowSet[R any](table string, rows []*R, id func(*R) string) *rowSet[R] {
	before := byID(rows, id)
	return &rowSet[R]{table: table, before: before, after: maps.Clone(before), refs: map[string]string{}, seen: map[string]bool{}}
}

// find returns the ID a value means: the ref of a new row, or an ID
func (rows *rowSet[R]) find(value string) (id string, ok bool) {
	value = strings.TrimSpace(value)
	if id, ok := rows.refs[value]; ok {
		return id, true
	}
	id = strings.ToLower(value)
	_, ok = rows.after[id]
	return id, ok
}

// update replaces every row that match picks by a copy that change edited
func (rows *rowSet[R]) update(match func(*R) bool, change func(*R)) {
	for id, row := range rows.after {
		if match(row) {
			updated := *row
			change(&updated)
			rows.after[id] = &updated
		}
	}
}

// editRun works out one edit
type editRun struct {
	ctx     context.Context
	editor  *DashboardEditor
	user    *models.User
	isAdmin bool

	boards       *rowSet[models.Board]
	groups       *rowSet[models.Group]
	integrations *rowSet[models.Integration]
	services     *rowSet[models.Service]
	widgets      *rowSet[models.Widget]
	preferences  *rowSet[models.UserPreferences]
	stored       *models.UserPreferences

	defaultBoard string
	// starterGroup is the default group a new board got, until the first
	// new group on it takes its place
	starterGroup map[string]string
	lastTile     int
	// credentials are the ones that change, as credentials_enc holds them
	credentials map[string]json.RawMessage

	issues dashdoc.Issues
	err    error // what is not the caller's mistake
}

func newEditRun(ctx context.Context, editor *DashboardEditor, user *models.User, d *Dashboard) *editRun {
	r := &editRun{
		ctx: ctx, editor: editor, user: user, isAdmin: user.Role == "admin",
		boards:       newRowSet(repository.TableBoards, d.Boards, func(b *models.Board) string { return b.ID }),
		groups:       newRowSet(repository.TableGroups, d.Groups, func(g *models.Group) string { return g.ID }),
		integrations: newRowSet(repository.TableIntegrations, pointers(d.Integrations), func(i *models.Integration) string { return i.ID }),
		services:     newRowSet(repository.TableServices, d.Services, func(s *models.Service) string { return s.ID }),
		widgets:      newRowSet(repository.TableWidgets, pointers(d.Widgets), func(w *models.Widget) string { return w.ID }),
		preferences:  newRowSet(repository.TablePreferences, []*models.UserPreferences{d.Preferences}, func(p *models.UserPreferences) string { return p.ID }),
		stored:       d.Preferences,
		starterGroup: map[string]string{}, lastTile: -1, credentials: map[string]json.RawMessage{},
	}
	for _, board := range d.Boards {
		if board.IsDefault {
			r.defaultBoard = board.ID
		}
	}
	for _, service := range d.Services {
		r.lastTile = max(r.lastTile, service.Position)
	}
	for _, widget := range d.Widgets {
		r.lastTile = max(r.lastTile, widget.Position)
	}
	return r
}

func pointers[R any](rows []R) []*R {
	out := make([]*R, len(rows))
	for i := range rows {
		out[i] = &rows[i]
	}
	return out
}

func (r *editRun) apply(in *DashboardEdit) {
	deletedBoards := map[string]bool{}
	// A new tile without a position goes behind the ones that get one
	taken := func(position *int) {
		if position != nil {
			r.lastTile = max(r.lastTile, *position)
		}
	}
	for _, item := range in.Services {
		taken(item.Position)
	}
	for _, item := range in.Widgets {
		taken(item.Position)
	}
	// Deletes first, so nothing in the same call can still use the item.
	// From the inside out: an entry for a tile on a deleted board is fine.
	for i, item := range in.Widgets {
		remove(r, r.widgets, "widgets", i, item.ItemEdit)
	}
	for i, item := range in.Services {
		remove(r, r.services, "services", i, item.ItemEdit)
	}
	for i, item := range in.Integrations {
		if integration := remove(r, r.integrations, "integrations", i, item.ItemEdit); integration != nil {
			r.services.update(func(s *models.Service) bool { return deref(s.IntegrationID) == integration.ID }, func(s *models.Service) { s.IntegrationID = nil })
			r.widgets.update(func(w *models.Widget) bool { return deref(w.IntegrationID) == integration.ID }, func(w *models.Widget) { w.IntegrationID = nil })
		}
	}
	for i, item := range in.Groups {
		if group := remove(r, r.groups, "groups", i, item.ItemEdit); group != nil {
			if group.IsDefault {
				r.issues.Add(dashdoc.Path("groups", i, "delete"), "the default group of a board can't be deleted; rename it instead")
			}
			r.services.update(func(s *models.Service) bool { return deref(s.GroupID) == group.ID }, func(s *models.Service) { s.GroupID = nil })
			r.widgets.update(func(w *models.Widget) bool { return deref(w.GroupID) == group.ID }, func(w *models.Widget) { w.GroupID = nil })
		}
	}
	for i, item := range in.Boards {
		if board := remove(r, r.boards, "boards", i, item.ItemEdit); board != nil {
			if board.IsDefault {
				r.issues.Add(dashdoc.Path("boards", i, "delete"), "the default board can't be deleted")
			}
			maps.DeleteFunc(r.groups.after, func(_ string, g *models.Group) bool { return g.BoardID == board.ID })
			deletedBoards[board.ID] = true
		}
	}

	for i := range in.Boards {
		r.board(dashdoc.Path("boards", i, ""), &in.Boards[i])
	}
	for i := range in.Groups {
		r.group(dashdoc.Path("groups", i, ""), &in.Groups[i])
	}
	for i := range in.Integrations {
		r.integration(dashdoc.Path("integrations", i, ""), &in.Integrations[i])
	}
	for i := range in.Services {
		r.service(dashdoc.Path("services", i, ""), &in.Services[i])
	}
	for i := range in.Widgets {
		r.widget(dashdoc.Path("widgets", i, ""), &in.Widgets[i])
	}
	// Now, so that this call can move tiles away from a board it deletes
	maps.DeleteFunc(r.services.after, func(_ string, s *models.Service) bool { return deletedBoards[s.BoardID] })
	maps.DeleteFunc(r.widgets.after, func(_ string, w *models.Widget) bool { return deletedBoards[w.BoardID] })
	if in.Preferences != nil {
		r.editPreferences(in.Preferences)
	}
}

// remove takes the row of a delete entry out of rows and returns it
func remove[R any](r *editRun, rows *rowSet[R], list string, i int, item ItemEdit) *R {
	if !item.Delete {
		return nil
	}
	id := strings.ToLower(strings.TrimSpace(item.ID))
	row := rows.after[id]
	switch {
	case id == "":
		r.issues.Add(dashdoc.Path(list, i, "id"), "is required to delete an item")
	case row == nil:
		r.issues.Add(dashdoc.Path(list, i, "id"), "the user has no %s with this ID", repository.ItemKind(rows.table))
	}
	rows.seen[id] = true
	delete(rows.after, id)
	return row
}

// open finds the row an entry changes, or gives a new row its ID (current is
// then nil). ok is false when there is nothing to do.
func open[R any](r *editRun, rows *rowSet[R], path string, item ItemEdit) (id string, current *R, ok bool) {
	if item.Delete {
		return "", nil, false
	}
	if id = strings.ToLower(strings.TrimSpace(item.ID)); id != "" {
		current = rows.after[id]
		switch {
		case rows.seen[id]:
			r.issues.Add(path+".id", "this item is in the call twice")
			return "", nil, false
		case current == nil:
			r.issues.Add(path+".id", "the user has no %s with this ID; leave the ID out to create one", repository.ItemKind(rows.table))
			return "", nil, false
		}
		rows.seen[id] = true
		return id, current, true
	}
	id = uuid.New().String()
	if ref := strings.TrimSpace(item.Ref); ref != "" {
		if _, taken := rows.refs[ref]; taken {
			r.issues.Add(path+".ref", "ref %q is used twice", ref)
			return "", nil, false
		}
		rows.refs[ref] = id
	}
	return id, nil, true
}

// fail records a mistake at path; any other error ends the edit
func (r *editRun) fail(path string, err error) {
	var vErr *ValidationError
	if errors.As(err, &vErr) {
		r.issues.Add(path, "%s", vErr.Message)
	} else if r.err == nil {
		r.err = err
	}
}

// lookup returns the ID an optional pointer to another row means; nil for ""
func lookup[R any](r *editRun, rows *rowSet[R], path string, value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	id, ok := rows.find(*value)
	if !ok {
		r.issues.Add(path, "no %s has the ID or ref %q", repository.ItemKind(rows.table), *value)
		return nil
	}
	return &id
}

func (r *editRun) position(path string, field *int, value *int) {
	if value == nil {
		return
	}
	if *value < 0 || *value > repository.MaxTilePosition {
		r.issues.Add(path+".position", "must be between 0 and %d", repository.MaxTilePosition)
		return
	}
	*field = *value
}

// nextTile is the position behind every tile
func (r *editRun) nextTile() int {
	r.lastTile = min(r.lastTile+1, repository.MaxTilePosition)
	return r.lastTile
}

func (r *editRun) board(path string, in *BoardEdit) {
	id, current, ok := open(r, r.boards, path, in.ItemEdit)
	if !ok {
		return
	}
	board := models.Board{ID: id, UserID: r.user.ID, Visibility: models.BoardVisibilityAll}
	if current != nil {
		board = *current
	} else {
		for _, other := range r.boards.after {
			board.Position = max(board.Position, other.Position+1)
		}
	}
	if err := applyBoardRequest(&board, &models.BoardRequest{Name: in.Name, Slug: in.Slug}, r.isAdmin); err != nil {
		r.fail(path, err)
		return
	}
	r.position(path, &board.Position, in.Position)
	if in.Default && !board.IsDefault {
		r.issues.Add(path+".default", "the default board can't be changed")
	}
	if in.Shared && !board.IsShared {
		r.issues.Add(path+".shared", "only the user can share a board, in Nimbus")
	}

	// Also taken by a board this edit deletes or renames: rows are written
	// one by one, and undo needs the address back
	taken := func(slug string) bool {
		for _, rows := range []map[string]*models.Board{r.boards.before, r.boards.after} {
			for _, other := range rows {
				if other.ID != id && other.Slug == slug {
					return true
				}
			}
		}
		return false
	}
	if board.Slug == "" {
		base := models.BoardSlug(board.Name)
		board.Slug = base
		for n := 2; taken(board.Slug); n++ {
			board.Slug = base + "-" + strconv.Itoa(n)
		}
	} else if taken(board.Slug) {
		r.issues.Add(path+".slug", "another board has, or had before this call, the address %q", board.Slug)
	}
	r.boards.after[id] = &board
	if current == nil {
		group, err := NewGroupFromRequest(&models.GroupCreateRequest{Name: models.DefaultGroupName})
		if err != nil {
			r.fail(path, err)
			return
		}
		group.ID, group.UserID, group.BoardID, group.IsDefault = uuid.New().String(), r.user.ID, id, true
		r.groups.after[group.ID], r.starterGroup[id] = group, group.ID
	}
}

func (r *editRun) group(path string, in *GroupEdit) {
	id, current, ok := open(r, r.groups, path, in.ItemEdit)
	if !ok {
		return
	}
	boardID := r.defaultBoard
	if board := lookup(r, r.boards, path+".board", in.Board); board != nil {
		boardID = *board
	}
	req := &models.GroupCreateRequest{MonitoringEnabled: in.MonitoringEnabled}
	if current != nil {
		if in.Board != nil && boardID != current.BoardID {
			r.issues.Add(path+".board", "a group can't move to another board; create one there and move the tiles")
			return
		}
		req.Name, req.Color, req.TileStyle = current.Name, current.Color, current.TileStyle
		if req.MonitoringEnabled == nil {
			req.MonitoringEnabled = &current.MonitoringEnabled
		}
	}
	set(&req.Name, trimmed(in.Name))
	set(&req.Color, in.Color)
	set(&req.TileStyle, in.TileStyle)
	group, err := NewGroupFromRequest(req)
	if err != nil {
		r.fail(path, err)
		return
	}
	group.ID, group.UserID, group.BoardID = id, r.user.ID, boardID
	switch starter := r.starterGroup[boardID]; {
	case current != nil:
		group.BoardID, group.Position, group.IsDefault = current.BoardID, current.Position, current.IsDefault
	case starter != "":
		// The first group of a new board is its default group
		delete(r.starterGroup, boardID)
		delete(r.groups.after, starter)
		group.IsDefault = true
	default:
		for _, other := range r.groups.after {
			if other.BoardID == boardID {
				group.Position = max(group.Position, other.Position+1)
			}
		}
	}
	r.position(path, &group.Position, in.Position)
	if in.Default && !group.IsDefault {
		r.issues.Add(path+".default", "the default group of a board can't be changed; rename it instead")
	}
	r.groups.after[id] = group
}

func (r *editRun) integration(path string, in *IntegrationEdit) {
	id, current, ok := open(r, r.integrations, path, in.ItemEdit)
	if !ok {
		return
	}
	req := &models.IntegrationRequest{
		Kind: in.Kind, Name: deref(in.Name), BaseURL: deref(in.BaseURL), AuthType: in.AuthType,
		Credentials: (*models.IntegrationCredentials)(in.Credentials), VerifyTLS: in.VerifyTLS, RefreshSeconds: in.RefreshSeconds,
	}
	if in.Options != nil {
		options, err := json.Marshal(in.Options)
		if err != nil {
			r.fail(path, err)
			return
		}
		req.Options = options
	}
	service := r.editor.IntegrationService
	_, integration, err := service.buildIntegration(req, current, r.isAdmin)
	if err != nil {
		r.fail(path, err)
		return
	}
	integration.ID, integration.UserID = id, r.user.ID

	switch {
	case integration.AuthType == models.IntegrationAuthNone:
		r.setCredentials(integration, nil)
	case req.Credentials != nil:
		credentials, err := resolveCredentials(integration.AuthType, req.Credentials, current)
		if err != nil {
			r.fail(path+".credentials", err)
			return
		}
		blob, err := service.encryptCredentials(credentials, id)
		if err != nil {
			r.fail(path, err)
			return
		}
		r.setCredentials(integration, blob)
	case current != nil && integration.AuthType != current.AuthType:
		// Credentials of another auth type are of no use
		r.setCredentials(integration, nil)
	case current != nil && current.HasCredentials && movedToAnotherService(current.BaseURL, integration.BaseURL):
		// As IntegrationService.Update: they only go to the app they were
		// entered for
		r.issues.Add(path+".base_url", "the URL points to another host or port, so the credentials must be given again")
		return
	}
	if _, replaced := r.credentials[id]; current != nil && (replaced || connectionChanged(current, integration)) {
		integration.LastTestAt, integration.LastTestOK, integration.LastError = nil, nil, nil
	}
	r.integrations.after[id] = integration
}

// setCredentials stores blob with the integration; nil clears what it has
func (r *editRun) setCredentials(integration *models.Integration, blob []byte) {
	if blob == nil && !integration.HasCredentials {
		return
	}
	integration.HasCredentials = blob != nil
	value := json.RawMessage("null")
	if blob != nil {
		value = json.RawMessage(`"\\x` + hex.EncodeToString(blob) + `"`)
	}
	r.credentials[integration.ID] = value
}

// place works out the board and group of a tile that is on boardID and in
// groupID now. A group is on one board, so naming only the group moves the
// tile to its board, and another board takes it out of its group.
func (r *editRun) place(path string, in *TileEdit, boardID string, groupID *string) (string, *string) {
	board := lookup(r, r.boards, path+".board", in.Board)
	if board != nil && *board != boardID {
		boardID, groupID = *board, nil
	}
	if in.Group == nil {
		return boardID, groupID
	}
	groupID = lookup(r, r.groups, path+".group", in.Group)
	// A new group with a mistake of its own has a ref but no row
	if groupID == nil || r.groups.after[*groupID] == nil {
		return boardID, nil
	}
	group := r.groups.after[*groupID]
	if board != nil && group.BoardID != boardID {
		r.issues.Add(path+".group", "the group is on another board")
	}
	return group.BoardID, groupID
}

func (r *editRun) service(path string, in *ServiceEdit) {
	id, current, ok := open(r, r.services, path, in.ItemEdit)
	if !ok {
		return
	}
	req := &models.ServiceCreateRequest{MonitoringEnabled: in.MonitoringEnabled}
	boardID, groupID, integrationID, position := r.defaultBoard, (*string)(nil), (*string)(nil), 0
	if current != nil {
		req.Name, req.URL, req.Description, req.CardSize = current.Name, current.URL, current.Description, current.CardSize
		req.Icon, req.IconType, req.IconImagePath = current.Icon, current.IconType, current.IconImagePath
		if req.MonitoringEnabled == nil {
			req.MonitoringEnabled = &current.MonitoringEnabled
		}
		boardID, groupID, integrationID, position = current.BoardID, current.GroupID, current.IntegrationID, current.Position
	} else {
		position = r.nextTile()
	}
	set(&req.Name, trimmed(in.Name))
	set(&req.Description, in.Description)
	set(&req.CardSize, in.CardSize)
	if url := trimmed(in.URL); url != nil {
		req.URL = restored(*url, req.URL)
	}
	if icon := trimmed(in.Icon); icon != nil && *icon != "" {
		req.Icon, req.IconType = *icon, models.IconTypeEmoji
	}
	if url := trimmed(in.IconURL); url != nil {
		image := restored(*url, req.IconImagePath)
		req.IconType = models.IconTypeEmoji
		switch {
		case current != nil && image == current.IconImagePath && current.IconType == models.IconTypeImageUpload:
			// The file of an uploaded icon, as get_dashboard shows it
			req.IconType = current.IconType
		case image != "":
			req.IconType, req.IconImagePath = models.IconTypeImageURL, image
		}
	}

	service, err := newService(req, current == nil || req.URL != current.URL)
	if err != nil {
		r.fail(path, err)
		return
	}
	boardID, groupID = r.place(path, &in.TileEdit, boardID, groupID)
	if in.Integration != nil {
		integrationID = lookup(r, r.integrations, path+".integration", in.Integration)
	}
	r.position(path, &position, in.Position)
	service.ID, service.UserID = id, r.user.ID
	service.BoardID, service.GroupID, service.IntegrationID, service.Position = boardID, groupID, integrationID, position
	if current != nil {
		service.Status, service.ResponseTime = current.Status, current.ResponseTime
	}
	r.services.after[id] = service
}

func (r *editRun) widget(path string, in *WidgetEdit) {
	id, current, ok := open(r, r.widgets, path, in.ItemEdit)
	if !ok {
		return
	}
	req := &models.WidgetRequest{Type: in.Type, Title: in.Title, CardSize: in.CardSize, RefreshSeconds: in.RefreshSeconds, Enabled: in.Enabled}
	if in.Integration != nil {
		req.IntegrationID = new("")
		if integration := lookup(r, r.integrations, path+".integration", in.Integration); integration != nil {
			req.IntegrationID = integration
		} else if *in.Integration != "" {
			return // reported already
		}
	}
	typ := strings.TrimSpace(in.Type)
	if current != nil {
		typ = current.Type
	}
	// Sent back as it was shown is the same as left out
	given, err := json.Marshal(in.Config)
	if err != nil {
		r.fail(path+".config", err)
		return
	}
	if current != nil && sameJSON(given, shownConfig(*current)) {
		in.Config = nil
	}
	if in.Config != nil {
		if req.Config, ok = r.config(path+".config", typ, in.Config, current); !ok {
			return
		}
	}

	// The checks of the widget service, with the groups and integrations as
	// this edit leaves them
	checks := &WidgetService{groups: importedGroups(r.groups.after), integrations: importedIntegrations(r.integrations.after)}
	widget, err := checks.apply(r.ctx, r.user.ID, r.isAdmin, req, current)
	if err != nil {
		r.fail(path, err)
		return
	}
	if current == nil {
		widget.ID, widget.BoardID, widget.Position = id, r.defaultBoard, r.nextTile()
	}
	r.unknownSettings(path+".config", in.Config, widget.Config, current)
	widget.BoardID, widget.GroupID = r.place(path, &in.TileEdit, widget.BoardID, widget.GroupID)
	r.position(path, &widget.Position, in.Position)
	r.widgets.after[id] = widget
}

// config prepares the config an assistant gives a widget: with what it was
// not shown put back, and refs of new integrations as IDs
func (r *editRun) config(path, typ string, given map[string]any, current *models.Widget) (json.RawMessage, bool) {
	var shown any
	if current != nil {
		masked := *current
		redact(&masked)                           // a masked value goes back only through the widget type
		_ = json.Unmarshal(masked.Config, &shown) // not JSON: nothing to restore
	}
	config, err := json.Marshal(widgets.RestoreURLSecrets(given, shown))
	if err != nil {
		r.fail(path, err)
		return nil, false
	}
	widgetType, _ := widgets.Get(typ)
	lister, ok := widgetType.(widgets.ConfigIntegrations)
	if !ok {
		return config, true
	}
	var had []string
	if current != nil {
		had = lister.IntegrationIDs(current.Config)
	}
	ids := []string{}
	for _, ref := range lister.IntegrationIDs(config) {
		// One that was deleted since is still in the config: drop it
		if _, ok := r.integrations.find(ref); !ok && slices.Contains(had, ref) {
			continue
		}
		if id := lookup(r, r.integrations, path+".integrations", &ref); id != nil {
			ids = append(ids, *id)
		}
	}
	if config, err = lister.SetIntegrationIDs(config, ids); err != nil {
		r.issues.Add(path, "must be a JSON object")
		return nil, false
	}
	return config, true
}

// unknownSettings reports settings the widget type doesn't have. Its
// validation drops those without a word, so an assistant would not know.
func (r *editRun) unknownSettings(path string, given map[string]any, saved json.RawMessage, current *models.Widget) {
	var known, stored map[string]any
	_ = json.Unmarshal(saved, &known) // just encoded by the widget type
	if current != nil {
		_ = json.Unmarshal(current.Config, &stored) // a setting of an older version may go
	}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		_, isKnown := known[name]
		_, wasStored := stored[name]
		if !isKnown && !wasStored {
			r.issues.Add(path+"."+name, "this type of widget has no such setting; it has: %s", strings.Join(slices.Sorted(maps.Keys(known)), ", "))
		}
	}
}

func (r *editRun) editPreferences(in *PreferencesEdit) {
	issues := len(r.issues)
	// The same fields under the same names
	var given dashdoc.Preferences
	raw, err := json.Marshal(in)
	if err == nil {
		err = json.Unmarshal(raw, &given)
	}
	if err != nil {
		r.fail("preferences", err)
		return
	}

	if given.StatusStrip != nil {
		for i := range given.StatusStrip.Chips {
			r.chip(dashdoc.Path("preferences.status_strip.chips", i, ""), &given.StatusStrip.Chips[i])
		}
	}
	if background := given.ThemeBackground; background != nil && *background != "" && r.stored.ThemeBackground != nil {
		if *background = restored(*background, *r.stored.ThemeBackground); *background == *r.stored.ThemeBackground {
			given.ThemeBackground = nil // also an uploaded one, which has no URL
		}
	}
	followLayout := given.GroupDisplay != nil && *given.GroupDisplay == ""
	if followLayout {
		given.GroupDisplay = nil
	}
	r.themeMode(&given)

	// Chips have IDs by now, and every ID is its own ref
	request, _ := r.editor.planPreferences(&given, ownRefs(r.integrations.after), ownRefs(r.widgets.after), &r.issues)
	request.FollowLayout = followLayout
	if len(r.issues) == issues {
		r.preferences.after[r.stored.ID] = withPreferences(*r.stored, request)
	}
}

// chip turns the ref of a status chip into an ID and checks its number exists
func (r *editRun) chip(path string, chip *dashdoc.Chip) {
	switch chip.Source {
	case dashdoc.ChipSourceIntegration:
		id := lookup(r, r.integrations, path+".ref", &chip.Ref)
		if id == nil || r.integrations.after[*id] == nil {
			return
		}
		chip.Ref = *id
		if kind, ok := integrations.Get(r.integrations.after[*id].Kind); ok {
			var keys []string
			for _, kpi := range kind.Meta().KPIs {
				keys = append(keys, kpi.Key)
			}
			has := models.StatusChip{Source: chip.Source, ID: chip.Ref, KPI: chip.KPI}
			if !slices.Contains(keys, chip.KPI) && !slices.Contains(r.stored.StatusStrip.Chips, has) {
				r.issues.Add(path+".kpi", "%s has no number %q; it has: %s", kind.Meta().Name, chip.KPI, strings.Join(keys, ", "))
			}
		}
	case dashdoc.ChipSourceWidget:
		if id := lookup(r, r.widgets, path+".ref", &chip.Ref); id != nil {
			chip.Ref = *id
		}
	default:
		r.issues.Add(path+".source", "must be %q or %q", dashdoc.ChipSourceIntegration, dashdoc.ChipSourceWidget)
	}
}

// themeMode keeps the mode and the preset together as the theme settings do
// (frontend/lib/theme-presets.ts): a preset exists in one mode and brings
// its own accent, and another mode goes back to the default preset
func (r *editRun) themeMode(p *dashdoc.Preferences) {
	// Sent along unchanged is the same as left out
	if p.ThemePreset != nil && *p.ThemePreset == r.stored.ThemePreset {
		p.ThemePreset = nil
	}
	if p.ThemeMode != nil && *p.ThemeMode == r.stored.ThemeMode {
		p.ThemeMode = nil
	}
	switch {
	case p.ThemePreset != nil:
		mode := models.ThemePresetMode(*p.ThemePreset)
		if mode == "" {
			return
		}
		if p.ThemeMode != nil && *p.ThemeMode != mode {
			r.issues.Add("preferences.theme_mode", "the preset %s is %s", *p.ThemePreset, mode)
		}
		p.ThemeMode = &mode
		if p.ThemeAccentColor == nil {
			p.ThemeAccentColor = new("")
		}
	case p.ThemeMode != nil && *p.ThemeMode != models.ThemePresetMode(r.stored.ThemePreset):
		p.ThemePreset = new(models.DefaultThemePreset)
	}
}

func ownRefs[R any](rows map[string]*R) map[string]string {
	refs := make(map[string]string, len(rows))
	for id := range rows {
		refs[id] = id
	}
	return refs
}

func trimmed(value *string) *string {
	if value == nil {
		return nil
	}
	return new(strings.TrimSpace(*value))
}

// created maps the refs of the edit to the IDs their rows got, by list
func (r *editRun) created() map[string]map[string]string {
	created := map[string]map[string]string{
		"boards": r.boards.refs, "groups": r.groups.refs, "integrations": r.integrations.refs, "services": r.services.refs, "widgets": r.widgets.refs,
	}
	maps.DeleteFunc(created, func(_ string, refs map[string]string) bool { return len(refs) == 0 })
	return created
}

// writes lists what has to be written to get from before to after
func (r *editRun) writes() ([]repository.RowWrite, error) {
	var all []repository.RowWrite
	for _, table := range []func(*editRun) ([]repository.RowWrite, error){
		tableWrites(r.boards), tableWrites(r.groups), tableWrites(r.integrations),
		tableWrites(r.services), tableWrites(r.widgets), tableWrites(r.preferences),
	} {
		writes, err := table(r)
		if err != nil {
			return nil, err
		}
		all = append(all, writes...)
	}
	return all, nil
}

func tableWrites[R any](rows *rowSet[R]) func(*editRun) ([]repository.RowWrite, error) {
	return func(r *editRun) ([]repository.RowWrite, error) {
		var writes []repository.RowWrite
		for id := range rows.before {
			if rows.after[id] == nil {
				writes = append(writes, repository.RowWrite{Kind: repository.RowDelete, Table: rows.table, ID: id})
			}
		}
		for id, row := range rows.after {
			columns, err := rowColumns(row)
			if err != nil {
				return nil, err
			}
			write := repository.RowWrite{Kind: repository.RowInsert, Table: rows.table, ID: id, Columns: columns}
			if before := rows.before[id]; before != nil {
				stored, err := rowColumns(before)
				if err != nil {
					return nil, err
				}
				write.Kind = repository.RowUpdate
				maps.DeleteFunc(columns, func(name string, value json.RawMessage) bool { return sameJSON(value, stored[name]) })
			}
			if rows.table == repository.TableIntegrations {
				if credentials, ok := r.credentials[id]; ok {
					columns["credentials_enc"] = credentials
				}
			}
			if len(columns) > 0 {
				writes = append(writes, write)
			}
		}
		return writes, nil
	}
}

// rowColumns turns a model into the columns of its table: their JSON names
// are the same. The database fills in the times.
func rowColumns(model any) (models.Row, error) {
	raw, err := json.Marshal(model)
	if err != nil {
		return nil, fmt.Errorf("failed to encode a row: %w", err)
	}
	var row models.Row
	if err := json.Unmarshal(raw, &row); err != nil {
		return nil, fmt.Errorf("failed to encode a row: %w", err)
	}
	for _, name := range []string{"has_credentials", "created_at", "updated_at"} {
		delete(row, name)
	}
	return row, nil
}
