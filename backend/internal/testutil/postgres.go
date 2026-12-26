package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// OpenPostgres opens dsn and pings it until it answers, for about wait. lib/pq
// has no connect timeout by default, and a context only bounds its dial, not
// the handshake after it: each attempt gets connect_timeout = attempt.
func OpenPostgres(dsn string, wait, attempt time.Duration) (*sql.DB, error) {
	return openDatabase(dsn, "", wait, attempt)
}

// databaseConfig reads a DSN, a URL or key=value pairs, and puts another
// database name in it; "" keeps the one it names. Everything else in the DSN
// stays, TLS settings included.
func databaseConfig(dsn, name string) (pq.Config, error) {
	cfg, err := pq.NewConfig(dsn)
	if err != nil {
		return pq.Config{}, fmt.Errorf("invalid PostgreSQL DSN: %w", err)
	}
	if name != "" {
		cfg.Database = name
	}
	return cfg, nil
}

// openDatabase is OpenPostgres on another database of the same server; ""
// keeps the one the DSN names.
func openDatabase(dsn, name string, wait, attempt time.Duration) (*sql.DB, error) {
	cfg, err := databaseConfig(dsn, name)
	if err != nil {
		return nil, err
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
