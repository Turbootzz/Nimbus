// An external test package: testutil imports db
package db_test

import (
	"testing"

	"github.com/nimbus/backend/internal/db"
	"github.com/nimbus/backend/internal/testutil"
)

func TestIsPostgreSQL_PostgreSQL(t *testing.T) {
	if !db.IsPostgreSQL(testutil.DB(t)) {
		t.Error("IsPostgreSQL(postgres) expected true, got false")
	}
}
