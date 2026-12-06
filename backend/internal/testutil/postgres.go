package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
)

// Postgres opens the EMPTY, throwaway database NIMBUS_TEST_POSTGRES_DSN
// points at, or skips the test when it is not set. A container that was just
// started takes a few seconds to accept connections, so it waits for them.
func Postgres(t testing.TB) *sql.DB {
	t.Helper()
	dsn := os.Getenv("NIMBUS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("NIMBUS_TEST_POSTGRES_DSN is not set")
	}
	database, err := OpenPostgres(dsn, 30*time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

// OpenPostgres opens dsn and pings it until it answers, for about wait. lib/pq
// has no connect timeout by default, and a context only bounds its dial, not
// the handshake after it: each attempt gets connect_timeout = attempt.
func OpenPostgres(dsn string, wait, attempt time.Duration) (*sql.DB, error) {
	cfg, err := pq.NewConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid PostgreSQL DSN: %w", err)
	}
	if cfg.ConnectTimeout == 0 || cfg.ConnectTimeout > attempt {
		cfg.ConnectTimeout = attempt
	}
	connector, err := pq.NewConnectorConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("invalid PostgreSQL DSN: %w", err)
	}
	database := sql.OpenDB(connector)

	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		if err = database.PingContext(ctx); err == nil {
			return database, nil
		}
		select {
		case <-ctx.Done():
			database.Close()
			return nil, fmt.Errorf("PostgreSQL did not accept connections within %s: %w", wait, err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
