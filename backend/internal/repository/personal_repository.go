package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nimbus/backend/internal/models"
)

// Personal fork (docs/PERSONAL.md): the repositories of the 9xxxxx tables
// other than service_checks.

// ServiceTagRepository stores the tags of services (table service_tags)
type ServiceTagRepository struct {
	db *sql.DB
}

func NewServiceTagRepository(db *sql.DB) *ServiceTagRepository {
	return &ServiceTagRepository{db: db}
}

// ListByUserID returns the tags of each of a user's services that has any
func (r *ServiceTagRepository) ListByUserID(ctx context.Context, userID string) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.service_id, t.tag
		FROM service_tags t
		JOIN services s ON s.id = t.service_id
		WHERE s.user_id = $1
		ORDER BY t.tag
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list service tags: %w", err)
	}
	defer rows.Close()

	tags := map[string][]string{}
	for rows.Next() {
		var serviceID, tag string
		if err := rows.Scan(&serviceID, &tag); err != nil {
			return nil, fmt.Errorf("failed to scan service tag: %w", err)
		}
		tags[serviceID] = append(tags[serviceID], tag)
	}
	return tags, rows.Err()
}

// Set replaces the tags of a service. The tags must be normalized.
func (r *ServiceTagRepository) Set(ctx context.Context, serviceID string, tags []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM service_tags WHERE service_id = $1`, serviceID); err != nil {
		return fmt.Errorf("failed to clear service tags: %w", err)
	}
	for _, tag := range tags {
		if _, err := tx.ExecContext(ctx, `INSERT INTO service_tags (service_id, tag) VALUES ($1, $2)`, serviceID, tag); err != nil {
			return fmt.Errorf("failed to add service tag: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}
	return nil
}

// GroupParentRepository stores which group sits under which (table group_parents)
type GroupParentRepository struct {
	db *sql.DB
}

func NewGroupParentRepository(db *sql.DB) *GroupParentRepository {
	return &GroupParentRepository{db: db}
}

// ListByUserID returns the parent of each of a user's groups that has one
func (r *GroupParentRepository) ListByUserID(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT p.group_id, p.parent_id
		FROM group_parents p
		JOIN groups g ON g.id = p.group_id
		WHERE g.user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list group parents: %w", err)
	}
	defer rows.Close()

	parents := map[string]string{}
	for rows.Next() {
		var groupID, parentID string
		if err := rows.Scan(&groupID, &parentID); err != nil {
			return nil, fmt.Errorf("failed to scan group parent: %w", err)
		}
		parents[groupID] = parentID
	}
	return parents, rows.Err()
}

// Set puts a group under a parent; an empty parent makes it top-level again
func (r *GroupParentRepository) Set(ctx context.Context, groupID, parentID string) error {
	var err error
	if parentID == "" {
		_, err = r.db.ExecContext(ctx, `DELETE FROM group_parents WHERE group_id = $1`, groupID)
	} else {
		_, err = r.db.ExecContext(ctx, `
			INSERT INTO group_parents (group_id, parent_id) VALUES ($1, $2)
			ON CONFLICT (group_id) DO UPDATE SET parent_id = excluded.parent_id
		`, groupID, parentID)
	}
	if err != nil {
		return fmt.Errorf("failed to set group parent: %w", err)
	}
	return nil
}

// GroupLayoutRepository stores the free layout of tabs (table group_layouts).
// A layout is a JSON document the dashboard writes and reads; here it is text.
type GroupLayoutRepository struct {
	db *sql.DB
}

func NewGroupLayoutRepository(db *sql.DB) *GroupLayoutRepository {
	return &GroupLayoutRepository{db: db}
}

// ListByUserID returns the layout of each of a user's groups that has one
func (r *GroupLayoutRepository) ListByUserID(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT l.group_id, l.layout
		FROM group_layouts l
		JOIN groups g ON g.id = l.group_id
		WHERE g.user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list group layouts: %w", err)
	}
	defer rows.Close()

	layouts := map[string]string{}
	for rows.Next() {
		var groupID, layout string
		if err := rows.Scan(&groupID, &layout); err != nil {
			return nil, fmt.Errorf("failed to scan group layout: %w", err)
		}
		layouts[groupID] = layout
	}
	return layouts, rows.Err()
}

// Set saves the layout of a group, over the one it had
func (r *GroupLayoutRepository) Set(ctx context.Context, groupID, layout string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO group_layouts (group_id, layout, updated_at) VALUES ($1, $2, CURRENT_TIMESTAMP)
		ON CONFLICT (group_id) DO UPDATE SET layout = excluded.layout, updated_at = CURRENT_TIMESTAMP
	`, groupID, layout)
	if err != nil {
		return fmt.Errorf("failed to save group layout: %w", err)
	}
	return nil
}

// Delete removes the layout of a group: its tab goes back to the standard grid
func (r *GroupLayoutRepository) Delete(ctx context.Context, groupID string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM group_layouts WHERE group_id = $1`, groupID); err != nil {
		return fmt.Errorf("failed to delete group layout: %w", err)
	}
	return nil
}

// ServiceReleaseRepository stores the repository and newest release of the
// app behind a service (table service_releases)
type ServiceReleaseRepository struct {
	db *sql.DB
}

func NewServiceReleaseRepository(db *sql.DB) *ServiceReleaseRepository {
	return &ServiceReleaseRepository{db: db}
}

const serviceReleaseColumns = `r.service_id, r.repo, r.latest_version, r.latest_url, r.seen_version, r.checked_at, r.last_error`

func scanServiceRelease(row interface{ Scan(...any) error }) (*models.ServiceRelease, error) {
	var release models.ServiceRelease
	var checked sql.NullTime
	if err := row.Scan(&release.ServiceID, &release.Repo, &release.LatestVersion, &release.LatestURL, &release.SeenVersion, &checked, &release.LastError); err != nil {
		return nil, err
	}
	release.CheckedAt = nullTimePtr(checked)
	release.Derive()
	return &release, nil
}

func (r *ServiceReleaseRepository) query(ctx context.Context, query string, args ...any) ([]models.ServiceRelease, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list service releases: %w", err)
	}
	defer rows.Close()

	releases := []models.ServiceRelease{}
	for rows.Next() {
		release, err := scanServiceRelease(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan service release: %w", err)
		}
		releases = append(releases, *release)
	}
	return releases, rows.Err()
}

// ListByUserID returns the releases of a user's services that track a repository
func (r *ServiceReleaseRepository) ListByUserID(ctx context.Context, userID string) ([]models.ServiceRelease, error) {
	return r.query(ctx, `
		SELECT `+serviceReleaseColumns+`
		FROM service_releases r
		JOIN services s ON s.id = r.service_id
		WHERE s.user_id = $1
	`, userID)
}

// ListDue returns up to limit releases not checked since before, the
// longest unchecked first
func (r *ServiceReleaseRepository) ListDue(ctx context.Context, before time.Time, limit int) ([]models.ServiceRelease, error) {
	return r.query(ctx, `
		SELECT `+serviceReleaseColumns+`
		FROM service_releases r
		WHERE r.checked_at IS NULL OR r.checked_at < $1
		ORDER BY r.checked_at IS NOT NULL, r.checked_at
		LIMIT $2
	`, before, limit)
}

// Get returns the release of a service, or nil when it tracks no repository
func (r *ServiceReleaseRepository) Get(ctx context.Context, serviceID string) (*models.ServiceRelease, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+serviceReleaseColumns+` FROM service_releases r WHERE r.service_id = $1`, serviceID)
	release, err := scanServiceRelease(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get service release: %w", err)
	}
	return release, nil
}

// SetRepo makes a service track a repository; "" stops the tracking.
// Another repository starts from scratch: nothing is known about it yet.
func (r *ServiceReleaseRepository) SetRepo(ctx context.Context, serviceID, repo string) error {
	var err error
	if repo == "" {
		_, err = r.db.ExecContext(ctx, `DELETE FROM service_releases WHERE service_id = $1`, serviceID)
	} else {
		_, err = r.db.ExecContext(ctx, `
			INSERT INTO service_releases (service_id, repo) VALUES ($1, $2)
			ON CONFLICT (service_id) DO UPDATE SET
				latest_version = CASE WHEN service_releases.repo = excluded.repo THEN service_releases.latest_version ELSE '' END,
				latest_url = CASE WHEN service_releases.repo = excluded.repo THEN service_releases.latest_url ELSE '' END,
				seen_version = CASE WHEN service_releases.repo = excluded.repo THEN service_releases.seen_version ELSE '' END,
				checked_at = CASE WHEN service_releases.repo = excluded.repo THEN service_releases.checked_at ELSE NULL END,
				last_error = CASE WHEN service_releases.repo = excluded.repo THEN service_releases.last_error ELSE '' END,
				repo = excluded.repo
		`, serviceID, repo)
	}
	if err != nil {
		return fmt.Errorf("failed to set service repository: %w", err)
	}
	return nil
}

// SaveCheck records what a look at the repository found. The first version
// ever seen also becomes the acknowledged one: only a later release is news.
func (r *ServiceReleaseRepository) SaveCheck(ctx context.Context, serviceID, version, url, lastError string, at time.Time) error {
	var err error
	if lastError != "" {
		_, err = r.db.ExecContext(ctx, `UPDATE service_releases SET checked_at = $1, last_error = $2 WHERE service_id = $3`, at, lastError, serviceID)
	} else {
		_, err = r.db.ExecContext(ctx, `
			UPDATE service_releases SET
				checked_at = $1,
				last_error = '',
				latest_version = $2,
				latest_url = $3,
				seen_version = CASE WHEN seen_version = '' THEN $2 ELSE seen_version END
			WHERE service_id = $4
		`, at, version, url, serviceID)
	}
	if err != nil {
		return fmt.Errorf("failed to save release check: %w", err)
	}
	return nil
}

// MarkSeen acknowledges the newest release of a service
func (r *ServiceReleaseRepository) MarkSeen(ctx context.Context, serviceID string) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE service_releases SET seen_version = latest_version WHERE service_id = $1`, serviceID); err != nil {
		return fmt.Errorf("failed to acknowledge release: %w", err)
	}
	return nil
}

// RaindropLinkRepository remembers which Raindrop bookmarks a user's sync
// has handled (table raindrop_links)
type RaindropLinkRepository struct {
	db *sql.DB
}

func NewRaindropLinkRepository(db *sql.DB) *RaindropLinkRepository {
	return &RaindropLinkRepository{db: db}
}

// Handled returns the IDs of the bookmarks a user's sync has dealt with:
// those that became a tile and those it ignores
func (r *RaindropLinkRepository) Handled(ctx context.Context, userID string) (map[int64]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT raindrop_id FROM raindrop_links WHERE user_id = $1`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list raindrop links: %w", err)
	}
	defer rows.Close()

	handled := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan raindrop link: %w", err)
		}
		handled[id] = true
	}
	return handled, rows.Err()
}

// Link marks a bookmark as handled: serviceID is the tile it became, nil
// ignores it. A bookmark that is handled already is left as it is.
func (r *RaindropLinkRepository) Link(ctx context.Context, userID string, raindropID int64, url string, serviceID *string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO raindrop_links (user_id, raindrop_id, url, service_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, raindrop_id) DO NOTHING
	`, userID, raindropID, url, serviceID)
	if err != nil {
		return fmt.Errorf("failed to link raindrop: %w", err)
	}
	return nil
}

// RaindropIntegration names one Raindrop integration and its owner
type RaindropIntegration struct {
	ID     string
	UserID string
}

// Integrations returns every Raindrop integration, of all users, for the
// periodic sync
func (r *RaindropLinkRepository) Integrations(ctx context.Context) ([]RaindropIntegration, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, user_id FROM integrations WHERE kind = 'raindrop'`)
	if err != nil {
		return nil, fmt.Errorf("failed to list raindrop integrations: %w", err)
	}
	defer rows.Close()

	var list []RaindropIntegration
	for rows.Next() {
		var item RaindropIntegration
		if err := rows.Scan(&item.ID, &item.UserID); err != nil {
			return nil, fmt.Errorf("failed to scan raindrop integration: %w", err)
		}
		list = append(list, item)
	}
	return list, rows.Err()
}
