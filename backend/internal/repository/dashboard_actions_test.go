package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var actionLimits = DashboardLimits{Integrations: 3, Widgets: 3}

// actionEnv is a user with a default board, a group on it and a service in
// that group
type actionEnv struct {
	db                                *sql.DB
	repo                              *DashboardRepository
	user, board, group, service, conn string
}

func newActionEnv(t *testing.T) *actionEnv {
	t.Helper()
	db := testutil.DB(t)
	e := &actionEnv{db: db, repo: NewDashboardRepository(db), user: testutil.ID("user"),
		group: testutil.ID("group"), service: testutil.ID("service"), conn: testutil.ID("conn")}
	for _, name := range []string{"user", "other"} {
		_, err := db.Exec(`INSERT INTO users (id, email, name, password, role) VALUES ($1, $2, 'User', 'x', 'user')`, testutil.ID(name), name+"@example.com")
		require.NoError(t, err)
	}
	board, err := NewBoardRepository(db).EnsureDefault(context.Background(), e.user)
	require.NoError(t, err)
	e.board = board.ID
	e.exec(t, `INSERT INTO groups (id, user_id, board_id, name, color, is_default) VALUES ($1, $2, $3, 'Apps', '#0ea5e9', TRUE)`, e.group, e.user, e.board)
	e.exec(t, `INSERT INTO integrations (id, user_id, kind, name, base_url, auth_type, credentials_enc) VALUES ($1, $2, 'sonarr', 'Sonarr', 'http://a.lan', 'api_key', '\x0102')`, e.conn, e.user)
	e.exec(t, `INSERT INTO services (id, user_id, board_id, group_id, integration_id, name, url, position) VALUES ($1, $2, $3, $4, $5, 'Sonarr', 'http://a.lan', 1)`,
		e.service, e.user, e.board, e.group, e.conn)
	return e
}

func (e *actionEnv) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := e.db.Exec(query, args...)
	require.NoError(t, err)
}

// value reads one column of one row as text; "<gone>" when there is no row
func (e *actionEnv) value(t *testing.T, table, column, id string) string {
	t.Helper()
	var value sql.NullString
	err := e.db.QueryRow(`SELECT `+column+`::text FROM `+table+` WHERE id = $1`, id).Scan(&value)
	if err == sql.ErrNoRows {
		return "<gone>"
	}
	require.NoError(t, err)
	return value.String
}

// write does an edit planned on the dashboard as it is now
func (e *actionEnv) write(t *testing.T, action *models.DashboardAction, writes []RowWrite, dryRun bool) error {
	t.Helper()
	planned, err := e.repo.Rows(context.Background(), action.UserID)
	require.NoError(t, err)
	return e.repo.Edit(context.Background(), action, planned, writes, actionLimits, dryRun)
}

func (e *actionEnv) edit(t *testing.T, writes ...RowWrite) *models.DashboardAction {
	t.Helper()
	action := &models.DashboardAction{UserID: e.user, Client: "Claude", Note: "test"}
	require.NoError(t, e.write(t, action, writes, false))
	return action
}

func (e *actionEnv) revert(t *testing.T, id string, redo, force bool) []models.ActionConflict {
	t.Helper()
	_, conflicts, err := e.repo.Revert(context.Background(), e.user, id, redo, force, actionLimits)
	require.NoError(t, err)
	return conflicts
}

func columns(t *testing.T, values map[string]any) models.Row {
	t.Helper()
	row := models.Row{}
	for name, value := range values {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		row[name] = raw
	}
	return row
}

func TestEditUndoRedo(t *testing.T) {
	e := newActionEnv(t)
	created := uuid.NewString()
	action := e.edit(t,
		RowWrite{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"name": "TV", "position": 4})},
		RowWrite{Kind: RowInsert, Table: TableWidgets, ID: created, Columns: columns(t, map[string]any{
			"id": created, "user_id": e.user, "board_id": e.board, "type": "clock", "config": map[string]any{"a": 1}, "card_size": "2x1"})})
	require.Len(t, action.Changes, 2)
	assert.NotEmpty(t, action.ID)
	assert.Equal(t, "TV", e.value(t, "services", "name", e.service))
	assert.Equal(t, `{"a": 1}`, e.value(t, "widgets", "config", created))

	// A column the action did not touch keeps what happened since
	e.exec(t, `UPDATE services SET description = 'mine', status = 'online' WHERE id = $1`, e.service)
	assert.Empty(t, e.revert(t, action.ID, false, false))
	assert.Equal(t, "Sonarr", e.value(t, "services", "name", e.service))
	assert.Equal(t, "1", e.value(t, "services", "position", e.service))
	assert.Equal(t, "mine", e.value(t, "services", "description", e.service))
	assert.Equal(t, "<gone>", e.value(t, "widgets", "id", created))

	_, _, err := e.repo.Revert(context.Background(), e.user, action.ID, false, false, actionLimits)
	assert.ErrorIs(t, err, ErrActionState, "undone already")

	assert.Empty(t, e.revert(t, action.ID, true, false))
	assert.Equal(t, "TV", e.value(t, "services", "name", e.service))
	assert.Equal(t, created, e.value(t, "widgets", "id", created))
}

func TestEditDryRunAndNoChange(t *testing.T) {
	e := newActionEnv(t)
	action := &models.DashboardAction{UserID: e.user}
	rename := []RowWrite{{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"name": "TV"})}}
	require.NoError(t, e.write(t, action, rename, true))
	assert.Len(t, action.Changes, 1)
	assert.Empty(t, action.ID)
	assert.Equal(t, "Sonarr", e.value(t, "services", "name", e.service))

	same := e.edit(t, RowWrite{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"name": "Sonarr"})})
	assert.Empty(t, same.Changes)
	assert.Empty(t, same.ID)
	list, err := e.repo.ListActions(context.Background(), e.user, 10)
	require.NoError(t, err)
	assert.Empty(t, list)
}

// Deleting a board takes its content along; undo brings all of it back
func TestUndoBoardDeleteRestoresItsContent(t *testing.T) {
	e := newActionEnv(t)
	board, group, service := testutil.ID("board-2"), testutil.ID("group-2"), testutil.ID("service-2")
	e.exec(t, `INSERT INTO boards (id, user_id, name, slug, position) VALUES ($1, $2, 'Media', 'media', 1)`, board, e.user)
	e.exec(t, `INSERT INTO groups (id, user_id, board_id, name, color, is_default) VALUES ($1, $2, $3, 'Video', '#112233', TRUE)`, group, e.user, board)
	e.exec(t, `INSERT INTO services (id, user_id, board_id, group_id, name, url) VALUES ($1, $2, $3, $4, 'Plex', 'http://p.lan')`, service, e.user, board, group)

	action := e.edit(t, RowWrite{Kind: RowDelete, Table: TableBoards, ID: board})
	assert.Len(t, action.Changes, 3)
	assert.Equal(t, "<gone>", e.value(t, "services", "id", service))

	assert.Empty(t, e.revert(t, action.ID, false, false))
	assert.Equal(t, group, e.value(t, "services", "group_id", service))
	assert.Equal(t, board, e.value(t, "groups", "board_id", group))

	// Redone after a tile was added to the board, it would take that along
	assert.Empty(t, e.revert(t, action.ID, true, false))
	e.exec(t, `INSERT INTO boards (user_id, name, slug, position) VALUES ($1, 'Media', 'media', 1)`, e.user)
	conflicts := e.revert(t, action.ID, false, true)
	require.Len(t, conflicts, 1)
	assert.Equal(t, models.ConflictSlugTaken, conflicts[0].Reason)
	assert.True(t, conflicts[0].Blocking, "force does not help")
	assert.Equal(t, "<gone>", e.value(t, "boards", "id", board))
}

func TestUndoAsksBeforeOverwriting(t *testing.T) {
	e := newActionEnv(t)
	action := e.edit(t, RowWrite{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"name": "TV"})})
	e.exec(t, `UPDATE services SET name = 'Shows' WHERE id = $1`, e.service)

	conflicts := e.revert(t, action.ID, false, false)
	assert.Equal(t, []models.ActionConflict{{Kind: "service", Name: "Shows", Reason: models.ConflictChanged}}, conflicts)
	assert.Equal(t, "Shows", e.value(t, "services", "name", e.service))
	assert.Empty(t, e.revert(t, action.ID, false, true))
	assert.Equal(t, "Sonarr", e.value(t, "services", "name", e.service))
}

func TestUndoCreateThatIsInUse(t *testing.T) {
	e := newActionEnv(t)
	group := uuid.NewString()
	action := e.edit(t, RowWrite{Kind: RowInsert, Table: TableGroups, ID: group, Columns: columns(t, map[string]any{
		"id": group, "user_id": e.user, "board_id": e.board, "name": "New", "color": "#112233"})})
	e.exec(t, `UPDATE services SET group_id = $1 WHERE id = $2`, group, e.service)

	conflicts := e.revert(t, action.ID, false, false)
	require.Len(t, conflicts, 1)
	assert.Equal(t, models.ConflictInUse, conflicts[0].Reason)
	assert.Empty(t, e.revert(t, action.ID, false, true))
	assert.Empty(t, e.value(t, "services", "group_id", e.service))

	board := uuid.NewString()
	action = e.edit(t, RowWrite{Kind: RowInsert, Table: TableBoards, ID: board, Columns: columns(t, map[string]any{
		"id": board, "user_id": e.user, "name": "New", "slug": "new"})})
	e.exec(t, `UPDATE services SET board_id = $1 WHERE id = $2`, board, e.service)
	conflicts = e.revert(t, action.ID, false, true)
	require.Len(t, conflicts, 1)
	assert.Equal(t, models.ConflictBoardNotEmpty, conflicts[0].Reason)
	assert.Equal(t, board, e.value(t, "services", "board_id", e.service), "force never deletes what was added since")
}

// What a restored row points at may be gone
func TestUndoDeleteDropsReferencesThatAreGone(t *testing.T) {
	e := newActionEnv(t)
	board := testutil.ID("board-2")
	e.exec(t, `INSERT INTO boards (id, user_id, name, slug) VALUES ($1, $2, 'Media', 'media')`, board, e.user)
	e.exec(t, `UPDATE services SET board_id = $1, group_id = NULL WHERE id = $2`, board, e.service)
	action := e.edit(t, RowWrite{Kind: RowDelete, Table: TableServices, ID: e.service})
	e.exec(t, `DELETE FROM boards WHERE id = $1`, board)
	e.exec(t, `DELETE FROM integrations WHERE id = $1`, e.conn)

	assert.Empty(t, e.revert(t, action.ID, false, false))
	assert.Equal(t, e.board, e.value(t, "services", "board_id", e.service))
	assert.Empty(t, e.value(t, "services", "integration_id", e.service))
}

// Credentials never end up with an address they were not entered for
func TestUndoKeepsCredentialsWithTheirAddress(t *testing.T) {
	e := newActionEnv(t)
	action := e.edit(t, RowWrite{Kind: RowUpdate, Table: TableIntegrations, ID: e.conn, Columns: columns(t, map[string]any{"base_url": "http://b.lan"})})
	// The user entered other credentials for b since
	e.exec(t, `UPDATE integrations SET credentials_enc = '\x0304', last_test_ok = TRUE WHERE id = $1`, e.conn)

	conflicts := e.revert(t, action.ID, false, false)
	require.Len(t, conflicts, 1)
	assert.Empty(t, e.revert(t, action.ID, false, true))
	assert.Equal(t, "http://a.lan", e.value(t, "integrations", "base_url", e.conn))
	assert.Equal(t, `\x0102`, e.value(t, "integrations", "credentials_enc", e.conn))
	assert.Empty(t, e.value(t, "integrations", "last_test_ok", e.conn))
}

func TestEditStaysWithTheUser(t *testing.T) {
	e := newActionEnv(t)
	other := testutil.ID("other")
	board, err := NewBoardRepository(e.db).EnsureDefault(context.Background(), other)
	require.NoError(t, err)
	theirs := testutil.ID("theirs")
	e.exec(t, `INSERT INTO services (id, user_id, board_id, name, url) VALUES ($1, $2, $3, 'Theirs', 'http://t.lan')`, theirs, other, board.ID)

	for _, write := range []RowWrite{
		{Kind: RowUpdate, Table: TableServices, ID: theirs, Columns: columns(t, map[string]any{"name": "Mine"})},
		{Kind: RowDelete, Table: TableServices, ID: theirs},
		{Kind: RowInsert, Table: TableGroups, ID: uuid.NewString(), Columns: columns(t, map[string]any{"id": uuid.NewString(), "user_id": other, "board_id": board.ID, "name": "x"})},
	} {
		err := e.write(t, &models.DashboardAction{UserID: e.user}, []RowWrite{write}, false)
		assert.ErrorIs(t, err, ErrDashboardChanged)
	}
	assert.Equal(t, "Theirs", e.value(t, "services", "name", theirs))

	action := e.edit(t, RowWrite{Kind: RowDelete, Table: TableServices, ID: e.service})
	_, _, err = e.repo.Revert(context.Background(), other, action.ID, false, true, actionLimits)
	assert.ErrorIs(t, err, ErrActionNotFound)
	_, err = e.repo.GetAction(context.Background(), other, action.ID)
	assert.ErrorIs(t, err, ErrActionNotFound)
}

func TestEditIsAllOrNothingWithinTheLimits(t *testing.T) {
	e := newActionEnv(t)
	var writes []RowWrite
	for range actionLimits.Widgets + 1 {
		id := uuid.NewString()
		writes = append(writes, RowWrite{Kind: RowInsert, Table: TableWidgets, ID: id, Columns: columns(t, map[string]any{
			"id": id, "user_id": e.user, "board_id": e.board, "type": "clock", "card_size": "2x1"})})
	}
	err := e.write(t, &models.DashboardAction{UserID: e.user}, writes, false)
	require.ErrorIs(t, err, ErrWidgetLimitReached)
	var count int
	require.NoError(t, e.db.QueryRow(`SELECT COUNT(*) FROM widgets`).Scan(&count))
	assert.Zero(t, count)
}

// Files an action can bring back are not swept, until it is too old
func TestActionsKeepTheirFilesUntilPruned(t *testing.T) {
	e := newActionEnv(t)
	ctx := context.Background()
	preferences := NewPreferencesRepository(e.db)
	wallpaper := "/uploads/wallpapers/a.png"
	require.NoError(t, preferences.Upsert(ctx, e.user, &models.PreferencesUpdateRequest{ThemeBackground: models.NullableString{Value: &wallpaper, Set: true}}))
	current, err := preferences.GetByUserID(ctx, e.user)
	require.NoError(t, err)
	e.exec(t, `UPDATE services SET icon_type = 'image_upload', icon_image_path = 'a.png' WHERE id = $1`, e.service)

	action := e.edit(t,
		RowWrite{Kind: RowDelete, Table: TableServices, ID: e.service},
		RowWrite{Kind: RowUpdate, Table: TablePreferences, ID: current.ID, Columns: columns(t, map[string]any{"theme_background": nil})})
	used, err := preferences.WallpapersInUse(ctx)
	require.NoError(t, err)
	assert.True(t, used[wallpaper])
	unused, err := e.repo.UnusedIcons(ctx, []string{"a.png", "b.png"})
	require.NoError(t, err)
	assert.Equal(t, []string{"b.png"}, unused)

	e.exec(t, `UPDATE dashboard_actions SET created_at = created_at - INTERVAL '8 days'`)
	_, err = e.repo.GetAction(ctx, e.user, action.ID)
	assert.ErrorIs(t, err, ErrActionNotFound, "too old to undo")
	deleted, icons, err := e.repo.PruneActions(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, deleted)
	assert.Equal(t, []string{"a.png"}, icons)
	used, err = preferences.WallpapersInUse(ctx)
	require.NoError(t, err)
	assert.Empty(t, used)
}

// An edit planned on other rows than the ones it finds could undo what
// happened since, or pair a key with an address it was not entered for
func TestEditRefusesAnOutdatedPlan(t *testing.T) {
	e := newActionEnv(t)
	ctx := context.Background()
	planned, err := e.repo.Rows(ctx, e.user)
	require.NoError(t, err)
	try := func() error {
		return e.repo.Edit(ctx, &models.DashboardAction{UserID: e.user}, planned, []RowWrite{
			{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"name": "TV"})}}, actionLimits, false)
	}

	e.exec(t, `UPDATE integrations SET base_url = 'http://b.lan' WHERE id = $1`, e.conn)
	assert.ErrorIs(t, try(), ErrDashboardChanged)
	assert.Equal(t, "Sonarr", e.value(t, "services", "name", e.service))
	e.exec(t, `UPDATE integrations SET base_url = 'http://a.lan' WHERE id = $1`, e.conn)

	// What health checks and tests write all day is not in the way
	e.exec(t, `UPDATE services SET status = 'online', response_time = 12 WHERE id = $1`, e.service)
	e.exec(t, `UPDATE integrations SET last_test_ok = TRUE, last_test_at = CURRENT_TIMESTAMP WHERE id = $1`, e.conn)
	require.NoError(t, try())
	assert.Equal(t, "TV", e.value(t, "services", "name", e.service))
}

// Widgets and chips name integrations inside their JSON
func TestUndoCreateUsedInsideJSON(t *testing.T) {
	e := newActionEnv(t)
	for name, use := range map[string]string{
		"config": `INSERT INTO widgets (user_id, board_id, type, config, card_size) VALUES ($1, '` + e.board + `', 'calendar', jsonb_build_object('integrations', jsonb_build_array($2::text)), '2x1')`,
		"chip":   `INSERT INTO user_preferences (user_id, status_strip) VALUES ($1, jsonb_build_object('enabled', true, 'chips', jsonb_build_array(jsonb_build_object('source', 'integration', 'id', $2::text, 'kpi', 'queued'))))`,
	} {
		t.Run(name, func(t *testing.T) {
			id := uuid.NewString()
			action := e.edit(t, RowWrite{Kind: RowInsert, Table: TableIntegrations, ID: id, Columns: columns(t, map[string]any{
				"id": id, "user_id": e.user, "kind": "radarr", "name": "Radarr", "base_url": "http://r.lan", "auth_type": "none"})})
			e.exec(t, use, e.user, id)
			conflicts := e.revert(t, action.ID, false, false)
			require.Len(t, conflicts, 1)
			assert.Equal(t, models.ConflictInUse, conflicts[0].Reason)
			assert.False(t, conflicts[0].Blocking)
		})
	}
}

// A group and its tile come back together after their board is gone: the tile
// keeps the group. Repeated, as the order used to depend on a map.
func TestUndoKeepsTheGroupOfATile(t *testing.T) {
	e := newActionEnv(t)
	for range 10 {
		board, group := uuid.NewString(), uuid.NewString()
		e.exec(t, `INSERT INTO boards (id, user_id, name, slug) VALUES ($1, $2, 'Media', 'media')`, board, e.user)
		e.exec(t, `INSERT INTO groups (id, user_id, board_id, name, color) VALUES ($1, $2, $3, 'Video', '#112233')`, group, e.user, board)
		e.exec(t, `UPDATE services SET board_id = $1, group_id = $2 WHERE id = $3`, board, group, e.service)
		action := e.edit(t, RowWrite{Kind: RowDelete, Table: TableServices, ID: e.service}, RowWrite{Kind: RowDelete, Table: TableGroups, ID: group})
		e.exec(t, `DELETE FROM boards WHERE id = $1`, board)

		require.Empty(t, e.revert(t, action.ID, false, false))
		require.Equal(t, e.board, e.value(t, "groups", "board_id", group))
		require.Equal(t, group, e.value(t, "services", "group_id", e.service))
	}
}

// A tile that was moved to another board got a group there since: moving it
// back takes that away, so it asks first
func TestUndoAsksBeforeItEmptiesAGroup(t *testing.T) {
	e := newActionEnv(t)
	board, group := uuid.NewString(), uuid.NewString()
	e.exec(t, `INSERT INTO boards (id, user_id, name, slug) VALUES ($1, $2, 'Media', 'media')`, board, e.user)
	e.exec(t, `INSERT INTO groups (id, user_id, board_id, name, color) VALUES ($1, $2, $3, 'Video', '#112233')`, group, e.user, board)
	e.exec(t, `UPDATE services SET group_id = NULL WHERE id = $1`, e.service)
	action := e.edit(t, RowWrite{Kind: RowUpdate, Table: TableServices, ID: e.service, Columns: columns(t, map[string]any{"board_id": board})})
	e.exec(t, `UPDATE services SET group_id = $1 WHERE id = $2`, group, e.service)

	conflicts := e.revert(t, action.ID, false, false)
	require.Len(t, conflicts, 1)
	assert.Equal(t, models.ConflictChanged, conflicts[0].Reason)
	assert.Equal(t, group, e.value(t, "services", "group_id", e.service))

	require.Empty(t, e.revert(t, action.ID, false, true))
	assert.Equal(t, e.board, e.value(t, "services", "board_id", e.service))
	assert.Empty(t, e.value(t, "services", "group_id", e.service))
}

// What the user does in the web UI meanwhile waits for an edit, and never
// ends in a deadlock with it
func TestEditDoesNotDeadlockWithTheWebUI(t *testing.T) {
	e := newActionEnv(t)
	ctx := context.Background()
	groups := map[string]int{e.group: 0}
	for i := range 5 {
		id := uuid.NewString()
		groups[id] = i + 1
		e.exec(t, `INSERT INTO groups (id, user_id, board_id, name, color, position) VALUES ($1, $2, $3, 'More', '#112233', $4)`, id, e.user, e.board, i+1)
	}
	e.exec(t, `UPDATE services SET description = '', icon = ''`)
	other := slices.Collect(maps.Keys(groups))
	services := NewServiceRepository(e.db)

	done := make(chan struct{})
	var web sync.WaitGroup
	loop := func(work func(i int) error) {
		web.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-done:
					return
				default:
					assert.NoError(t, work(i))
				}
			}
		})
	}
	loop(func(int) error { return NewGroupRepository(e.db).UpdatePositions(ctx, e.user, groups) })
	loop(func(int) error { return services.UpdatePositions(ctx, e.user, map[string]int{e.service: 1}) })
	loop(func(i int) error {
		service, err := services.GetByID(ctx, e.service)
		if err != nil {
			return err
		}
		read := *service
		service.GroupID = &other[i%len(other)]
		return services.Update(ctx, &read, service)
	})
	for i := range 150 {
		var writes []RowWrite
		for id := range groups {
			writes = append(writes, RowWrite{Kind: RowUpdate, Table: TableGroups, ID: id, Columns: columns(t, map[string]any{"name": strconv.Itoa(i)})})
		}
		planned, err := e.repo.Rows(ctx, e.user)
		require.NoError(t, err)
		if err := e.repo.Edit(ctx, &models.DashboardAction{UserID: e.user}, planned, writes, actionLimits, false); !errors.Is(err, ErrDashboardChanged) {
			assert.NoError(t, err)
		}
	}
	close(done)
	web.Wait()
}
