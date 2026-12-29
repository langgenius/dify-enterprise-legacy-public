package testdb

import (
	"database/sql"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/stretchr/testify/require"
)

// OpenWithDifyContactTable sets up the Contact identity table that Dify's
// Alembic migrations normally create. The caller's Ent client uses the same DSN.
func OpenWithDifyContactTable(t testing.TB, ds common.DataSource) *sql.DB {
	t.Helper()
	db, err := OpenSQL(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	ddl := `CREATE TABLE human_input_contact_identities (
		id CHAR(36) NOT NULL PRIMARY KEY,
		subject_type VARCHAR(20) NOT NULL,
		account_id CHAR(36) UNIQUE,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		CHECK ((subject_type = 'account' AND account_id IS NOT NULL) OR
			(subject_type = 'external' AND account_id IS NULL))
	)`
	if ds.GetDriver() == common.EnginePostgres {
		ddl = `CREATE TABLE human_input_contact_identities (
			id UUID NOT NULL PRIMARY KEY,
			subject_type VARCHAR(20) NOT NULL,
			account_id UUID UNIQUE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			CHECK ((subject_type = 'account' AND account_id IS NOT NULL) OR
				(subject_type = 'external' AND account_id IS NULL))
		)`
	}

	_, err = db.ExecContext(t.Context(), ddl)
	require.NoError(t, err)
	return db
}
