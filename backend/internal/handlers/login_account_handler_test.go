package handlers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginAccounts(t *testing.T) {
	f := newBoardFixture(t, time.Hour)
	_, err := f.db.Exec(`CREATE TABLE login_accounts (user_id TEXT PRIMARY KEY, accounts TEXT NOT NULL, updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	handler := NewLoginAccountHandler(repository.NewLoginAccountRepository(f.db))
	f.app.Get("/personal/login-accounts", handler.Get)
	f.app.Put("/personal/login-accounts", handler.Set)
	const path = "/personal/login-accounts"

	type account struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	type document struct {
		V        int               `json:"v"`
		Accounts []account         `json:"accounts"`
		Services map[string]string `json:"services"`
	}

	// Nothing yet: an empty object
	var got document
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, path, &got))
	assert.Equal(t, document{}, got)

	// Only a JSON object, and not a huge one
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `[1,2]`))
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `not json`))
	assert.Equal(t, http.StatusBadRequest, scopeSend(t, f, boardAdminID, http.MethodPut, path, `null`))
	assert.Equal(t, http.StatusRequestEntityTooLarge, scopeSend(t, f, boardAdminID, http.MethodPut, path,
		`{"note":"`+strings.Repeat("x", maxLoginAccountsBytes)+`"}`))
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, path, &got))
	assert.Equal(t, document{}, got, "refused writes change nothing")

	saved := `{"v":1,"accounts":[{"id":"a1","name":"Games","email":"games@example.com","color":"#22c55e"}],"services":{"` + sharedServiceID + `":"a1"}}`
	require.Equal(t, http.StatusOK, scopeSend(t, f, boardAdminID, http.MethodPut, path, saved))
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, path, &got))
	assert.Equal(t, document{V: 1, Accounts: []account{{ID: "a1", Email: "games@example.com"}}, Services: map[string]string{sharedServiceID: "a1"}}, got)

	// They are the caller's own: whoever looks at the board the admin
	// shares gets nothing of them, with or without the board in the query
	for _, query := range []string{"", "?board=" + sharedBoardID} {
		var other document
		require.Equal(t, http.StatusOK, scopeGet(t, f, boardUserID, path+query, &other), query)
		assert.Equal(t, document{}, other, query)
	}
	// And saving theirs leaves the admin's alone
	require.Equal(t, http.StatusOK, scopeSend(t, f, boardUserID, http.MethodPut, path, `{"v":1,"accounts":[],"services":{}}`))
	got = document{}
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, path, &got))
	assert.Len(t, got.Accounts, 1)

	// A stored document that does not parse reads as none
	_, err = f.db.Exec(`UPDATE login_accounts SET accounts = '{broken' WHERE user_id = ?`, boardAdminID)
	require.NoError(t, err)
	got = document{}
	require.Equal(t, http.StatusOK, scopeGet(t, f, boardAdminID, path, &got))
	assert.Equal(t, document{}, got)
}
