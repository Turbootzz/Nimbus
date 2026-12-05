package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nimbus/backend/internal/models"
)

// ServiceCheckRepository stores how each service is checked (personal
// fork, table service_checks). Every write is an upsert: a service only
// gets a row once something about it differs from the defaults or it has
// been checked.
type ServiceCheckRepository struct {
	db *sql.DB
}

func NewServiceCheckRepository(db *sql.DB) *ServiceCheckRepository {
	return &ServiceCheckRepository{db: db}
}

const serviceCheckColumns = `c.service_id, c.check_type, c.check_target, c.interval_seconds, c.accepted_codes,
	c.maintenance_until, c.cert_expires_at, c.last_checked_at`

func scanServiceCheck(row interface{ Scan(...any) error }) (*models.ServiceCheck, error) {
	var check models.ServiceCheck
	var maintenance, cert, checked sql.NullTime
	if err := row.Scan(&check.ServiceID, &check.CheckType, &check.CheckTarget, &check.IntervalSeconds, &check.AcceptedCodes,
		&maintenance, &cert, &checked); err != nil {
		return nil, err
	}
	check.MaintenanceUntil = nullTimePtr(maintenance)
	check.CertExpiresAt = nullTimePtr(cert)
	check.LastCheckedAt = nullTimePtr(checked)
	return &check, nil
}

func nullTimePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// Get returns a service's check, or nil when it has none
func (r *ServiceCheckRepository) Get(ctx context.Context, serviceID string) (*models.ServiceCheck, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+serviceCheckColumns+` FROM service_checks c WHERE c.service_id = $1`, serviceID)
	check, err := scanServiceCheck(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get service check: %w", err)
	}
	return check, nil
}

// ListByUserID returns the checks of all of a user's services that have one
func (r *ServiceCheckRepository) ListByUserID(ctx context.Context, userID string) ([]models.ServiceCheck, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+serviceCheckColumns+`
		FROM service_checks c
		JOIN services s ON s.id = c.service_id
		WHERE s.user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list service checks: %w", err)
	}
	defer rows.Close()

	checks := []models.ServiceCheck{}
	for rows.Next() {
		check, err := scanServiceCheck(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan service check: %w", err)
		}
		checks = append(checks, *check)
	}
	return checks, rows.Err()
}

// SaveSettings sets how a service is checked. The request must be normalized.
func (r *ServiceCheckRepository) SaveSettings(ctx context.Context, serviceID string, req models.ServiceCheckRequest) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO service_checks (service_id, check_type, check_target, interval_seconds, accepted_codes)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (service_id) DO UPDATE SET
			check_type = excluded.check_type,
			check_target = excluded.check_target,
			interval_seconds = excluded.interval_seconds,
			accepted_codes = excluded.accepted_codes
	`, serviceID, req.CheckType, req.CheckTarget, req.IntervalSeconds, req.AcceptedCodes)
	if err != nil {
		return fmt.Errorf("failed to save service check: %w", err)
	}
	return nil
}

// SetMaintenance pauses a service's periodic checks until the given moment;
// nil ends the maintenance
func (r *ServiceCheckRepository) SetMaintenance(ctx context.Context, serviceID string, until *time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO service_checks (service_id, maintenance_until) VALUES ($1, $2)
		ON CONFLICT (service_id) DO UPDATE SET maintenance_until = excluded.maintenance_until
	`, serviceID, until)
	if err != nil {
		return fmt.Errorf("failed to set maintenance: %w", err)
	}
	return nil
}

// SetMaintenanceForUser does SetMaintenance for all of a user's services
// and returns how many that were
func (r *ServiceCheckRepository) SetMaintenanceForUser(ctx context.Context, userID string, until *time.Time) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Two statements: a parameter in the SELECT list of an INSERT has no
	// type PostgreSQL can tell
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO service_checks (service_id)
		SELECT s.id FROM services s WHERE s.user_id = $1
		ON CONFLICT (service_id) DO NOTHING
	`, userID); err != nil {
		return 0, fmt.Errorf("failed to set maintenance: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE service_checks SET maintenance_until = $1
		WHERE service_id IN (SELECT s.id FROM services s WHERE s.user_id = $2)
	`, until, userID)
	if err != nil {
		return 0, fmt.Errorf("failed to set maintenance: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit: %w", err)
	}
	return affected, nil
}

// MarkChecked records when a service was last checked and when the
// certificate it showed ends (nil when the check saw none). keepCert leaves
// the recorded certificate as it is: a check that failed before it saw one
// says nothing about it.
func (r *ServiceCheckRepository) MarkChecked(ctx context.Context, serviceID string, at time.Time, certExpiresAt *time.Time, keepCert bool) error {
	query := `
		INSERT INTO service_checks (service_id, last_checked_at, cert_expires_at) VALUES ($1, $2, $3)
		ON CONFLICT (service_id) DO UPDATE SET
			last_checked_at = excluded.last_checked_at,
			cert_expires_at = excluded.cert_expires_at
	`
	args := []any{serviceID, at, certExpiresAt}
	if keepCert {
		query = `
			INSERT INTO service_checks (service_id, last_checked_at) VALUES ($1, $2)
			ON CONFLICT (service_id) DO UPDATE SET last_checked_at = excluded.last_checked_at
		`
		args = args[:2]
	}
	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("failed to mark service checked: %w", err)
	}
	return nil
}
