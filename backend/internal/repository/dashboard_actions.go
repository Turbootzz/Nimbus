package repository

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/nimbus/backend/internal/models"
)

var (
	ErrActionNotFound = errors.New("action not found")
	// ErrActionState: undoing what is undone already, or redoing what is not
	ErrActionState = errors.New("action is already in that state")
	// ErrDashboardChanged: the dashboard is not the one the edit was planned on
	ErrDashboardChanged = errors.New("the dashboard changed meanwhile")
)

// Tables a dashboard edit can write
const (
	TableBoards       = "boards"
	TableGroups       = "groups"
	TableIntegrations = "integrations"
	TableServices     = "services"
	TableWidgets      = "widgets"
	TablePreferences  = "user_preferences"
)

// dashboardTables in the order rows are created: later ones point at earlier ones
var dashboardTables = []string{TableBoards, TableGroups, TableIntegrations, TableServices, TableWidgets, TablePreferences}

// liveColumns change without anyone editing the dashboard, so they are not
// compared
var liveColumns = map[string]bool{
	"created_at": true, "updated_at": true,
	"status": true, "response_time": true,
	"last_test_at": true, "last_test_ok": true, "last_error": true,
}

// connectionColumns of an integration belong together: credentials must
// never end up with an address they were not entered for
var connectionColumns = []string{"base_url", "auth_type", "credentials_enc"}

// WriteKind is what a RowWrite does
type WriteKind int

const (
	RowInsert WriteKind = iota
	RowUpdate
	RowDelete
)

// RowWrite creates, changes or removes one row of the user's dashboard.
// Columns are the ones to write, for an update only those that change.
type RowWrite struct {
	Kind    WriteKind
	Table   string
	ID      string
	Columns models.Row
}

type rowKey struct{ table, id string }

// StoredRows is every row of a user's dashboard, as it is stored
type StoredRows map[rowKey]models.Row

// Table returns the rows of one table in the order the dashboard shows them
func (rows StoredRows) Table(name string) []models.Row {
	var table []models.Row
	for key, row := range rows {
		if key.table == name {
			table = append(table, row)
		}
	}
	position := func(row models.Row) (n int) {
		_ = json.Unmarshal(row["position"], &n) // 0 for a table without it
		return n
	}
	slices.SortFunc(table, func(a, b models.Row) int {
		return cmp.Or(cmp.Compare(position(a), position(b)), cmp.Compare(text(a, "created_at"), text(b, "created_at")), cmp.Compare(text(a, "id"), text(b, "id")))
	})
	return table
}

// Rows reads the user's dashboard, to plan an Edit on
func (r *DashboardRepository) Rows(ctx context.Context, userID string) (StoredRows, error) {
	return dashboardRows(ctx, r.db, userID, "")
}

// Edit writes the given rows in one transaction, all or nothing, and stores
// them as action so they can be undone. planned is the dashboard they were
// worked out on: when it is another one by now, nothing is written. Otherwise
// an address could end up with a key that was put back meanwhile, or a tile
// in a group of another board. action.Changes becomes what really
// changed, read back from the database: with what a delete cascaded to. A
// dry run does the same and rolls back. When nothing changed there is no
// action either.
func (r *DashboardRepository) Edit(ctx context.Context, action *models.DashboardAction, planned StoredRows, writes []RowWrite, limits DashboardLimits, dryRun bool) error {
	tx, before, err := r.beginEdit(ctx, action.UserID)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if len(diffRows(planned, before)) > 0 {
		return ErrDashboardChanged
	}

	if err := writeRows(ctx, tx, action.UserID, writes); err != nil {
		return err
	}
	after, err := dashboardRows(ctx, tx, action.UserID, "")
	if err != nil {
		return err
	}
	if err := checkRowLimits(before, after, limits); err != nil {
		return err
	}
	action.Changes = diffRows(before, after)
	if dryRun || len(action.Changes) == 0 {
		return nil
	}

	changes, err := json.Marshal(action.Changes)
	if err != nil {
		return fmt.Errorf("failed to encode changes: %w", err)
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO dashboard_actions (user_id, client, note, changes) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`,
		action.UserID, action.Client, action.Note, string(changes)).Scan(&action.ID, &action.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to store action: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit dashboard: %w", err)
	}
	return nil
}

// Revert undoes an action of the user, or does it again (redo). It puts back
// only the columns the action changed; what it would overwrite because it
// changed since comes back as conflicts, and then nothing is written unless
// force is set. Blocking conflicts always stop it.
func (r *DashboardRepository) Revert(ctx context.Context, userID, actionID string, redo, force bool, limits DashboardLimits) (*models.DashboardAction, []models.ActionConflict, error) {
	tx, current, err := r.beginEdit(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	action, err := scanAction(tx.QueryRowContext(ctx,
		`SELECT `+actionColumns+` FROM dashboard_actions WHERE id = $1 AND user_id = $2 AND created_at > $3 FOR UPDATE`,
		actionID, userID, time.Now().Add(-models.DashboardActionRetention)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrActionNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get action: %w", err)
	}
	if (action.UndoneAt != nil) != redo {
		return nil, nil, ErrActionState
	}

	writes, conflicts := planRevert(current, action.Changes, redo, limits)
	blocked := slices.ContainsFunc(conflicts, func(c models.ActionConflict) bool { return c.Blocking })
	if blocked || (len(conflicts) > 0 && !force) {
		return action, conflicts, nil
	}
	if err := writeRows(ctx, tx, userID, writes); err != nil {
		return nil, nil, err
	}
	action.UndoneAt = nil
	if !redo {
		now := time.Now()
		action.UndoneAt = &now
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dashboard_actions SET undone_at = $1 WHERE id = $2`, action.UndoneAt, action.ID); err != nil {
		return nil, nil, fmt.Errorf("failed to update action: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("failed to commit dashboard: %w", err)
	}
	return action, nil, nil
}

const actionColumns = `CAST(id AS TEXT), CAST(user_id AS TEXT), client, note, changes, created_at, undone_at`

func scanAction(row rowScanner) (*models.DashboardAction, error) {
	var action models.DashboardAction
	var changes []byte
	if err := row.Scan(&action.ID, &action.UserID, &action.Client, &action.Note, &changes, &action.CreatedAt, &action.UndoneAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(changes, &action.Changes); err != nil {
		return nil, fmt.Errorf("failed to decode changes: %w", err)
	}
	return &action, nil
}

// GetAction returns one action of the user that can still be undone
func (r *DashboardRepository) GetAction(ctx context.Context, userID, id string) (*models.DashboardAction, error) {
	action, err := scanAction(r.db.QueryRowContext(ctx,
		`SELECT `+actionColumns+` FROM dashboard_actions WHERE id = $1 AND user_id = $2 AND created_at > $3`,
		id, userID, time.Now().Add(-models.DashboardActionRetention)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrActionNotFound
	}
	return action, err
}

// ListActions returns the user's latest actions that can still be undone
func (r *DashboardRepository) ListActions(ctx context.Context, userID string, limit int) ([]*models.DashboardAction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+actionColumns+` FROM dashboard_actions WHERE user_id = $1 AND created_at > $2 ORDER BY created_at DESC, id LIMIT $3`,
		userID, time.Now().Add(-models.DashboardActionRetention), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list actions: %w", err)
	}
	defer rows.Close()
	actions := []*models.DashboardAction{}
	for rows.Next() {
		action, err := scanAction(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan action: %w", err)
		}
		actions = append(actions, action)
	}
	return actions, rows.Err()
}

// PruneActions deletes actions that are too old to undo. It returns how many,
// and the uploaded icons their rows used.
func (r *DashboardRepository) PruneActions(ctx context.Context) (deleted int, icons []string, err error) {
	rows, err := r.db.QueryContext(ctx, `DELETE FROM dashboard_actions WHERE created_at <= $1 RETURNING changes`,
		time.Now().Add(-models.DashboardActionRetention))
	if err != nil {
		return 0, nil, fmt.Errorf("failed to prune actions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return deleted, icons, fmt.Errorf("failed to scan action: %w", err)
		}
		deleted++
		var changes []models.RowChange
		if json.Unmarshal(raw, &changes) != nil {
			continue
		}
		for _, change := range changes {
			for _, row := range []models.Row{change.Before, change.After} {
				if change.Table == TableServices && text(row, "icon_type") == models.IconTypeImageUpload && text(row, "icon_image_path") != "" {
					icons = append(icons, text(row, "icon_image_path"))
				}
			}
		}
	}
	return deleted, icons, rows.Err()
}

// beginEdit starts a transaction that holds the user's dashboard: nobody
// else adds, changes or removes rows of it until the transaction ends. It
// returns the rows as they are now.
func (r *DashboardRepository) beginEdit(ctx context.Context, userID string) (*sql.Tx, StoredRows, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	// Stronger than lockUser: this also holds back plain inserts, whose
	// foreign key check locks the user's row
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		_ = tx.Rollback()
		return nil, nil, fmt.Errorf("failed to lock user: %w", err)
	}
	// Not FOR UPDATE: a move of a tile holds its row while it checks the group
	// it points at, and would wait for this one, which waits for the tile
	rows, err := dashboardRows(ctx, tx, userID, " FOR NO KEY UPDATE")
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	return tx, rows, nil
}

// rowsQuerier is satisfied by *sql.DB and *sql.Tx
type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// dashboardRows reads every row of the user's dashboard; lock is "" or
// " FOR NO KEY UPDATE"
func dashboardRows(ctx context.Context, q rowsQuerier, userID, lock string) (StoredRows, error) {
	snapshot := StoredRows{}
	for _, table := range dashboardTables {
		rows, err := q.QueryContext(ctx, `SELECT to_jsonb(t) FROM `+table+` t WHERE user_id = $1 ORDER BY id`+lock, userID)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", table, rowWriteError(err))
		}
		for rows.Next() {
			var raw []byte
			var row models.Row
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to scan %s: %w", table, err)
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to decode %s: %w", table, err)
			}
			snapshot[rowKey{table, text(row, "id")}] = row
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", table, rowWriteError(err))
		}
	}
	return snapshot, nil
}

// writeRows writes rows of one user: creates first and deletes last, so rows
// can point at each other in any order
func writeRows(ctx context.Context, tx *sql.Tx, userID string, writes []RowWrite) error {
	order := func(w RowWrite) int {
		table := slices.Index(dashboardTables, w.Table)
		if w.Kind == RowDelete {
			table = -table
		}
		return int(w.Kind)*2*len(dashboardTables) + table
	}
	writes = slices.Clone(writes)
	slices.SortStableFunc(writes, func(a, b RowWrite) int { return cmp.Compare(order(a), order(b)) })

	// What a delete already took along
	gone := func(w RowWrite) (bool, error) {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+w.Table+` WHERE id = $1)`, w.ID).Scan(&exists)
		return !exists, err
	}
	for _, w := range writes {
		if !slices.Contains(dashboardTables, w.Table) {
			return fmt.Errorf("unknown dashboard table %q", w.Table)
		}
		var err error
		switch w.Kind {
		case RowDelete:
			var skip bool
			if skip, err = gone(w); err == nil && !skip {
				err = execOne(ctx, tx, `DELETE FROM `+w.Table+` WHERE id = $1 AND user_id = $2`, w.ID, userID)
			}
		default:
			err = writeColumns(ctx, tx, userID, w)
		}
		if err != nil {
			return fmt.Errorf("failed to write %s %s: %w", w.Table, w.ID, rowWriteError(err))
		}
	}
	return nil
}

// writeColumns inserts or updates one row from JSON. Postgres casts each
// value to the type of its column, and a column the row doesn't have gets
// its default on insert.
func writeColumns(ctx context.Context, tx *sql.Tx, userID string, w RowWrite) error {
	names := slices.Sorted(maps.Keys(w.Columns))
	if w.Kind == RowUpdate {
		names = slices.DeleteFunc(names, func(name string) bool { return name == "updated_at" })
	}
	if len(names) == 0 {
		return nil
	}
	raw, err := json.Marshal(w.Columns)
	if err != nil {
		return err
	}
	columns, values, sets := make([]string, len(names)), make([]string, len(names)), make([]string, len(names))
	for i, name := range names {
		columns[i] = pq.QuoteIdentifier(name)
		values[i] = "r." + columns[i]
		sets[i] = columns[i] + " = " + values[i]
	}
	record := `FROM jsonb_populate_record(NULL::` + w.Table + `, $1::jsonb) r`
	if w.Kind == RowInsert {
		return execOne(ctx, tx, `INSERT INTO `+w.Table+` (`+strings.Join(columns, ", ")+`)
			SELECT `+strings.Join(values, ", ")+` `+record+` WHERE r.user_id = $2 AND r.id = $3`, string(raw), userID, w.ID)
	}
	return execOne(ctx, tx, `UPDATE `+w.Table+` t SET `+strings.Join(sets, ", ")+`, updated_at = CURRENT_TIMESTAMP
		`+record+` WHERE t.user_id = $2 AND t.id = $3`, string(raw), userID, w.ID)
}

func execOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	return requireAffected(result, ErrDashboardChanged)
}

// rowWriteError turns the errors another edit in between can cause into
// ErrDashboardChanged
func rowWriteError(err error) error {
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503", "23505", "40P01": // foreign key, unique, deadlock
			return fmt.Errorf("%w: %w", ErrDashboardChanged, err)
		}
	}
	return err
}

// checkRowLimits keeps the user within the limits; someone over one already
// can still make changes that don't add to it
func checkRowLimits(before, after StoredRows, limits DashboardLimits) error {
	over := func(table string, limit int) bool {
		count := countRows(after, table)
		return count > limit && count > countRows(before, table)
	}
	switch {
	case over(TableIntegrations, limits.Integrations):
		return ErrIntegrationLimitReached
	case over(TableWidgets, limits.Widgets):
		return ErrWidgetLimitReached
	case over(TableBoards, models.MaxBoardsPerUser):
		return ErrBoardLimitReached
	}
	return nil
}

func countRows(rows StoredRows, table string) int {
	count := 0
	for key := range rows {
		if key.table == table {
			count++
		}
	}
	return count
}

// diffRows lists the rows that differ, by table and name
func diffRows(before, after StoredRows) []models.RowChange {
	changes := []models.RowChange{}
	for key, row := range before {
		if now, exists := after[key]; !exists || len(ChangedColumns(row, now)) > 0 {
			changes = append(changes, models.RowChange{Table: key.table, ID: key.id, Before: row, After: now})
		}
	}
	for key, row := range after {
		if _, existed := before[key]; !existed {
			changes = append(changes, models.RowChange{Table: key.table, ID: key.id, After: row})
		}
	}
	slices.SortFunc(changes, func(a, b models.RowChange) int {
		return cmp.Or(
			cmp.Compare(slices.Index(dashboardTables, a.Table), slices.Index(dashboardTables, b.Table)),
			cmp.Compare(changeName(a), changeName(b)),
			cmp.Compare(a.ID, b.ID))
	})
	return changes
}

// ChangedColumns lists the columns that differ between two versions of a
// row, without the ones that change by themselves
func ChangedColumns(before, after models.Row) []string {
	var changed []string
	for column := range after {
		if !liveColumns[column] && !sameValue(before[column], after[column]) {
			changed = append(changed, column)
		}
	}
	slices.Sort(changed)
	return changed
}

// sameValue compares two JSON values; a missing one is null
func sameValue(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	var x, y any
	if len(a) > 0 && json.Unmarshal(a, &x) != nil || len(b) > 0 && json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// text reads a text column; "" when it is null or missing
func text(row models.Row, column string) string {
	var value string
	_ = json.Unmarshal(row[column], &value)
	return value
}

func isTrue(row models.Row, column string) bool {
	return string(row[column]) == "true"
}

// RowName is what a user would call a row
func RowName(table string, row models.Row) string {
	if table == TableWidgets {
		return cmp.Or(text(row, "title"), text(row, "type"))
	}
	return text(row, "name")
}

// changeName is the name of a changed row, the new one when it was renamed
func changeName(change models.RowChange) string {
	if change.After != nil {
		return RowName(change.Table, change.After)
	}
	return RowName(change.Table, change.Before)
}

// planRevert works out what undoing changes (or doing them again) writes to
// the current rows, and what stands in the way
func planRevert(current StoredRows, changes []models.RowChange, redo bool, limits DashboardLimits) ([]RowWrite, []models.ActionConflict) {
	var conflicts []models.ActionConflict
	conflict := func(key rowKey, row models.Row, reason string, blocking bool) {
		conflicts = append(conflicts, models.ActionConflict{Kind: ItemKind(key.table), Name: RowName(key.table, row), Reason: reason, Blocking: blocking})
	}

	// state is the dashboard as it will be
	state := maps.Clone(current)
	writes := map[rowKey]*RowWrite{}
	var order []rowKey
	write := func(kind WriteKind, key rowKey, columns models.Row) {
		writes[key] = &RowWrite{Kind: kind, Table: key.table, ID: key.id, Columns: columns}
		order = append(order, key)
	}
	for _, change := range changes {
		from, to := change.After, change.Before
		if redo {
			from, to = to, from
		}
		key := rowKey{change.Table, change.ID}
		now, exists := current[key]
		switch {
		case to == nil:
			if !exists {
				continue
			}
			if len(ChangedColumns(from, now)) > 0 {
				conflict(key, now, models.ConflictChanged, false)
			}
			write(RowDelete, key, nil)
			delete(state, key)
		case from == nil:
			if exists {
				continue
			}
			write(RowInsert, key, maps.Clone(to))
			state[key] = writes[key].Columns
		default:
			// Deleted since: nothing left to put back
			if !exists {
				continue
			}
			columns, changed := revertColumns(change.Table, from, to, now)
			if changed {
				conflict(key, now, models.ConflictChanged, false)
			}
			if len(columns) == 0 {
				continue
			}
			write(RowUpdate, key, columns)
			row := maps.Clone(now)
			maps.Copy(row, columns)
			state[key] = row
		}
	}

	fixReferences(state, writes)

	// Things that are not part of the action but would lose what they use
	columns := map[string]string{TableBoards: "board_id", TableGroups: "group_id", TableIntegrations: "integration_id", TableWidgets: "status_strip"}
	for _, key := range order {
		column := columns[key.table]
		if writes[key].Kind != RowDelete || column == "" {
			continue
		}
		for _, row := range state {
			// Calendar widgets and status chips name integrations in their JSON
			if text(row, column) == key.id || bytes.Contains(row["config"], []byte(key.id)) || bytes.Contains(row["status_strip"], []byte(key.id)) {
				if key.table == TableBoards {
					conflict(key, current[key], models.ConflictBoardNotEmpty, true)
				} else {
					conflict(key, current[key], models.ConflictInUse, false)
				}
				break
			}
		}
	}
	slugs := map[string]bool{}
	for key, row := range state {
		if key.table != TableBoards {
			continue
		}
		if slug := text(row, "slug"); slugs[slug] {
			conflict(key, row, models.ConflictSlugTaken, true)
		} else {
			slugs[slug] = true
		}
	}
	if checkRowLimits(current, state, limits) != nil {
		conflicts = append(conflicts, models.ActionConflict{Reason: models.ConflictLimit, Blocking: true})
	}

	out := make([]RowWrite, len(order))
	for i, key := range order {
		out[i] = *writes[key]
	}
	return out, conflicts
}

// revertColumns returns the columns to set on the current row (now) to take
// it from one version to another, and whether that overwrites a later change.
// Columns the two versions agree on are left alone.
func revertColumns(table string, from, to, now models.Row) (columns models.Row, conflict bool) {
	names := ChangedColumns(from, to)
	connection := table == TableIntegrations &&
		slices.ContainsFunc(names, func(name string) bool { return slices.Contains(connectionColumns, name) })
	if connection {
		names = slices.Compact(slices.Sorted(slices.Values(append(names, connectionColumns...))))
	}
	columns = models.Row{}
	for _, name := range names {
		if _, exists := now[name]; !exists || sameValue(now[name], to[name]) {
			continue
		}
		conflict = conflict || !sameValue(now[name], from[name])
		columns[name] = to[name]
	}
	// The group a tile got since stays behind on the board it leaves
	_, leaves := columns["board_id"]
	if _, regrouped := columns["group_id"]; leaves && !regrouped && text(now, "group_id") != "" {
		conflict = true
	}
	if connection && len(columns) > 0 {
		// The last test was of the other connection
		for _, name := range []string{"last_test_at", "last_test_ok", "last_error"} {
			columns[name] = json.RawMessage("null")
		}
	}
	return columns, conflict
}

// fixReferences clears what a written row points at when that is gone, and
// puts it on the default board when its own board is
func fixReferences(state StoredRows, writes map[rowKey]*RowWrite) {
	null := json.RawMessage("null")
	var defaultBoard json.RawMessage
	for key, row := range state {
		if key.table == TableBoards && isTrue(row, "is_default") {
			defaultBoard = row["id"]
		}
	}
	// Groups first: whether a tile keeps its group depends on their board
	order := slices.SortedFunc(maps.Keys(writes), func(a, b rowKey) int {
		return cmp.Compare(slices.Index(dashboardTables, a.table), slices.Index(dashboardTables, b.table))
	})
	for _, key := range order {
		w := writes[key]
		if w.Kind == RowDelete || (key.table != TableGroups && key.table != TableServices && key.table != TableWidgets) {
			continue
		}
		row := maps.Clone(state[key])
		set := func(column string, value json.RawMessage) {
			row[column], w.Columns[column] = value, value
		}
		if _, exists := state[rowKey{TableBoards, text(row, "board_id")}]; !exists && defaultBoard != nil {
			set("board_id", defaultBoard)
			if isTrue(row, "is_default") {
				set("is_default", json.RawMessage("false"))
			}
		}
		if id := text(row, "group_id"); id != "" {
			if group, exists := state[rowKey{TableGroups, id}]; !exists || text(group, "board_id") != text(row, "board_id") {
				set("group_id", null)
			}
		}
		if id := text(row, "integration_id"); id != "" {
			if _, exists := state[rowKey{TableIntegrations, id}]; !exists {
				set("integration_id", null)
			}
		}
		state[key] = row
	}
}

// ItemKind is the name of a table's rows outside the database
func ItemKind(table string) string {
	if table == TablePreferences {
		return "preferences"
	}
	return strings.TrimSuffix(table, "s")
}
