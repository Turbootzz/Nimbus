package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginAccountRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	_, err := db.Exec(`
		CREATE TABLE login_accounts (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			accounts TEXT NOT NULL,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`)
	require.NoError(t, err)
	repo := NewLoginAccountRepository(db)
	ctx := context.Background()

	document, err := repo.Get(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, document, "nothing saved yet")

	require.NoError(t, repo.Set(ctx, "user-1", `{"v":1,"accounts":[]}`))
	// Saving again replaces
	require.NoError(t, repo.Set(ctx, "user-1", `{"v":1,"accounts":[{"id":"a1","name":"Games"}]}`))
	document, err = repo.Get(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, `{"v":1,"accounts":[{"id":"a1","name":"Games"}]}`, document)

	// Each user has their own
	other, err := repo.Get(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, other)

	// A user nobody knows can't have one
	assert.Error(t, repo.Set(ctx, "user-missing", `{}`))

	// Deleting the user deletes it
	_, err = db.Exec(`DELETE FROM users WHERE id = 'user-1'`)
	require.NoError(t, err)
	document, err = repo.Get(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, document)
}

func TestPersonalPostgres_LoginAccounts(t *testing.T) {
	database, userID, services := personalPostgres(t)
	repo := NewLoginAccountRepository(database)
	ctx := context.Background()

	document, err := repo.Get(ctx, userID)
	require.NoError(t, err)
	assert.Empty(t, document)

	first := `{"v":1,"accounts":[{"id":"a1","name":"Juegos","email":"juegos@example.com","color":"#22c55e"}],"services":{}}`
	second := `{"v":1,"accounts":[{"id":"a1","name":"Año","email":"juegos@example.com","color":"#22c55e"}],"services":{"` + services[0] + `":"a1"}}`
	require.NoError(t, repo.Set(ctx, userID, first))
	require.NoError(t, repo.Set(ctx, userID, second))
	document, err = repo.Get(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, second, document)

	// Not a user ID, and a user that does not exist
	assert.Error(t, repo.Set(ctx, "not-a-uuid", `{}`))
	assert.Error(t, repo.Set(ctx, "00000000-0000-0000-0000-000000000000", `{}`))

	_, err = database.Exec(`DELETE FROM users WHERE id = $1`, userID)
	require.NoError(t, err)
	document, err = repo.Get(ctx, userID)
	require.NoError(t, err)
	assert.Empty(t, document)
}
