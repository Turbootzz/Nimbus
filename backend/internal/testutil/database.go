package testutil

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
	nimbusdb "github.com/nimbus/backend/internal/db"
)

// DB gives the test a PostgreSQL database with every migration applied and
// nothing in it but what the migrations put there: the schema production has,
// with its constraints, indexes and uuid columns.
//
// The databases are kept and used again, by later tests and later runs.
// Creating or dropping a database makes PostgreSQL write a checkpoint, and on
// a server that is busy with other work that took half a minute. A test gets
// a database no other test or process is using, emptied first.
//
// The server comes from NIMBUS_TEST_POSTGRES_DSN, or else from what the app
// itself uses (DB_URL, or DB_HOST, DB_PORT, DB_USER and DB_PASSWORD), in the
// environment or in its .env file: whoever can run Nimbus can run its tests. The role must
// be allowed to create databases. Without a server, or with one that does not
// answer, the test is skipped, except in CI, where that would hide every
// database test at once.
func DB(t testing.TB) *sql.DB {
	t.Helper()
	admin, dsn := testServer(t)
	template, err := migratedTemplate(admin, dsn)
	if err != nil {
		unusable(t, "Failed to prepare the test template database", err)
	}
	database, err := claim(admin, dsn, template)
	if err != nil {
		unusable(t, "Failed to get a test database", err)
	}
	// A handle of its own: tests close what they are given
	handle, err := openDatabase(dsn, database.name, 30*time.Second, 5*time.Second)
	if err != nil {
		release(database)
		t.Fatalf("Failed to open the test database: %v", err)
	}
	t.Cleanup(func() {
		handle.Close()
		release(database)
	})
	return handle
}

// EmptyDB gives the test its own PostgreSQL database without any tables, for
// a test that runs migrations itself. It is created and dropped, so keep it
// to the few tests that need it. See DB for where the server is.
func EmptyDB(t testing.TB) *sql.DB {
	t.Helper()
	admin, dsn := testServer(t)
	name := "nimbus_test_empty_" + uuid.NewString()[:13]
	if _, err := admin.Exec(`CREATE DATABASE ` + pq.QuoteIdentifier(name) + ` TEMPLATE template0`); err != nil {
		unusable(t, "Failed to create the test database", err)
	}
	drop := func() {
		if _, err := admin.Exec(`DROP DATABASE IF EXISTS ` + pq.QuoteIdentifier(name) + ` WITH (FORCE)`); err != nil {
			t.Logf("Could not drop test database %s: %v", name, err)
		}
	}
	database, err := openDatabase(dsn, name, 30*time.Second, 5*time.Second)
	if err != nil {
		drop()
		t.Fatalf("Failed to open the test database: %v", err)
	}
	t.Cleanup(func() {
		database.Close()
		drop()
	})
	return database
}

// unusable ends a test that could not get its database. A role that may not
// create databases is a setup the app runs fine on: like a missing server,
// that skips on a developer's machine and fails in CI.
func unusable(t testing.TB, what string, err error) {
	t.Helper()
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "42501" && os.Getenv("CI") == "" {
		t.Skipf("%s: %v. The tests need a role that may create databases (ALTER ROLE ... CREATEDB), or NIMBUS_TEST_POSTGRES_DSN", what, err)
	}
	t.Fatalf("%s: %v", what, err)
}

// ID turns a readable name into a fixed UUID, so fixtures can say
// ID("user-1") where the schema wants a uuid: the same name gives the same id.
func ID(name string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(name)).String()
}

// server is what the tests of one package share: a connection pool for
// creating databases, the name of the migrated template, and the databases
// this process holds that no test is using right now.
var server struct {
	sync.Mutex
	admin    *sql.DB
	err      error // why there is no admin; decided once
	template string
	free     []*claimed
}

// claimed is a test database this process holds
type claimed struct {
	name string
	// hold is one session in the database with an advisory lock: the claim.
	// It ends with the process, so nothing has to be given back.
	hold *sql.Conn
	// used: a test wrote to it since it was last emptied
	used bool
}

// backendDir is the directory with go.mod, found from the working directory:
// a test starts in the directory of its package. (The path of this source
// file would not do: -trimpath takes it out of the binary.)
var backendDir = func() string {
	dir, err := os.Getwd()
	for err == nil {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "."
}()

// envFiles are the .env files the app loads, nearest first: backend/.env and
// the one in the repository root. A variable so a test can leave them out.
var envFiles = []string{filepath.Join(backendDir, ".env"), filepath.Join(backendDir, "..", ".env")}

// appSetting reads one of the app's settings: from the environment, or else
// from its .env file
func appSetting(key string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	for _, file := range envFiles {
		if values, err := godotenv.Read(file); err == nil {
			return values[key]
		}
	}
	return ""
}

// serverDSN returns the DSN of a database on the test server, "" without one
func serverDSN() string {
	if dsn := os.Getenv("NIMBUS_TEST_POSTGRES_DSN"); dsn != "" {
		return dsn
	}
	// As the app: DB_URL wins over the separate settings
	if dsn := appSetting("DB_URL"); dsn != "" {
		return dsn
	}
	host, user := appSetting("DB_HOST"), appSetting("DB_USER")
	if host == "" || user == "" {
		return ""
	}
	port := appSetting("DB_PORT")
	if port == "" {
		port = "5432"
	}
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, appSetting("DB_PASSWORD")),
		Host:     host + ":" + port,
		Path:     "/postgres",
		RawQuery: "sslmode=disable",
	}
	return dsn.String()
}

// testServer returns the shared pool and the DSN it was opened with, or skips
func testServer(t testing.TB) (*sql.DB, string) {
	t.Helper()
	inCI := os.Getenv("CI") != ""
	missing := func(reason string) {
		t.Helper()
		if inCI {
			t.Fatal(reason)
		}
		t.Skip(reason)
	}

	dsn := serverDSN()
	if dsn == "" {
		missing("no PostgreSQL for the tests: set NIMBUS_TEST_POSTGRES_DSN, or DB_URL or DB_HOST and DB_USER as for the app (.env works)")
	}

	server.Lock()
	defer server.Unlock()
	if server.admin == nil && server.err == nil {
		// A CI service may still be starting; a developer's server is up or
		// it is not, and the answer is the same for every test after this one
		wait := 3 * time.Second
		if inCI {
			wait = 30 * time.Second
		}
		// The pool lives as long as the test binary
		server.admin, server.err = OpenPostgres(dsn, wait, wait)
	}
	if server.err != nil {
		missing(fmt.Sprintf("the PostgreSQL for the tests does not answer: %v", server.err))
	}
	return server.admin, dsn
}

// templateLock serialises the template's creation between the test binaries
// of different packages, which go test runs side by side.
const templateLock = 7_216_321

// migratedTemplate returns the name of a database that has every migration
// applied, creating it when this set of migrations has none yet.
func migratedTemplate(admin *sql.DB, dsn string) (string, error) {
	server.Lock()
	defer server.Unlock()
	if server.template != "" {
		return server.template, nil
	}

	dir := migrationsDir()
	name, err := templateName(dir)
	if err != nil {
		return "", err
	}

	// One session for the whole step: the advisory lock belongs to it
	ctx := context.Background()
	session, err := admin.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer session.Close()
	if _, err := session.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, templateLock); err != nil {
		return "", fmt.Errorf("lock: %w", err)
	}
	defer session.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, templateLock)

	var exists bool
	if err := session.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		// Under a temporary name first: a run that dies halfway leaves no
		// template that looks finished
		building := pq.QuoteIdentifier(name + "_building")
		if _, err := session.ExecContext(ctx, `DROP DATABASE IF EXISTS `+building+` WITH (FORCE)`); err != nil {
			return "", err
		}
		// template0: template1 may hold what someone once put there
		if _, err := session.ExecContext(ctx, `CREATE DATABASE `+building+` TEMPLATE template0`); err != nil {
			return "", err
		}
		if err := migrate(dsn, name+"_building", dir); err != nil {
			return "", err
		}
		rename := `ALTER DATABASE ` + building + ` RENAME TO ` + pq.QuoteIdentifier(name)
		if err := whileInUse(func() error { _, err := session.ExecContext(ctx, rename); return err }); err != nil {
			return "", err
		}
	}
	server.template = name
	return name, nil
}

func migrate(dsn, database, dir string) error {
	conn, err := openDatabase(dsn, database, 30*time.Second, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := nimbusdb.RunMigrationsFrom(conn, dir, io.Discard); err != nil {
		return err
	}
	_, err = conn.Exec(saveSeed)
	return err
}

// whileInUse retries a statement that PostgreSQL refuses while another
// session is connected to the database: a session that was just closed takes
// a moment to be gone.
func whileInUse(run func() error) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := run()
		var pqErr *pq.Error
		if err == nil || !errors.As(err, &pqErr) || pqErr.Code != "55006" || time.Now().After(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// claimLock is the advisory lock a process takes inside a test database to
// claim it. Advisory locks count per database.
const claimLock = 1

// claim returns an emptied test database that nobody else is using: one this
// process already holds, or the first of nimbus_test_<migrations>_0, _1, ...
// that is free, created from the template when it does not exist yet.
func claim(admin *sql.DB, dsn, template string) (*claimed, error) {
	ctx := context.Background()
	server.Lock()
	var database *claimed
	if last := len(server.free) - 1; last >= 0 {
		database, server.free = server.free[last], server.free[:last]
	}
	server.Unlock()

	for n := 0; database == nil; n++ {
		name := strings.Replace(template, "_template_", "_", 1) + "_" + strconv.Itoa(n)
		create := `CREATE DATABASE ` + pq.QuoteIdentifier(name) + ` TEMPLATE ` + pq.QuoteIdentifier(template)
		err := whileInUse(func() error { _, err := admin.Exec(create); return err })
		var pqErr *pq.Error
		fresh := err == nil
		// It exists (42P04), or another process made it at this very moment
		// (23505 on the catalog's name index): see if it is free
		if err != nil && !(errors.As(err, &pqErr) && (pqErr.Code == "42P04" || pqErr.Code == "23505")) {
			return nil, err
		}
		pool, err := openDatabase(dsn, name, 30*time.Second, 5*time.Second)
		if err != nil {
			return nil, err
		}
		// The lock belongs to one session: keep exactly that one
		hold, err := pool.Conn(ctx)
		if err != nil {
			pool.Close()
			return nil, err
		}
		var mine bool
		// Emptying waits for locks; a test that left a transaction open
		// should make the next one fail, not hang
		err = hold.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1), set_config('lock_timeout', '20s', false)`, claimLock).Scan(&mine, new(string))
		if err != nil || !mine {
			hold.Close()
			pool.Close()
			if err != nil {
				return nil, err
			}
			continue
		}
		// One that was there may hold what an earlier run left behind
		database = &claimed{name: name, hold: hold, used: !fresh}
	}

	if database.used {
		if _, err := database.hold.ExecContext(ctx, emptyTables); err != nil {
			// Still claimed, and still not empty: the next test tries again
			release(database)
			return nil, fmt.Errorf("empty %s: %w", database.name, err)
		}
	}
	database.used = true
	return database, nil
}

// release makes the database available to the next test of this process
func release(database *claimed) {
	server.Lock()
	defer server.Unlock()
	server.free = append(server.free, database)
}

// seedSchema keeps a copy of the rows the migrations insert (settings), so a
// used database can be put back the way the migrations leave it.
const seedSchema = "nimbus_test_seed"

// saveSeed copies every table that has rows after the migrations
const saveSeed = `
DO $$
DECLARE t text; n bigint;
BEGIN
	CREATE SCHEMA ` + seedSchema + `;
	FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_migrations' LOOP
		EXECUTE format('SELECT count(*) FROM public.%I', t) INTO n;
		IF n > 0 THEN
			EXECUTE format('CREATE TABLE ` + seedSchema + `.%I AS TABLE public.%I', t, t);
		END IF;
	END LOOP;
END $$`

// emptyTables removes every row and puts the saved ones back
const emptyTables = `
DO $$
DECLARE tables text; t text;
BEGIN
	SELECT string_agg(format('public.%I', tablename), ', ') INTO tables
	FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_migrations';
	EXECUTE 'TRUNCATE ' || tables || ' RESTART IDENTITY CASCADE';
	FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = '` + seedSchema + `' LOOP
		EXECUTE format('INSERT INTO public.%I SELECT * FROM ` + seedSchema + `.%I', t, t);
	END LOOP;
END $$`

func migrationsDir() string {
	return filepath.Join(backendDir, "internal", "db", "migrations")
}

// templateName depends on the migrations, so a new or changed migration gets
// a new template and other checkouts keep theirs.
// ponytail: the databases of older migrations stay on the server, since a
// test run in another worktree may be using them right now. Drop nimbus_test_*
// by hand now and then (docs/DEVELOPMENT.md has the command).
func templateName(dir string) (string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil || len(files) == 0 {
		return "", fmt.Errorf("no migrations in %s", dir)
	}
	sort.Strings(files)
	sum := sha256.New()
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		sum.Write([]byte(filepath.Base(file)))
		sum.Write(raw)
	}
	// A template made by an older version of this helper is not this one
	sum.Write([]byte(saveSeed))
	return "nimbus_test_template_" + hex.EncodeToString(sum.Sum(nil))[:12], nil
}
