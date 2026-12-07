package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Personal fork (docs/PERSONAL.md).

// LoginAccountRepository stores the accounts a user signs in to their
// services with (table login_accounts). They are one JSON document per
// user that the dashboard writes and reads; here it is text.
type LoginAccountRepository struct {
	db *sql.DB
}

func NewLoginAccountRepository(db *sql.DB) *LoginAccountRepository {
	return &LoginAccountRepository{db: db}
}

// Get returns the document of a user, or "" when they have none
func (r *LoginAccountRepository) Get(ctx context.Context, userID string) (string, error) {
	var document string
	err := r.db.QueryRowContext(ctx, `SELECT accounts FROM login_accounts WHERE user_id = $1`, userID).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to load login accounts: %w", err)
	}
	return document, nil
}

// Set saves the document of a user, over the one they had
func (r *LoginAccountRepository) Set(ctx context.Context, userID, document string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO login_accounts (user_id, accounts, updated_at) VALUES ($1, $2, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id) DO UPDATE SET accounts = excluded.accounts, updated_at = CURRENT_TIMESTAMP
	`, userID, document)
	if err != nil {
		return fmt.Errorf("failed to save login accounts: %w", err)
	}
	return nil
}
