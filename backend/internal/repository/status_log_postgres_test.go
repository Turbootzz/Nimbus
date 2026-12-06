package repository

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/db"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStatusLogURLScrubOnPostgres runs migration 000043 on status log rows
// stored before health checks left the request URL out of their errors: they
// end up as utils.WithoutURL stores them now, and nothing else changes. See
// TestBoardsMigrationOnPostgres for how to run it.
func TestStatusLogURLScrubOnPostgres(t *testing.T) {
	database := testutil.Postgres(t)
	ctx := context.Background()
	t.Chdir("../..")
	require.NoError(t, db.RunMigrations(database))

	const user = "10000000-0000-0000-0000-000000000001"
	_, err := database.Exec(`INSERT INTO users (id, email, name, password, role) VALUES ($1, 'logs@example.com', 'User', 'x', 'user')`, user)
	require.NoError(t, err)
	now := time.Now()
	service := &models.Service{UserID: user, Name: "NAS", URL: "http://nas.lan", Status: models.StatusUnknown, IconType: models.IconTypeEmoji, CardSize: models.CardSize2x1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, NewServiceRepository(database).Create(ctx, service))

	refused := errors.New("dial tcp 192.168.1.5:443: connect: connection refused")
	scrubbed := []error{
		&url.Error{Op: "Get", URL: `https://admin:***@nas.lan/api?apikey=SECRET&q="x"`, Err: refused},
		&url.Error{Op: "parse", URL: "http://nas.lan/%zz?token=SECRET", Err: url.EscapeError("%zz")},
		&url.Error{Op: "Get", URL: "http://nas.lan/?token=SECRET", Err: &url.Error{Op: "parse", URL: "http://nas.lan/?token=SECRET", Err: refused}},
		&url.Error{Op: "Get", URL: "https://nas.lan/?key=SECRET", Err: errors.New(`tls: failed to verify certificate: x509: certificate is valid for "nas", not "nas.lan"`)},
	}
	kept := []string{
		"HTTP 503",
		"cannot resolve .local domain nas.local: no such host (mDNS may not be available)",
		`Get https://nas.lan/?key=SECRET: not quoted the way Go quotes a URL`,
		`Post "https://nas.lan/?key=SECRET": not a health check request`,
	}

	logs := NewStatusLogRepository(database)
	want := map[string]*string{}
	add := func(message *string, expected *string) {
		t.Helper()
		entry := &models.StatusLog{ServiceID: service.ID, Status: models.StatusOffline, ErrorMessage: message, CheckedAt: now.Add(-time.Duration(len(want)) * time.Minute)}
		require.NoError(t, logs.Create(ctx, entry))
		want[entry.ID] = expected
	}
	up, err := os.ReadFile(filepath.Join("internal", "db", "migrations", "000043_scrub_status_log_urls.up.sql"))
	require.NoError(t, err)
	conn, err := database.Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	// A server can still read backslashes in strings the old way
	for _, setting := range []string{"on", "off"} {
		for _, err := range scrubbed {
			add(new(err.Error()), new(utils.WithoutURL(err).Error()))
		}
		for _, message := range kept {
			add(new(message), new(message))
		}
		add(nil, nil)

		// The rows were stored after the runner applied it: run the file again
		_, err = conn.ExecContext(ctx, "SET standard_conforming_strings = "+setting)
		require.NoError(t, err)
		_, err = conn.ExecContext(ctx, string(up))
		require.NoError(t, err, "standard_conforming_strings = %s", setting)
	}

	// What REST (metrics, status logs) and MCP read
	stored, err := logs.GetLatestByServiceID(ctx, service.ID, 100)
	require.NoError(t, err)
	got := map[string]*string{}
	for _, entry := range stored {
		got[entry.ID] = entry.ErrorMessage
	}
	assert.Equal(t, want, got)
	last, err := logs.GetLastError(ctx, service.ID, now.Add(-time.Hour), now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, refused.Error(), *last.ErrorMessage)
}
