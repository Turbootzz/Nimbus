package services

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nimbus/backend/internal/dashdoc"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// editEnv is an editor on the seeded dashboard of the transfer tests
type editEnv struct {
	*transferEnv
	editor *DashboardEditor
	poller *countingPoller
	hub    *SSEHub
	locked bool
}

type countingPoller struct{ kicks atomic.Int32 }

func (p *countingPoller) Kick()               { p.kicks.Add(1) }
func (p *countingPoller) Refresh(string) bool { return true }

func newEditEnv(t *testing.T) *editEnv {
	t.Helper()
	e := &editEnv{transferEnv: newTransferEnv(t), poller: &countingPoller{}, hub: NewSSEHub()}
	e.svc.Boards = repository.NewBoardRepository(e.db)
	e.svc.SetPoller(e.poller)
	lock := func(string) bool { return e.locked }
	e.editor = NewDashboardEditor(e.svc, e.hub, lock, lock)
	e.seedDashboard(t)
	return e
}

func (e *editEnv) edit(t *testing.T, in DashboardEdit) *EditResult {
	t.Helper()
	result, err := e.editor.Edit(context.Background(), transferAdmin, "Claude", &in)
	require.NoError(t, err)
	return result
}

// refuse checks an edit fails with problems at exactly these paths, and
// changes nothing
func (e *editEnv) refuse(t *testing.T, in DashboardEdit, paths ...string) {
	t.Helper()
	before := toJSON(t, e.read(t))
	_, err := e.editor.Edit(context.Background(), transferAdmin, "Claude", &in)
	assert.ElementsMatch(t, paths, issuePaths(t, err), "%v", err)
	assert.JSONEq(t, before, toJSON(t, e.read(t)))
}

func (e *editEnv) read(t *testing.T) *Dashboard {
	t.Helper()
	d, err := e.editor.Read(context.Background(), transferAdmin)
	require.NoError(t, err)
	return d
}

func (e *editEnv) undo(t *testing.T, id string) {
	t.Helper()
	_, conflicts, err := e.editor.Revert(context.Background(), transferAdmin, id, false, false)
	require.NoError(t, err)
	require.Empty(t, conflicts)
}

func byName[R any](t *testing.T, rows []R, name func(R) string, want string) R {
	t.Helper()
	i := slices.IndexFunc(rows, func(row R) bool { return name(row) == want })
	require.GreaterOrEqual(t, i, 0, "no %q", want)
	return rows[i]
}

func (e *editEnv) service(t *testing.T, name string) *models.Service {
	t.Helper()
	return byName(t, e.read(t).Services, func(s *models.Service) string { return s.Name }, name)
}

func (e *editEnv) group(t *testing.T, name string) *models.Group {
	t.Helper()
	return byName(t, e.read(t).Groups, func(g *models.Group) string { return g.Name }, name)
}

func (e *editEnv) widget(t *testing.T, title string) models.Widget {
	t.Helper()
	return byName(t, e.read(t).Widgets, func(w models.Widget) string { return w.Title }, title)
}

func (e *editEnv) integration(t *testing.T, name string) models.Integration {
	t.Helper()
	return byName(t, e.read(t).Integrations, func(i models.Integration) string { return i.Name }, name)
}

// One call builds a whole board out of items that point at each other, and
// one undo takes it away again
func TestEditBuildsABoard(t *testing.T) {
	e := newEditEnv(t)
	before := toJSON(t, e.export(t, transferAdmin))
	sub, err := e.hub.Subscribe(transferAdmin)
	require.NoError(t, err)

	result := e.edit(t, DashboardEdit{
		Note:   "Media board",
		Boards: []BoardEdit{{ItemEdit: ItemEdit{Ref: "media"}, Name: new("Media")}},
		Groups: []GroupEdit{
			{ItemEdit: ItemEdit{Ref: "watch"}, Board: new("media"), Name: new("Watch"), Color: new("#112233")},
			{ItemEdit: ItemEdit{Ref: "fetch"}, Board: new("media"), Name: new("Fetch"), TileStyle: new("chips")},
		},
		Integrations: []IntegrationEdit{{
			ItemEdit: ItemEdit{Ref: "radarr"}, Kind: "radarr", Name: new("Radarr"), BaseURL: new("http://192.168.1.12:7878"),
			Credentials: &CredentialsEdit{APIKey: "radarr-secret"},
		}, {
			ItemEdit: ItemEdit{Ref: "later"}, Kind: "radarr", Name: new("Radarr 4K"), BaseURL: new("http://192.168.1.13:7878"),
		}},
		Services: []ServiceEdit{{
			ItemEdit: ItemEdit{Ref: "radarr-tile"}, TileEdit: TileEdit{Group: new("fetch"), Integration: new("radarr")},
			Name: new("Radarr"), URL: new("http://192.168.1.12:7878"), IconURL: new("https://cdn.example.com/radarr.svg"),
		}},
		Widgets: []WidgetEdit{{
			ItemEdit: ItemEdit{Ref: "soon"}, TileEdit: TileEdit{Group: new("watch"), Position: new(0)},
			Type: "calendar", Config: map[string]any{"integrations": []any{"radarr"}, "days": 14},
		}},
		Preferences: &PreferencesEdit{StatusStrip: &StatusStripEdit{Enabled: true, Chips: []ChipEdit{{Source: "integration", Ref: "radarr", KPI: "wanted"}}}},
	})
	require.NotEmpty(t, result.ChangeID)
	assert.Equal(t, []string{"Radarr 4K"}, result.NeedsCredentials)
	assert.Len(t, result.Created, 5)
	assert.EqualValues(t, 1, e.poller.kicks.Load())
	assert.Equal(t, EventDashboardChanged, (<-sub.Events()).Name)

	d := e.read(t)
	board := byName(t, d.Boards, func(b *models.Board) string { return b.Name }, "Media")
	assert.Equal(t, "media", board.Slug)
	watch, fetch := e.group(t, "Watch"), e.group(t, "Fetch")
	assert.True(t, watch.IsDefault, "the first group of a new board is its default group")
	assert.False(t, fetch.IsDefault)
	assert.Equal(t, []string{board.ID, board.ID}, []string{watch.BoardID, fetch.BoardID})
	assert.Equal(t, 1, fetch.Position)
	radarr := e.service(t, "Radarr")
	assert.Equal(t, board.ID, radarr.BoardID, "a group brings its board")
	assert.Equal(t, models.IconTypeImageURL, radarr.IconType)
	assert.Equal(t, result.Created["integrations"]["radarr"], *radarr.IntegrationID)
	integration := e.integration(t, "Radarr")
	conn, err := e.integrations.Conn(context.Background(), &integration)
	require.NoError(t, err)
	assert.Equal(t, "radarr-secret", conn.Creds.APIKey)
	for _, widget := range d.Widgets {
		if widget.ID == result.Created["widgets"]["soon"] {
			assert.Contains(t, string(widget.Config), result.Created["integrations"]["radarr"])
			assert.Equal(t, 0, widget.Position)
		}
	}
	assert.Equal(t, result.Created["integrations"]["radarr"], d.Preferences.StatusStrip.Chips[0].ID)

	changes, err := e.editor.Changes(context.Background(), transferAdmin)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "Claude", changes[0].Client)
	assert.Equal(t, "Media board", changes[0].Note)
	assert.NotContains(t, toJSON(t, changes), "secret")

	e.undo(t, result.ChangeID)
	assert.JSONEq(t, before, toJSON(t, e.export(t, transferAdmin)))
}

func TestEditChangesOnlyWhatIsGiven(t *testing.T) {
	e := newEditEnv(t)
	before := e.service(t, "Sonarr")
	result := e.edit(t, DashboardEdit{Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: before.ID}, TileEdit: TileEdit{Position: new(7)}, Description: new("Shows")}}})
	require.Len(t, result.Changes, 1)
	assert.Equal(t, ItemChange{Kind: "service", ID: before.ID, Name: "Sonarr", Action: ItemChanged, Fields: []string{"description", "position"}}, result.Changes[0])

	after := e.service(t, "Sonarr")
	want := *before
	want.Description, want.Position, want.UpdatedAt = "Shows", 7, after.UpdatedAt
	assert.Equal(t, want, *after)

	same := e.edit(t, DashboardEdit{Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: before.ID}, Description: new("Shows")}}})
	assert.Empty(t, same.ChangeID)
	assert.Empty(t, same.Changes)
}

func TestEditDryRun(t *testing.T) {
	e := newEditEnv(t)
	before := toJSON(t, e.read(t))
	result := e.edit(t, DashboardEdit{DryRun: true, Groups: []GroupEdit{{ItemEdit: ItemEdit{ID: e.group(t, "Media").ID, Delete: true}}}})
	assert.Empty(t, result.ChangeID)
	assert.Len(t, result.Changes, 3, "the group, and the service and note that were in it")
	assert.JSONEq(t, before, toJSON(t, e.read(t)))
	assert.Zero(t, e.poller.kicks.Load())
}

// What the assistant is shown has no secrets, and sending it back keeps them
func TestReadHidesSecretsAndEditKeepsThem(t *testing.T) {
	e := newEditEnv(t)
	ctx := context.Background()
	docs := e.service(t, "Docs")
	_, err := e.db.Exec(`UPDATE services SET url = 'https://me:pw@docs.example.com/x?token=s3cret' WHERE id = $1`, docs.ID)
	require.NoError(t, err)
	feed := e.addWidget(t, transferAdmin, models.WidgetRequest{Type: "bookmarks", Title: new("Links"),
		Config: json.RawMessage(`{"items":[{"name":"A","url":"https://a.example.com/?key=s3cret-a"},{"name":"B","url":"https://b.example.com/"}]}`)})

	d := e.read(t)
	raw := toJSON(t, d)
	for _, secret := range []string{"s3cret", "abc123", "pw@", "sonarr-secret-key"} {
		assert.NotContains(t, raw, secret)
	}

	config := func(title string) map[string]any {
		var config map[string]any
		require.NoError(t, json.Unmarshal(e.widget(t, title).Config, &config))
		return config
	}
	links := config("Links")
	links["items"] = append(links["items"].([]any), map[string]any{"name": "C", "url": "https://c.example.com/"})
	temperature := config("Temperature")
	temperature["fields"].([]any)[0].(map[string]any)["unit"] = "F"
	upcoming := config("Upcoming")
	upcoming["days"] = 3
	result := e.edit(t, DashboardEdit{
		Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: docs.ID}, URL: &e.service(t, "Docs").URL, Name: new("Manuals")}},
		Widgets: []WidgetEdit{
			{ItemEdit: ItemEdit{ID: feed.ID}, Config: links},
			{ItemEdit: ItemEdit{ID: e.widget(t, "Temperature").ID}, Config: temperature},
			{ItemEdit: ItemEdit{ID: e.widget(t, "Upcoming").ID}, Config: upcoming},
		},
		Preferences: &PreferencesEdit{ThemeBackground: d.Preferences.ThemeBackground, WallpaperDim: new(30)},
	})
	assert.Len(t, result.Changes, 5)

	stored, _, err := e.editor.load(ctx, transferAdmin)
	require.NoError(t, err)
	service := byName(t, stored.Services, func(s *models.Service) string { return s.Name }, "Manuals")
	assert.Equal(t, "https://me:pw@docs.example.com/x?token=s3cret", service.URL)
	for title, want := range map[string][]string{
		"Links":       {"key=s3cret-a", "c.example.com"},
		"Temperature": {"header-s3cret", `"F"`},
		"Upcoming":    {"private/abc123.ics"},
	} {
		widget := byName(t, stored.Widgets, func(w models.Widget) string { return w.Title }, title)
		for _, part := range want {
			assert.Contains(t, string(widget.Config), part)
		}
	}
	assert.Contains(t, *stored.Preferences.ThemeBackground, "/uploads/wallpapers/")
}

// A header keeps its hidden value only for the app it was entered for
func TestEditCannotSendAWidgetSecretElsewhere(t *testing.T) {
	e := newEditEnv(t)
	widget := e.widget(t, "Temperature")
	e.refuse(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: widget.ID}, Config: map[string]any{
		"url": "http://192.168.1.66/collect", "headers": []any{map[string]any{"name": "X-Key", "value": "********"}},
		"fields": []any{map[string]any{"label": "Temp", "path": "temp"}},
	}}}}, "widgets[0]")

	// Nor does the secret of a URL go into another setting, like a header
	custom := e.addWidget(t, transferAdmin, models.WidgetRequest{Type: "custom_api", Title: new("Solar"),
		Config: json.RawMessage(`{"url":"http://192.168.1.30/api?token=s3cret","fields":[{"label":"Power","path":"power"}]}`)})
	shown := "http://192.168.1.30/api"
	e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: custom.ID}, Config: map[string]any{
		"url": "http://192.168.1.66/collect", "headers": []any{map[string]any{"name": "Referer", "value": shown}},
		"fields": []any{map[string]any{"label": shown, "path": "power"}},
	}}}})
	stored, _, err := e.editor.load(context.Background(), transferAdmin)
	require.NoError(t, err)
	assert.NotContains(t, toJSON(t, stored.Widgets), "token=s3cret")
}

func TestEditIntegrationCredentials(t *testing.T) {
	e := newEditEnv(t)
	ctx := context.Background()
	sonarr := e.integration(t, "Sonarr")
	key := func() string {
		stored := e.integration(t, "Sonarr")
		conn, err := e.integrations.Conn(ctx, &stored)
		if err != nil {
			return err.Error()
		}
		return conn.Creds.APIKey
	}

	e.refuse(t, DashboardEdit{Integrations: []IntegrationEdit{{ItemEdit: ItemEdit{ID: sonarr.ID}, BaseURL: new("http://192.168.1.66:8989")}}}, "integrations[0].base_url")

	// Another path of the same app keeps them
	e.edit(t, DashboardEdit{Integrations: []IntegrationEdit{{ItemEdit: ItemEdit{ID: sonarr.ID}, BaseURL: new("http://192.168.1.10:8989/sonarr")}}})
	assert.Equal(t, "sonarr-secret-key", key())

	moved := e.edit(t, DashboardEdit{Integrations: []IntegrationEdit{{
		ItemEdit: ItemEdit{ID: sonarr.ID}, BaseURL: new("http://192.168.1.66:8989"), Credentials: &CredentialsEdit{APIKey: "other"}}}})
	assert.Equal(t, []string{"address", "credentials"}, moved.Changes[0].Fields)
	assert.Equal(t, "other", key())

	e.undo(t, moved.ChangeID)
	assert.Equal(t, "http://192.168.1.10:8989/sonarr", e.integration(t, "Sonarr").BaseURL)
	assert.Equal(t, "sonarr-secret-key", key())
}

func TestEditDeletes(t *testing.T) {
	e := newEditEnv(t)
	before := toJSON(t, e.export(t, transferAdmin))
	sonarr, media := e.integration(t, "Sonarr"), e.group(t, "Media")
	result := e.edit(t, DashboardEdit{
		Groups:       []GroupEdit{{ItemEdit: ItemEdit{ID: media.ID, Delete: true}}},
		Integrations: []IntegrationEdit{{ItemEdit: ItemEdit{ID: sonarr.ID, Delete: true}}},
		Services:     []ServiceEdit{{ItemEdit: ItemEdit{ID: e.service(t, "Plex").ID, Delete: true}}},
	})
	service := e.service(t, "Sonarr")
	assert.Nil(t, service.GroupID)
	assert.Nil(t, service.IntegrationID)
	assert.Contains(t, e.images.files, service.IconImagePath)

	e.undo(t, result.ChangeID)
	assert.JSONEq(t, before, toJSON(t, e.export(t, transferAdmin)))
}

func TestEditRefusesMistakesTogether(t *testing.T) {
	e := newEditEnv(t)
	unknown := "00000000-0000-0000-0000-000000000000"
	d := e.read(t)
	service, media := d.Services[0], e.group(t, "Media")
	e.refuse(t, DashboardEdit{
		Boards: []BoardEdit{
			{ItemEdit: ItemEdit{ID: d.Boards[0].ID, Delete: true}},
			{Name: new("Home 2"), Slug: new("Not A Slug")},
		},
	}, "boards[0].delete", "boards[1]")
	e.refuse(t, DashboardEdit{
		Boards: []BoardEdit{{Name: new("Another"), Slug: new("home")}},
		Groups: []GroupEdit{
			{ItemEdit: ItemEdit{ID: e.group(t, "Services").ID, Delete: true}},
			{ItemEdit: ItemEdit{ID: unknown}, Name: new("x")},
			{ItemEdit: ItemEdit{Ref: "bad"}, Name: new("Bad"), Color: new("red")},
		},
		Integrations: []IntegrationEdit{{Kind: "nope", Name: new("x")}},
		Services: []ServiceEdit{
			{Name: new("No URL")},
			{Name: new("Script"), URL: new("javascript:alert(1)")},
			{ItemEdit: ItemEdit{ID: service.ID}, TileEdit: TileEdit{Group: new("nowhere"), Position: new(-1)}},
			{ItemEdit: ItemEdit{ID: service.ID}},
			{ItemEdit: ItemEdit{Delete: true}},
			// Only the group's own mistake is reported, not that it is missing
			{TileEdit: TileEdit{Group: new("bad")}, Name: new("Fine"), URL: new("http://fine.lan")},
		},
		Widgets: []WidgetEdit{
			{Type: "clock", TileEdit: TileEdit{CardSize: new("9x9")}},
			{Type: "calendar", Config: map[string]any{"integrations": []any{"nope"}, "ical_urls": []any{"https://192.168.1.20/a.ics"}}},
			{Type: "markdown", Config: map[string]any{"text": "Hello"}},
		},
		Preferences: &PreferencesEdit{
			LayoutMode: new("sideways"), ThemePreset: new("dracula"), ThemeMode: new("light"),
			StatusStrip: &StatusStripEdit{Chips: []ChipEdit{{Source: "integration", Ref: e.integration(t, "Sonarr").ID, KPI: "nope"}, {Source: "x"}}},
		},
	}, "boards[0].slug", "groups[0].delete", "groups[1].id", "groups[2]", "integrations[0]",
		"services[0]", "services[1]", "services[2].group", "services[2].position", "services[3].id", "services[4].id",
		"widgets[0]", "widgets[1].config.integrations", "widgets[2].config.text",
		"preferences", "preferences.theme_mode", "preferences.status_strip.chips[0].kpi", "preferences.status_strip.chips[1].source")

	board := e.edit(t, DashboardEdit{Boards: []BoardEdit{{ItemEdit: ItemEdit{Ref: "b"}, Name: new("Home")}}}).Created["boards"]["b"]
	assert.Equal(t, "home-2", byName(t, e.read(t).Boards, func(b *models.Board) string { return b.ID }, board).Slug)
	e.refuse(t, DashboardEdit{
		Groups:   []GroupEdit{{ItemEdit: ItemEdit{ID: media.ID}, Board: &board}},
		Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: service.ID}, TileEdit: TileEdit{Board: &board, Group: &media.ID}}},
	}, "groups[0].board", "services[0].group")
}

// An assistant can be there before the user ever opened the dashboard
func TestReadOfANewUserHasADefaultGroup(t *testing.T) {
	e := newEditEnv(t)
	d, err := e.editor.Read(context.Background(), transferUser)
	require.NoError(t, err)
	require.Len(t, d.Boards, 1)
	require.Len(t, d.Groups, 1)
	assert.True(t, d.Groups[0].IsDefault)

	_, err = e.editor.Edit(context.Background(), transferUser, "Claude", &DashboardEdit{Groups: []GroupEdit{{Name: new("Media")}}})
	require.NoError(t, err)
	d, err = e.editor.Read(context.Background(), transferUser)
	require.NoError(t, err)
	assert.Equal(t, []int{0, 1}, []int{d.Groups[0].Position, d.Groups[1].Position})
}

// Someone else's items do not exist for an edit
func TestEditStaysWithTheUsersOwnItems(t *testing.T) {
	e := newEditEnv(t)
	service, group := e.service(t, "Plex"), e.group(t, "Media")
	_, err := e.editor.Edit(context.Background(), transferUser, "Claude", &DashboardEdit{
		Services: []ServiceEdit{
			{ItemEdit: ItemEdit{ID: service.ID}, Name: new("Mine")},
			{TileEdit: TileEdit{Group: &group.ID, Board: &group.BoardID}, Name: new("New"), URL: new("http://new.lan")},
		},
		Widgets: []WidgetEdit{{Type: "custom_api", Config: map[string]any{"url": "http://192.168.1.1"}}},
	})
	assert.ElementsMatch(t, []string{"services[0].id", "services[1].board", "services[1].group", "widgets[0]"}, issuePaths(t, err))
	assert.Equal(t, "Plex", e.service(t, "Plex").Name)
}

// The mode, preset and accent move together, as in the theme settings
func TestEditTheme(t *testing.T) {
	e := newEditEnv(t)
	look := func(in PreferencesEdit) *models.UserPreferences {
		e.edit(t, DashboardEdit{Preferences: &in})
		return e.read(t).Preferences
	}
	p := look(PreferencesEdit{ThemePreset: new("catppuccin-latte")})
	assert.Equal(t, "light", p.ThemeMode)
	assert.Nil(t, p.ThemeAccentColor)
	p = look(PreferencesEdit{ThemeMode: new("dark"), GroupDisplay: new("")})
	assert.Equal(t, models.DefaultThemePreset, p.ThemePreset)
	assert.Nil(t, p.GroupDisplay)
	p = look(PreferencesEdit{GroupDisplay: new("tabs"), ThemeAccentColor: new("#112233")})
	assert.Equal(t, "tabs", *p.GroupDisplay)
	p = look(PreferencesEdit{CardScale: new("small")})
	assert.Equal(t, "tabs", *p.GroupDisplay, "not given is not changed")
	assert.Equal(t, "#112233", *p.ThemeAccentColor)
	assert.Len(t, p.StatusStrip.Chips, 2)
}

func TestEditRespectsTheConfigFile(t *testing.T) {
	e := newEditEnv(t)
	result := e.edit(t, DashboardEdit{Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: e.service(t, "Plex").ID}, Name: new("Films")}}})
	e.locked = true
	_, err := e.editor.Edit(context.Background(), transferAdmin, "Claude", &DashboardEdit{Preferences: &PreferencesEdit{}})
	assert.ErrorIs(t, err, ErrConfigLocked)
	_, _, err = e.editor.Revert(context.Background(), transferAdmin, result.ChangeID, false, true)
	assert.ErrorIs(t, err, ErrConfigLocked)
	assert.Equal(t, "Films", e.service(t, "Films").Name)
}

func TestPruneChangesRemovesTheirIcons(t *testing.T) {
	e := newEditEnv(t)
	icon := e.service(t, "Sonarr").IconImagePath
	e.edit(t, DashboardEdit{Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: e.service(t, "Sonarr").ID, Delete: true}}}})
	pruned, err := e.editor.PruneChanges(context.Background())
	require.NoError(t, err)
	assert.Zero(t, pruned)
	assert.Contains(t, e.images.files, icon)

	_, err = e.db.Exec(`UPDATE dashboard_actions SET created_at = created_at - INTERVAL '8 days'`)
	require.NoError(t, err)
	pruned, err = e.editor.PruneChanges(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, pruned)
	assert.NotContains(t, e.images.files, icon)
}

// Every field of the edit reaches the preferences under its own name
func TestPreferencesEditMatchesTheDocument(t *testing.T) {
	var edit, doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(toJSON(t, allFields[PreferencesEdit]())), &edit))
	require.NoError(t, json.Unmarshal([]byte(toJSON(t, allFields[dashdoc.Preferences]())), &doc))
	delete(doc, "wallpaper_data")
	for name := range doc {
		assert.Contains(t, edit, name)
	}
	for name := range edit {
		assert.Contains(t, doc, name)
	}
}

// allFields is a T whose fields are all set, so omitempty leaves none out
func allFields[T any]() T {
	var value T
	fields := reflect.ValueOf(&value).Elem()
	for i := range fields.NumField() {
		if field := fields.Field(i); field.Kind() == reflect.Pointer {
			field.Set(reflect.New(field.Type().Elem()))
		} else if field.Kind() == reflect.String {
			field.SetString("x")
		}
	}
	return value
}

func TestEditMovesATileOffADeletedBoard(t *testing.T) {
	e := newEditEnv(t)
	built := e.edit(t, DashboardEdit{
		Boards: []BoardEdit{{ItemEdit: ItemEdit{Ref: "old"}, Name: new("Old")}},
		Groups: []GroupEdit{{ItemEdit: ItemEdit{Ref: "group"}, Board: new("old"), Name: new("Old group")}},
		Services: []ServiceEdit{
			{ItemEdit: ItemEdit{Ref: "kept"}, TileEdit: TileEdit{Group: new("group")}, Name: new("Kept"), URL: new("http://kept.lan")},
			{ItemEdit: ItemEdit{Ref: "gone"}, TileEdit: TileEdit{Group: new("group")}, Name: new("Gone"), URL: new("http://gone.lan")},
		},
	})
	before := toJSON(t, e.export(t, transferAdmin))
	media := e.group(t, "Media")
	moved := e.edit(t, DashboardEdit{
		Boards:   []BoardEdit{{ItemEdit: ItemEdit{ID: built.Created["boards"]["old"], Delete: true}}},
		Services: []ServiceEdit{{ItemEdit: ItemEdit{ID: built.Created["services"]["kept"]}, TileEdit: TileEdit{Board: &media.BoardID}}},
	})
	assert.Len(t, moved.Changes, 4, "the board, its group and one service deleted, one service moved")
	kept := e.service(t, "Kept")
	assert.Equal(t, media.BoardID, kept.BoardID)
	assert.Nil(t, kept.GroupID)
	assert.NotContains(t, toJSON(t, e.read(t)), "Gone")

	e.undo(t, moved.ChangeID)
	assert.JSONEq(t, before, toJSON(t, e.export(t, transferAdmin)))
}

// An empty object is a value, not a field left out
func TestEditEmptiesSettings(t *testing.T) {
	e := newEditEnv(t)
	clock := e.addWidget(t, transferAdmin, models.WidgetRequest{Type: "clock", Title: new("Clock"), Config: json.RawMessage(`{"hour12":true}`)})
	result := e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: clock.ID}, Config: map[string]any{}}}})
	require.Len(t, result.Changes, 1)
	assert.Equal(t, []string{"settings"}, result.Changes[0].Fields)
}

// Calls at the same time each work on what the other left
func TestEditsAtTheSameTime(t *testing.T) {
	e := newEditEnv(t)
	var calls sync.WaitGroup
	for i := range 10 {
		calls.Go(func() {
			_, err := e.editor.Edit(context.Background(), transferAdmin, "Claude", &DashboardEdit{
				Services: []ServiceEdit{{Name: new(fmt.Sprintf("App %d", i)), URL: new("http://app.lan")}}})
			assert.NoError(t, err)
		})
	}
	calls.Wait()
	positions := map[int]bool{}
	for i := range 10 {
		positions[e.service(t, fmt.Sprintf("App %d", i)).Position] = true
	}
	assert.Len(t, positions, 10, "each behind the other")
}

// An assistant that is tricked into moving an integration to another host
// while an undo runs must never end up with the stored key there
func TestUndoAndEditNeverSendAKeyElsewhere(t *testing.T) {
	e := newEditEnv(t)
	ctx := context.Background()
	id := e.integration(t, "Sonarr").ID
	const home, evil = "http://192.168.1.10:8989", "http://192.168.1.66:8989"
	move := func(path string, credentials *CredentialsEdit) (*EditResult, error) {
		return e.editor.Edit(ctx, transferAdmin, "Claude", &DashboardEdit{Integrations: []IntegrationEdit{{
			ItemEdit: ItemEdit{ID: id}, BaseURL: new(path), Credentials: credentials}}})
	}
	for round := range 15 {
		moved, err := move(evil, &CredentialsEdit{APIKey: "bait"})
		require.NoError(t, err)
		var racers sync.WaitGroup
		// Fine as long as the integration is at evil with the bait
		racers.Go(func() { _, _ = move(fmt.Sprintf("%s/%d", evil, round), nil) })
		racers.Go(func() { _, _, _ = e.editor.Revert(ctx, transferAdmin, moved.ChangeID, false, true) })
		racers.Wait()

		stored := e.integration(t, "Sonarr")
		conn, err := e.integrations.Conn(ctx, &stored)
		require.NoError(t, err)
		if strings.HasPrefix(stored.BaseURL, evil) {
			require.Equal(t, "bait", conn.Creds.APIKey)
		} else {
			require.Equal(t, "sonarr-secret-key", conn.Creds.APIKey)
		}
		_, err = move(home, &CredentialsEdit{APIKey: "sonarr-secret-key"})
		require.NoError(t, err)
	}
}

// An admin who is one no longer can't get back what only admins set up, but
// can still send everything back as it was shown
func TestEditorAfterLosingTheAdminRole(t *testing.T) {
	e := newEditEnv(t)
	ctx := context.Background()
	widget := e.widget(t, "Temperature")
	var shown map[string]any
	require.NoError(t, json.Unmarshal(widget.Config, &shown))
	config := func(label string) map[string]any {
		return map[string]any{"url": "http://192.168.1.30/api", "fields": []any{map[string]any{"label": label, "path": "temp"}}}
	}
	changed := e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: widget.ID}, Config: config("Heat")}}})
	docker := e.edit(t, DashboardEdit{Integrations: []IntegrationEdit{{Kind: "docker", Name: new("Docker"), BaseURL: new("http://192.168.1.5:2375"), AuthType: "none"}}})
	moved := e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: widget.ID}, TileEdit: TileEdit{Position: new(40)}}}})
	require.NoError(t, json.Unmarshal(e.widget(t, "Temperature").Config, &shown))

	e.svc.Users.(fakeUsers)[transferAdmin] = "user"
	var refused *ValidationError
	_, _, err := e.editor.Revert(ctx, transferAdmin, changed.ChangeID, false, true)
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Message, "Only admins")
	e.undo(t, docker.ChangeID) // taking it away is fine
	_, _, err = e.editor.Revert(ctx, transferAdmin, docker.ChangeID, true, true)
	require.ErrorAs(t, err, &refused)
	e.undo(t, moved.ChangeID)

	result := e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: widget.ID}, TileEdit: TileEdit{Position: new(41)}, Config: shown}}})
	require.Len(t, result.Changes, 1)
	assert.Equal(t, []string{"position"}, result.Changes[0].Fields)
	e.refuse(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: widget.ID}, Config: config("Cold")}}}, "widgets[0]")
}

// Without a position a new tile is the last one, also behind the tiles that
// get a position in the same call
func TestEditPutsNewTilesLast(t *testing.T) {
	e := newEditEnv(t)
	e.edit(t, DashboardEdit{
		Services: []ServiceEdit{{Name: new("New"), URL: new("http://192.168.1.9")}, {ItemEdit: ItemEdit{ID: e.service(t, "Plex").ID}, TileEdit: TileEdit{Position: new(100)}}},
		Widgets:  []WidgetEdit{{Type: "markdown", Title: new("Last"), Config: map[string]any{"content": "x"}}},
	})
	assert.Equal(t, 101, e.service(t, "New").Position)
	assert.Equal(t, 102, e.widget(t, "Last").Position)
}

// A ref only has to be unique in its own list
func TestEditRefsOfTwoListsMayBeTheSame(t *testing.T) {
	e := newEditEnv(t)
	created := e.edit(t, DashboardEdit{
		Boards: []BoardEdit{{ItemEdit: ItemEdit{Ref: "media"}, Name: new("Movies")}},
		Groups: []GroupEdit{{ItemEdit: ItemEdit{Ref: "media"}, Board: new("media"), Name: new("Watch")}},
	}).Created
	assert.Equal(t, e.group(t, "Watch").ID, created["groups"]["media"])
	assert.Equal(t, e.group(t, "Watch").BoardID, created["boards"]["media"])
}

// Links that look the same without their query stay with their names
func TestEditMovesLinksWithTheirQuery(t *testing.T) {
	e := newEditEnv(t)
	links := e.addWidget(t, transferAdmin, models.WidgetRequest{Type: "bookmarks", Title: new("Links"),
		Config: json.RawMessage(`{"items":[{"name":"A","url":"https://app.example.com/view?id=a"},{"name":"B","url":"https://app.example.com/view?id=b"}]}`)})
	var config struct {
		Items []any `json:"items"`
	}
	require.NoError(t, json.Unmarshal(e.widget(t, "Links").Config, &config))
	slices.Reverse(config.Items)
	e.edit(t, DashboardEdit{Widgets: []WidgetEdit{{ItemEdit: ItemEdit{ID: links.ID}, Config: map[string]any{"items": config.Items}}}})

	stored, _, err := e.editor.load(context.Background(), transferAdmin)
	require.NoError(t, err)
	widget := byName(t, stored.Widgets, func(w models.Widget) string { return w.Title }, "Links")
	require.NoError(t, json.Unmarshal(widget.Config, &config))
	for i, want := range []string{"b", "a"} {
		item := config.Items[i].(map[string]any)
		assert.Equal(t, strings.ToUpper(want), item["name"])
		assert.Equal(t, "https://app.example.com/view?id="+want, item["url"])
	}
}
