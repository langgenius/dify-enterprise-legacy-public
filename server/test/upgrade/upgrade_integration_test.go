//go:build integration

package upgrade_test

import (
	"database/sql"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/mysql"
	"ariga.io/atlas/sql/postgres"
	"ariga.io/atlas/sql/schema"
	"github.com/stretchr/testify/require"

	auditschema "github.com/langgenius/dify-enterprise/pkg/data/audit/ent/migrate"
	entschema "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/migrate"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func openDB(t *testing.T, ds testdb.IntegrationDataSource) *sql.DB {
	t.Helper()
	driver := string(ds.Engine)
	if driver == "tidb" {
		driver = "mysql"
	}
	db, err := sql.Open(driver, ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestHistoricalAuditUpgrade(t *testing.T) {
	legacy := os.Getenv("ENTERPRISE_UPGRADE_LEGACY_BINARY")
	require.NotEmpty(t, legacy, "use make test-upgrade; historical binary is mandatory")
	t.Logf("source=%s", os.Getenv("ENTERPRISE_UPGRADE_SOURCE"))
	ds := testdb.NewIntegrationDataSource(t)
	cmd := exec.CommandContext(t.Context(), legacy)
	cmd.Env = append(os.Environ(), "ENTERPRISE_UPGRADE_DSN="+ds.DSN, "ENTERPRISE_UPGRADE_OWNER=audit")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	r, err := migration.OpenAudit(string(ds.Engine), ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	s, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, "legacy", s.State)
	require.Error(t, r.Check(t.Context()))
	require.NoError(t, r.Up(t.Context()))
	require.NoError(t, r.Up(t.Context()))
	require.NoError(t, r.Check(t.Context()))
	require.NoError(t, r.Diff(t.Context(), auditschema.Tables))
	var name string
	var operated, created time.Time
	require.NoError(t, openDB(t, ds).QueryRowContext(t.Context(), "SELECT operator_name,operated_at,created_at FROM audit_logs WHERE id='50000000-0000-0000-0000-000000000001'").Scan(&name, &operated, &created))
	require.Equal(t, "legacy-audit-operator", name)
	require.Equal(t, "2024-01-02 03:04:05", operated.UTC().Format(time.DateTime))
	require.Equal(t, "2024-02-03 04:05:06", created.UTC().Format(time.DateTime))
}

func TestHistoricalEnterpriseUpgrade(t *testing.T) {
	legacy := os.Getenv("ENTERPRISE_UPGRADE_LEGACY_BINARY")
	require.NotEmpty(t, legacy, "use make test-upgrade; historical binary is mandatory")
	t.Logf("source=%s", os.Getenv("ENTERPRISE_UPGRADE_SOURCE"))
	ds := testdb.NewIntegrationDataSource(t)
	cmd := exec.CommandContext(t.Context(), legacy)
	cmd.Env = append(os.Environ(), "ENTERPRISE_UPGRADE_DSN="+ds.DSN, "ENTERPRISE_UPGRADE_OWNER=enterprise")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	db := openDB(t, ds)
	for _, statement := range []string{
		"ALTER TABLE member_groups ADD legacy_note varchar(80) NULL",
		"CREATE INDEX legacy_group_note ON member_groups (legacy_note)",
		"UPDATE member_groups SET legacy_note='keep-this-column'",
		"CREATE TABLE rbac_upgrade_sentinel (id int PRIMARY KEY, note varchar(80))",
		"INSERT INTO rbac_upgrade_sentinel VALUES (7, 'other-owner-preserved')",
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err)
	}
	r, err := migration.Open(string(ds.Engine), ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	s, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, "legacy", s.State)
	require.Error(t, r.Check(t.Context()))
	// Two independent migrators must serialize baselining as well as SQL execution.
	second, err := migration.Open(string(ds.Engine), ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, second.Close()) })
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for _, runner := range []*migration.Runner{r, second} {
		wg.Go(func() { errors <- runner.Up(t.Context()) })
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil && string(ds.Engine) != "postgres" {
			var table, ddl string
			if inspectErr := db.QueryRowContext(t.Context(), "SHOW CREATE TABLE app_deploy_runner_logs").Scan(&table, &ddl); inspectErr == nil {
				t.Log(ddl)
			}
		}
		require.NoError(t, err)
	}
	require.NoError(t, r.Up(t.Context()), "retry must be a no-op")
	require.NoError(t, r.Check(t.Context()))
	require.NoError(t, r.Diff(t.Context(), entschema.Tables))

	// The legacy collector omits created_at from inserts.
	const logID = "11111111-1111-4111-8111-111111111111"
	_, err = db.ExecContext(t.Context(), `INSERT INTO app_deploy_runner_logs (id, app_id, timestamp, workflow_error)
		VALUES ('`+logID+`', '`+logID+`', '2024-01-02 03:04:05', '')`)
	require.NoError(t, err)
	var ingestedAt time.Time
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT created_at FROM app_deploy_runner_logs WHERE id='`+logID+`'`).Scan(&ingestedAt))
	require.WithinDuration(t, time.Now(), ingestedAt, time.Minute)

	var license, group, note, value, account, other string
	var order int
	var created, updated time.Time
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT license FROM licenses WHERE id=71").Scan(&license))
	require.Equal(t, "legacy-license-preserved", license)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT name, sort_order, legacy_note, created_at, updated_at FROM member_groups WHERE id='10000000-0000-0000-0000-000000000001'").Scan(&group, &order, &note, &created, &updated))
	require.Equal(t, "upgrade-group", group)
	require.Equal(t, 37, order)
	require.Equal(t, "keep-this-column", note)
	require.Equal(t, "2024-01-02 03:04:05", created.UTC().Format(time.DateTime))
	require.Equal(t, "2024-02-03 04:05:06", updated.UTC().Format(time.DateTime))
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT value FROM sys_settings WHERE id='40000000-0000-0000-0000-000000000001'").Scan(&value))
	require.Equal(t, "legacy-value-preserved", value)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT account_id FROM member_group_joins WHERE member_group_id='10000000-0000-0000-0000-000000000001'").Scan(&account))
	require.Equal(t, "30000000-0000-0000-0000-000000000001", account)
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT note FROM rbac_upgrade_sentinel WHERE id=7").Scan(&other))
	require.Equal(t, "other-owner-preserved", other)

	fresh := testdb.NewIntegrationDataSource(t)
	freshRunner, err := migration.Open(string(fresh.Engine), fresh.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, freshRunner.Close()) })
	require.NoError(t, freshRunner.Up(t.Context()))
	require.NoError(t, freshRunner.Diff(t.Context(), entschema.Tables))
	inspect := func(db *sql.DB) (migrate.Driver, *schema.Schema) {
		var driver migrate.Driver
		var err error
		if string(ds.Engine) == "postgres" {
			driver, err = postgres.Open(db)
		} else {
			driver, err = mysql.Open(db)
		}
		require.NoError(t, err)
		var names []string
		for _, table := range entschema.Tables {
			names = append(names, table.Name)
		}
		s, err := driver.InspectSchema(t.Context(), "", &schema.InspectOptions{Tables: names})
		require.NoError(t, err)
		return driver, s
	}
	driver, upgraded := inspect(db)
	_, installed := inspect(openDB(t, fresh))
	upgraded.Name = installed.Name
	changes, err := driver.SchemaDiff(upgraded, installed)
	require.NoError(t, err)
	for _, change := range changes {
		modify, ok := change.(*schema.ModifyTable)
		require.True(t, ok, "unexpected schema difference: %#v", change)
		for _, change := range modify.Changes {
			switch change := change.(type) {
			case *schema.DropColumn:
				require.Equal(t, "legacy_note", change.C.Name)
			case *schema.DropIndex:
				require.Equal(t, "legacy_group_note", change.I.Name)
			default:
				t.Fatalf("upgraded/fresh schema differs: %#v", change)
			}
		}
	}
}
