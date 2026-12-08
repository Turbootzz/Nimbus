package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/nimbus/backend/internal/db"
	"github.com/nimbus/backend/internal/models"
)

var ErrCannotDeleteDefaultGroup = errors.New("cannot delete default group")

type GroupRepository struct {
	db           *sql.DB
	isPostgreSQL bool
}

func NewGroupRepository(sqlDB *sql.DB) *GroupRepository {
	return &GroupRepository{
		db:           sqlDB,
		isPostgreSQL: db.IsPostgreSQL(sqlDB),
	}
}

// Create creates a new group with auto-assigned position
func (r *GroupRepository) Create(ctx context.Context, group *models.Group) error {
	// The column only takes a known style
	if group.TileStyle == "" {
		group.TileStyle = models.TileStyleCards
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Get the max position for this user. The user row lock keeps concurrent
	// creates from getting the same position; a lock on the last group did
	// not, since the request that waited for it still read the old position.
	if err := lockUser(ctx, tx, group.UserID); err != nil {
		return err
	}
	var maxPos sql.NullInt64
	posQuery := `
		SELECT position
		FROM groups
		WHERE user_id = $1
		ORDER BY position DESC
		LIMIT 1
	`
	err = tx.QueryRowContext(ctx, posQuery, group.UserID).Scan(&maxPos)
	if err != nil && err != sql.ErrNoRows {
		return err
	}

	if maxPos.Valid {
		group.Position = int(maxPos.Int64) + 1
	} else {
		group.Position = 0
	}

	if group.BoardID, err = boardOr(ctx, tx, group.UserID, group.BoardID); err != nil {
		return err
	}

	query := `
		INSERT INTO groups (user_id, name, color, position, is_default, monitoring_enabled, tile_style, created_at, updated_at, board_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id
	`

	err = tx.QueryRowContext(
		ctx,
		query,
		group.UserID,
		group.Name,
		group.Color,
		group.Position,
		group.IsDefault,
		group.MonitoringEnabled,
		group.TileStyle,
		group.CreatedAt,
		group.UpdatedAt,
		group.BoardID,
	).Scan(&group.ID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// groupColumns is the column list every group query scans with scanGroup
const groupColumns = `id, user_id, name, color, position, is_default, monitoring_enabled, tile_style, created_at, updated_at, board_id`

func scanGroup(row rowScanner) (*models.Group, error) {
	group := &models.Group{}
	err := row.Scan(
		&group.ID,
		&group.UserID,
		&group.Name,
		&group.Color,
		&group.Position,
		&group.IsDefault,
		&group.MonitoringEnabled,
		&group.TileStyle,
		&group.CreatedAt,
		&group.UpdatedAt,
		&group.BoardID,
	)
	if err != nil {
		return nil, err
	}
	return group, nil
}

// queryGroups runs a query selecting groupColumns and scans every row
func (r *GroupRepository) queryGroups(ctx context.Context, query string, args ...any) ([]*models.Group, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []*models.Group
	for rows.Next() {
		group, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

// GetByID retrieves a group by ID
func (r *GroupRepository) GetByID(ctx context.Context, id string) (*models.Group, error) {
	return scanGroup(r.db.QueryRowContext(ctx, `SELECT `+groupColumns+` FROM groups WHERE id = $1`, id))
}

// CountByUserID returns the number of groups for a specific user (efficient for validation)
func (r *GroupRepository) CountByUserID(ctx context.Context, userID string) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM groups WHERE user_id = $1`
	err := r.db.QueryRowContext(ctx, query, userID).Scan(&count)
	return count, err
}

// GetAllByUserID retrieves all groups for a specific user, on all their
// boards, ordered by position
func (r *GroupRepository) GetAllByUserID(ctx context.Context, userID string) ([]*models.Group, error) {
	query := `SELECT ` + groupColumns + ` FROM groups WHERE user_id = $1 ORDER BY position ASC, created_at ASC`
	return r.queryGroups(ctx, query, userID)
}

// GetAllByBoardID retrieves the groups of one board ordered by position
func (r *GroupRepository) GetAllByBoardID(ctx context.Context, boardID string) ([]*models.Group, error) {
	query := `SELECT ` + groupColumns + ` FROM groups WHERE board_id = $1 ORDER BY position ASC, created_at ASC`
	return r.queryGroups(ctx, query, boardID)
}

// GetAllOnDefaultBoard retrieves the groups of the user's default board,
// for callers that know no boards (discovery)
func (r *GroupRepository) GetAllOnDefaultBoard(ctx context.Context, userID string) ([]*models.Group, error) {
	query := `
		SELECT ` + groupColumns + ` FROM groups
		WHERE user_id = $1 AND board_id = (SELECT id FROM boards WHERE user_id = $1 AND is_default = TRUE)
		ORDER BY position ASC, created_at ASC
	`
	return r.queryGroups(ctx, query, userID)
}

// GetDefaultByUserID retrieves the default group of the user's default board
func (r *GroupRepository) GetDefaultByUserID(ctx context.Context, userID string) (*models.Group, error) {
	query := `
		SELECT ` + groupColumns + ` FROM groups
		WHERE user_id = $1 AND is_default = TRUE
		  AND board_id = (SELECT id FROM boards WHERE user_id = $1 AND is_default = TRUE)
	`
	return scanGroup(r.db.QueryRowContext(ctx, query, userID))
}

// getDefaultByBoardID retrieves the default group of a board
func (r *GroupRepository) getDefaultByBoardID(ctx context.Context, boardID string) (*models.Group, error) {
	query := `SELECT ` + groupColumns + ` FROM groups WHERE board_id = $1 AND is_default = TRUE`
	return scanGroup(r.db.QueryRowContext(ctx, query, boardID))
}

// EnsureDefaultGroup creates the default group of the user's default board
// if it doesn't exist (atomic)
func (r *GroupRepository) EnsureDefaultGroup(ctx context.Context, userID string) (*models.Group, error) {
	return r.EnsureDefaultGroupOn(ctx, userID, "")
}

// EnsureDefaultGroupOn creates the default group of one of the user's boards
// if it doesn't exist (atomic); "" is the default board
func (r *GroupRepository) EnsureDefaultGroupOn(ctx context.Context, userID, boardID string) (*models.Group, error) {
	boardID, err := boardOr(ctx, r.db, userID, boardID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	group := &models.Group{
		ID:                uuid.New().String(),
		UserID:            userID,
		BoardID:           boardID,
		Name:              models.DefaultGroupName,
		Color:             models.DefaultGroupColor,
		Position:          0,
		IsDefault:         true,
		MonitoringEnabled: true,
		TileStyle:         models.TileStyleCards,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if r.isPostgreSQL {
		// Use INSERT ... ON CONFLICT for atomic upsert
		query := `
			INSERT INTO groups (id, user_id, name, color, position, is_default, monitoring_enabled, tile_style, created_at, updated_at, board_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (board_id) WHERE is_default = TRUE
			DO NOTHING
		`
		result, err := r.db.ExecContext(ctx, query,
			group.ID, group.UserID, group.Name, group.Color,
			group.Position, group.IsDefault, group.MonitoringEnabled, group.TileStyle, group.CreatedAt, group.UpdatedAt, group.BoardID,
		)
		if err != nil {
			return nil, err
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}

		if rowsAffected == 0 {
			// ON CONFLICT DO NOTHING means a default already exists
			return r.getDefaultByBoardID(ctx, boardID)
		}
		return group, nil
	}

	// SQLite fallback - use check-then-create pattern
	existing, err := r.getDefaultByBoardID(ctx, boardID)
	if err == nil {
		return existing, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}

	if err := r.Create(ctx, group); err != nil {
		// Check if another goroutine created it (race condition)
		existing, checkErr := r.getDefaultByBoardID(ctx, boardID)
		if checkErr == nil {
			return existing, nil
		}
		return nil, err
	}

	return group, nil
}

// Update updates an existing group (name, color, monitoring_enabled and tile_style)
func (r *GroupRepository) Update(ctx context.Context, group *models.Group) error {
	query := `
		UPDATE groups
		SET name = $1, color = $2, monitoring_enabled = $3, tile_style = $4, updated_at = $5
		WHERE id = $6 AND user_id = $7
	`

	result, err := r.db.ExecContext(
		ctx,
		query,
		group.Name,
		group.Color,
		group.MonitoringEnabled,
		group.TileStyle,
		group.UpdatedAt,
		group.ID,
		group.UserID,
	)

	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return nil
}

// Delete deletes a group (cannot delete default group)
// If deleteServices is true, also deletes all services and widgets in the group
func (r *GroupRepository) Delete(ctx context.Context, id, userID string, deleteServices bool) error {
	// First check if it's the default group
	group, err := r.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if group.UserID != userID {
		return sql.ErrNoRows // Access denied
	}

	if group.IsDefault {
		return ErrCannotDeleteDefaultGroup
	}

	// Use transaction to ensure atomicity
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// If deleteServices is true, delete all services and widgets in this group
	if deleteServices {
		for _, query := range []string{
			`DELETE FROM services WHERE group_id = $1 AND user_id = $2`,
			`DELETE FROM widgets WHERE group_id = $1 AND user_id = $2`,
		} {
			if _, err = tx.ExecContext(ctx, query, id, userID); err != nil {
				return err
			}
		}
	}

	// Delete the group
	query := `DELETE FROM groups WHERE id = $1 AND user_id = $2`

	result, err := tx.ExecContext(ctx, query, id, userID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return tx.Commit()
}

// UpdatePositions updates positions for multiple groups in a transaction
func (r *GroupRepository) UpdatePositions(ctx context.Context, userID string, positions map[string]int) error {
	if r.isPostgreSQL {
		return r.bulkUpdatePositionsPostgreSQL(ctx, userID, positions)
	}
	return r.loopUpdatePositions(ctx, userID, positions)
}

// bulkUpdatePositionsPostgreSQL uses PostgreSQL array operations
func (r *GroupRepository) bulkUpdatePositionsPostgreSQL(ctx context.Context, userID string, positions map[string]int) error {
	if len(positions) == 0 {
		return nil
	}

	groupIDs := make([]string, 0, len(positions))
	positionValues := make([]int, 0, len(positions))

	for id, pos := range positions {
		groupIDs = append(groupIDs, id)
		positionValues = append(positionValues, pos)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `
		UPDATE groups
		SET position = data.new_position,
		    updated_at = CURRENT_TIMESTAMP
		FROM (
			SELECT unnest($1::uuid[]) AS id,
			       unnest($2::int[]) AS new_position
		) AS data
		WHERE groups.id = data.id
		  AND groups.user_id = $3
	`

	result, err := tx.ExecContext(ctx, query, pq.Array(groupIDs), pq.Array(positionValues), userID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if int(rowsAffected) != len(positions) {
		return fmt.Errorf("expected to update %d groups, but updated %d: %w", len(positions), rowsAffected, sql.ErrNoRows)
	}

	return tx.Commit()
}

// loopUpdatePositions uses individual UPDATE statements (SQLite compatible)
func (r *GroupRepository) loopUpdatePositions(ctx context.Context, userID string, positions map[string]int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	query := `UPDATE groups SET position = $1, updated_at = CURRENT_TIMESTAMP WHERE id = $2 AND user_id = $3`

	for groupID, position := range positions {
		result, err := tx.ExecContext(ctx, query, position, groupID, userID)
		if err != nil {
			return err
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return err
		}

		if rowsAffected == 0 {
			return sql.ErrNoRows
		}
	}

	return tx.Commit()
}
