package testutil

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func TestDB_HasTheRealSchemaAndIsItsOwn(t *testing.T) {
	first, second := DB(t), DB(t)

	files, err := filepath.Glob(filepath.Join(migrationsDir(), "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := first.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(files) || applied == 0 {
		t.Errorf("applied %d migrations, the directory has %d", applied, len(files))
	}

	// The real schema: a uuid id, and a row in one database is not in the other
	id := ID("user-1")
	if _, err := first.Exec(`INSERT INTO users (id, email, name, password) VALUES ($1, 'one@example.com', 'One', 'hash')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Exec(`INSERT INTO users (id, email, name, password) VALUES ('not-a-uuid', 'two@example.com', 'Two', 'hash')`); err == nil {
		t.Error("a users.id that is not a uuid was accepted")
	}
	// A constraint the hand-written test schemas never had
	if _, err := first.Exec(`INSERT INTO users (id, email, name) VALUES ($1, 'three@example.com', 'Three')`, ID("user-3")); err == nil {
		t.Error("a user without a password or a provider id was accepted")
	}
	var users int
	if err := second.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 0 {
		t.Errorf("the second database has %d users of the first", users)
	}
}

// A database is used again by the next test: empty, with the rows the
// migrations insert back as they were, and whatever the last test did to its
// handle.
func TestDB_IsEmptiedBeforeTheNextTest(t *testing.T) {
	var name string
	t.Run("a test that leaves things behind", func(t *testing.T) {
		database := DB(t)
		if err := database.QueryRow(`SELECT current_database()`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO users (id, email, name, password) VALUES ('` + ID("user-1") + `', 'left@example.com', 'Left', 'hash')`,
			`UPDATE system_settings SET value = 'false' WHERE key = 'public_registration_enabled'`,
			`DELETE FROM system_settings WHERE key <> 'public_registration_enabled'`,
		} {
			if _, err := database.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		database.Close() // as many tests do
	})
	t.Run("the next test", func(t *testing.T) {
		database := DB(t)
		var again string
		var users, settings int
		var registration string
		err := database.QueryRow(`
			SELECT current_database(), (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM system_settings),
				(SELECT value FROM system_settings WHERE key = 'public_registration_enabled')`).Scan(&again, &users, &settings, &registration)
		if err != nil {
			t.Fatal(err)
		}
		if again != name {
			t.Errorf("got database %s, the last test had %s: nothing was reused", again, name)
		}
		if users != 0 || settings < 2 || registration != "true" {
			t.Errorf("users = %d, settings = %d, registration = %q: not as the migrations leave it", users, settings, registration)
		}
	})
}

// Tests add a trigger to make a write fail. A run that is killed before the
// test's cleanup must not leave it for the tests after it.
func TestDB_DropsWhatTheLastTestAddedToTheSchema(t *testing.T) {
	const extras = `
		SELECT (SELECT COUNT(*) FROM pg_trigger WHERE NOT tgisinternal),
			(SELECT COUNT(*) FROM pg_proc WHERE proname = 'refuse'),
			(SELECT COUNT(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'left_behind')`
	t.Run("a test that never cleans up", func(t *testing.T) {
		_, err := DB(t).Exec(`
			CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
			CREATE TRIGGER refuse_users BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION refuse();
			CREATE TABLE left_behind (id int)`)
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("the next test", func(t *testing.T) {
		database := DB(t)
		var triggers, functions, tables int
		if err := database.QueryRow(extras).Scan(&triggers, &functions, &tables); err != nil {
			t.Fatal(err)
		}
		if triggers+functions+tables != 0 {
			t.Errorf("left from the last test: %d triggers, %d functions, %d tables", triggers, functions, tables)
		}
		if _, err := database.Exec(`INSERT INTO users (id, email, name, password) VALUES ($1, 'next@example.com', 'Next', 'hash')`, ID("next")); err != nil {
			t.Errorf("the next test cannot insert a user: %v", err)
		}
		// What the migrations made is still there
		if _, err := database.Exec(`SELECT gen_random_uuid()`); err != nil {
			t.Error(err)
		}
	})
}

// A goroutine that outlives its test keeps a connection that Close does not
// end. It must not be able to write into the database once the next test has it.
func TestDB_EndsTheSessionsOfTheLastTest(t *testing.T) {
	ctx := context.Background()
	var late *sql.Conn
	t.Run("a test that leaks a connection", func(t *testing.T) {
		var err error
		if late, err = DB(t).Conn(ctx); err != nil {
			t.Fatal(err)
		}
		if err := late.PingContext(ctx); err != nil {
			t.Fatal(err)
		}
	})
	if late == nil {
		t.Skip("no database: the first part was skipped")
	}
	defer late.Close()
	t.Run("the next test", func(t *testing.T) {
		database := DB(t)
		_, err := late.ExecContext(ctx, `INSERT INTO users (id, email, name, password) VALUES ($1, 'late@example.com', 'Late', 'hash')`, ID("late"))
		if err == nil {
			t.Error("the leaked connection of the last test still writes")
		}
		var users int
		if err := database.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
			t.Fatal(err)
		}
		if users != 0 {
			t.Errorf("the next test sees %d rows of the last one", users)
		}
	})
}

// Another process looks at a database this one holds just as this one resets
// it, which ends the other's session: the other moves on to the next one.
func TestTryClaim_ASessionEndedByAResetMeansTaken(t *testing.T) {
	ctx := context.Background()
	held := DB(t)
	var name string
	if err := held.QueryRow(`SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	_, dsn := testServer(t)
	other, err := openDatabase(dsn, name, 5*time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	probe, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	var pid int
	if err := probe.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// What the holder's reset does to it (and only to it here: the claim's
	// own session must stay)
	if _, err := held.Exec(`SELECT pg_terminate_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}

	mine, err := tryClaim(ctx, probe)
	if err != nil || mine {
		t.Errorf("tryClaim on an ended session = %v, %v; want false, nil", mine, err)
	}
}

// A claimed database whose session died (a restarted server) must not take
// every later test down with it: the next test gets a working database.
func TestDB_GivesUpADatabaseWhoseClaimDied(t *testing.T) {
	t.Run("a test whose claim dies", func(t *testing.T) {
		database := DB(t)
		// Every other session in it, the claim's own included
		if _, err := database.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`); err != nil {
			t.Fatal(err)
		}
	})
	for _, name := range []string{"the next test", "the one after"} {
		t.Run(name, func(t *testing.T) {
			probe := &stopped{TB: t}
			var database *sql.DB
			func() {
				defer func() { recover() }()
				database = DB(probe)
			}()
			if probe.how == "" && database != nil {
				return // got a working one at once
			}
			// The dead one may fail one test, not every test after it
			if name == "the one after" {
				t.Errorf("still no database: %q", probe.how)
			}
		})
	}
	t.Run("and after that", func(t *testing.T) {
		if err := DB(t).Ping(); err != nil {
			t.Error(err)
		}
	})
}

// A reset that fails on a session that is still alive (a statement timeout,
// say) must release the claim too, or the database stays locked for the rest
// of the run.
func TestClaim_AFailedResetReleasesTheDatabase(t *testing.T) {
	admin, dsn := testServer(t)
	// The reset fails with the name of the database it ran in: which one that
	// is depends on the other test runs on this server
	_, err := claim(admin, dsn, "nimbus_test_resetfail", "template0", `DO $$ BEGIN RAISE EXCEPTION '%', current_database(); END $$`)
	if err == nil {
		t.Fatal("a reset that fails was accepted")
	}
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Code != "P0001" { // P0001: RAISE EXCEPTION
		unusable(t, "Failed to get a test database", err)
	}

	name := pqErr.Message
	database, err := openDatabase(dsn, name, 5*time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	// The server takes a moment to end a closed session, and another run may
	// be at this same point
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var free bool
		if err := database.QueryRow(`SELECT pg_try_advisory_lock($1)`, claimLock).Scan(&free); err != nil {
			t.Fatal(err)
		}
		if free {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is still locked after the failed reset", name)
		}
	}
}

func TestEmptyDB_HasNoTablesAlsoWhenUsedAgain(t *testing.T) {
	tables := func(t *testing.T, database *sql.DB) int {
		t.Helper()
		var n int
		if err := database.QueryRow(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog', 'information_schema')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	t.Run("a test that makes tables", func(t *testing.T) {
		database := EmptyDB(t)
		if n := tables(t, database); n != 0 {
			t.Errorf("an empty database has %d tables", n)
		}
		if _, err := database.Exec(`CREATE TABLE left_behind (id int); CREATE SCHEMA extra; CREATE TABLE extra.more (id int)`); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("the next test", func(t *testing.T) {
		if n := tables(t, EmptyDB(t)); n != 0 {
			t.Errorf("the next test finds %d tables of the last one", n)
		}
	})
}

func TestID(t *testing.T) {
	if ID("user-1") != ID("user-1") || ID("user-1") == ID("user-2") {
		t.Error("ID must be fixed per name and differ between names")
	}
	if _, err := uuid.Parse(ID("user-1")); err != nil {
		t.Errorf("ID is not a uuid: %v", err)
	}
}

// withoutSettings takes away everything that says where the server is: the
// .env files, and the settings CI and many shells export. All of it is back
// when the test ends.
func withoutSettings(t *testing.T) {
	t.Helper()
	files := envFiles
	t.Cleanup(func() { envFiles = files })
	envFiles = nil
	for _, key := range []string{"NIMBUS_TEST_POSTGRES_DSN", "DB_URL", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_NAME"} {
		t.Setenv(key, "")
	}
}

func TestServerDSN(t *testing.T) {
	withoutSettings(t)
	if got := serverDSN(); got != "" {
		t.Errorf("without settings: %q", got)
	}

	// The app's .env file counts, and the environment wins over it
	dotenv := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(dotenv, []byte("DB_HOST=file.lan\nDB_USER=fromfile\nDB_PORT=6543\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFiles = []string{filepath.Join(t.TempDir(), "missing.env"), dotenv}
	if got, want := serverDSN(), "postgres://fromfile:@file.lan:6543/nimbus?sslmode=disable"; got != want {
		t.Errorf("from the .env file: got %q, want %q", got, want)
	}

	envFiles = nil
	// Some of it set: the rest gets the app's defaults
	t.Setenv("DB_PASSWORD", "secret")
	if got, want := serverDSN(), "postgres://nimbus:secret@db:5432/nimbus?sslmode=disable"; got != want {
		t.Errorf("with the app's defaults: got %q, want %q", got, want)
	}

	t.Setenv("DB_HOST", "db.lan")
	t.Setenv("DB_USER", "nimbus")
	t.Setenv("DB_PASSWORD", "p@ss/word")
	t.Setenv("DB_NAME", "nimbus_dev")
	if got, want := serverDSN(), "postgres://nimbus:p%40ss%2Fword@db.lan:5432/nimbus_dev?sslmode=disable"; got != want {
		t.Errorf("from the app's settings: got %q, want %q", got, want)
	}

	t.Setenv("DB_URL", "postgres://app@db.lan/nimbus")
	if got := serverDSN(); got != "postgres://app@db.lan/nimbus" {
		t.Errorf("DB_URL wins over the separate settings, as in the app: %q", got)
	}

	t.Setenv("NIMBUS_TEST_POSTGRES_DSN", "postgres://x@127.0.0.1:55432/postgres")
	if got := serverDSN(); got != "postgres://x@127.0.0.1:55432/postgres" {
		t.Errorf("the test DSN wins: %q", got)
	}
}

// stopped records how a test without a server ends
type stopped struct {
	testing.TB
	how string
}

func (s *stopped) Helper()                           {}
func (s *stopped) Fatal(args ...any)                 { s.how = "fatal"; panic(s) }
func (s *stopped) Fatalf(format string, args ...any) { s.how = "fatal"; panic(s) }
func (s *stopped) Skip(args ...any)                  { s.how = "skip"; panic(s) }
func (s *stopped) Skipf(format string, args ...any)  { s.how = "skip"; panic(s) }

// Without a server a test is skipped on a developer's machine. In CI that
// would hide every database test at once, so there it fails.
func TestNoServerSkipsLocallyAndFailsInCI(t *testing.T) {
	withoutSettings(t)
	// And without the connection an earlier test of this run opened
	admin, serverErr := server.admin, server.err
	defer func() { server.admin, server.err = admin, serverErr }()
	server.admin, server.err = nil, nil

	for ci, want := range map[string]string{"": "skip", "true": "fatal"} {
		t.Setenv("CI", ci)
		probe := &stopped{TB: t}
		func() {
			defer func() { recover() }()
			DB(probe)
		}()
		if probe.how != want {
			t.Errorf("CI=%q: got %q, want %q", ci, probe.how, want)
		}

		// The same for a server that is named but does not answer, decided once
		t.Setenv("NIMBUS_TEST_POSTGRES_DSN", "postgres://nobody@127.0.0.1:1/postgres?sslmode=disable")
		server.admin, server.err = nil, errors.New("connection refused")
		probe = &stopped{TB: t}
		func() {
			defer func() { recover() }()
			DB(probe)
		}()
		if probe.how != want {
			t.Errorf("CI=%q, server down: got %q, want %q", ci, probe.how, want)
		}
		t.Setenv("NIMBUS_TEST_POSTGRES_DSN", "")
		server.admin, server.err = nil, nil
	}
}

// The test DSN may be key=value pairs as well as a URL, and only the database
// name changes: the rest of it, TLS settings and odd passwords included, stays.
func TestDatabaseConfigKeepsTheRestOfTheDSN(t *testing.T) {
	for form, dsn := range map[string]string{
		"URL":       "postgres://app:two%20words@db.lan:6543/nimbus?sslmode=verify-full&sslrootcert=/etc/ca.pem",
		"key=value": `host=db.lan port=6543 user=app password='two words' dbname=nimbus sslmode=verify-full sslrootcert=/etc/ca.pem`,
	} {
		cfg, err := databaseConfig(dsn, "nimbus_test_x_0")
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if cfg.Database != "nimbus_test_x_0" || cfg.Host != "db.lan" || cfg.Port != 6543 || cfg.User != "app" ||
			cfg.Password != "two words" || cfg.SSLMode != "verify-full" || cfg.SSLRootCert != "/etc/ca.pem" {
			t.Errorf("%s: got %+v", form, cfg)
		}
		same, err := databaseConfig(dsn, "")
		if err != nil || same.Database != "nimbus" {
			t.Errorf("%s: without a name the database is %q (%v), want nimbus", form, same.Database, err)
		}
	}
	if _, err := databaseConfig("postgres://%zz", "x"); err == nil {
		t.Error("an invalid DSN was accepted")
	}
}

// On the server itself: another database of the same server
func TestOpenDatabaseOnAnotherDatabase(t *testing.T) {
	_, dsn := testServer(t)
	database, err := openDatabase(dsn, "template1", 5*time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var name string
	if err := database.QueryRow(`SELECT current_database()`).Scan(&name); err != nil || name != "template1" {
		t.Errorf("connected to %q (%v), want template1", name, err)
	}
}

// A role that may not create databases runs the app fine: its tests skip on
// a developer's machine, and CI says so.
func TestRoleWithoutCreateDBSkipsLocallyAndFailsInCI(t *testing.T) {
	denied := &pq.Error{Code: "42501", Message: "permission denied to create database"}
	for ci, want := range map[string]string{"": "skip", "true": "fatal"} {
		t.Setenv("CI", ci)
		probe := &stopped{TB: t}
		func() {
			defer func() { recover() }()
			unusable(probe, "Failed to prepare the test template database", denied)
		}()
		if probe.how != want {
			t.Errorf("CI=%q: got %q, want %q", ci, probe.how, want)
		}
	}
	// Any other error is a failure everywhere
	t.Setenv("CI", "")
	probe := &stopped{TB: t}
	func() {
		defer func() { recover() }()
		unusable(probe, "Failed to get a test database", errors.New("disk full"))
	}()
	if probe.how != "fatal" {
		t.Errorf("another error: got %q, want fatal", probe.how)
	}
}
