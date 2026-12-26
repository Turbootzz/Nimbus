package repository

import (
	"context"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Of two requests with one code, the one that gets the lock last can have read
// the clock first. The code still works once.
func TestExchangeOfACodeWithAnEarlierClock(t *testing.T) {
	db := testutil.DB(t)
	ctx := context.Background()
	repo := NewOAuthGrantRepository(db)
	user, now := testutil.ID("user"), time.Now()
	_, err := db.Exec(`INSERT INTO users (id, email, name, password) VALUES ($1, 'user@example.com', 'User', 'x')`, user)
	require.NoError(t, err)
	require.NoError(t, repo.CreateGrant(ctx, &models.OAuthGrant{UserID: user, ClientID: "x", Scopes: []string{models.ScopeMCP}},
		models.OAuthToken{Hash: "code", Kind: models.OAuthCode, ExpiresAt: now.Add(time.Minute)}))

	use := func(at time.Time, access string) error {
		_, err := repo.Exchange(ctx, OAuthExchange{Hash: "code", Kind: models.OAuthCode, Now: at,
			Check: func(*models.OAuthGrant, models.OAuthToken) error { return nil },
			Issue: []models.OAuthToken{{Hash: access, Kind: models.OAuthAccessToken, ExpiresAt: now.Add(time.Hour)}}})
		return err
	}
	require.NoError(t, use(now, "first"))
	assert.ErrorIs(t, use(now.Add(-time.Second), "second"), ErrOAuthTokenInvalid)
	_, _, err = repo.GetByAccessToken(ctx, "first", now)
	assert.ErrorIs(t, err, ErrOAuthTokenInvalid, "and the connection ends")
}
