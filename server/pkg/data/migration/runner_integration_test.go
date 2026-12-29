//go:build integration

package migration

import (
	"bytes"
	"context"
	"database/sql"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/schema"
	entsql "entgo.io/ent/dialect/sql"
	entschema "entgo.io/ent/dialect/sql/schema"
	"github.com/stretchr/testify/require"

	auditfiles "github.com/langgenius/dify-enterprise/migrations/audit"
	auditbaseline "github.com/langgenius/dify-enterprise/migrations/audit/baseline"
	enterprisefiles "github.com/langgenius/dify-enterprise/migrations/enterprise"
	audittables "github.com/langgenius/dify-enterprise/pkg/data/audit/ent/migrate"
	enterprisetables "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/migrate"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func auditOwner(t *testing.T, engine string, extra map[string]string) Owner {
	t.Helper()
	f, err := auditfiles.Files(engine)
	require.NoError(t, err)
	m := fstest.MapFS{}
	require.NoError(t, fs.WalkDir(f, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(f, path)
		m[path] = &fstest.MapFile{Data: b}
		return err
	}))
	for name, body := range extra {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return Owner{Name: "audit", Files: m, BaselineTables: auditbaseline.Tables}
}

func runner(t *testing.T, ds testdb.IntegrationDataSource, owner Owner) *Runner {
	t.Helper()
	r, err := OpenOwner(string(ds.Engine), ds.DSN, owner)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	return r
}

func mustExec(t *testing.T, r *Runner, query string, args ...any) {
	t.Helper()
	_, err := r.db.ExecContext(t.Context(), r.bind(query), args...)
	require.NoError(t, err)
}

func TestAtlasFreshAndReadOnly(t *testing.T) {
	for _, owner := range []string{"enterprise", "audit"} {
		t.Run(owner, func(t *testing.T) {
			ds := testdb.NewIntegrationDataSource(t)
			open := Open
			tables := enterprisetables.Tables
			if owner == "audit" {
				open = OpenAudit
				tables = audittables.Tables
			}
			r, err := open(string(ds.Engine), ds.DSN)
			require.NoError(t, err)
			defer r.Close()
			for range 2 {
				s, err := r.Status(t.Context())
				require.NoError(t, err)
				require.Equal(t, "empty", s.State)
				require.ErrorContains(t, r.Check(t.Context()), owner+" migrate up")
				var count int
				query := "SELECT count(*) FROM information_schema.tables WHERE table_schema=DATABASE()"
				if r.dialect == "postgres" {
					query = "SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema()"
				}
				require.NoError(t, r.db.QueryRowContext(t.Context(), query).Scan(&count))
				require.Zero(t, count)
			}
			require.NoError(t, r.Up(t.Context()))
			require.NoError(t, r.Diff(t.Context(), tables))
			require.NoError(t, r.Check(t.Context()))
			before, err := r.store(r.db).ReadRevisions(t.Context())
			require.NoError(t, err)
			require.NoError(t, r.Up(t.Context()))
			require.NoError(t, r.Check(t.Context()))
			after, err := r.store(r.db).ReadRevisions(t.Context())
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}

func TestAtlasResumeSecondStatementAndNewTable(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	owner := auditOwner(t, string(ds.Engine), map[string]string{
		"20261101000001_resume.sql": "ALTER TABLE audit_logs ADD first_probe int;\nALTER TABLE external_probe ADD second_probe int;\nCREATE TABLE new_probe (id int PRIMARY KEY);",
		"20261101000002_empty.sql":  "-- This dialect has no changes.\n",
	})
	r := runner(t, ds, owner)
	require.Error(t, r.Up(t.Context()))
	s, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Contains(t, s.Partial, "20261101000001")
	require.Error(t, r.Check(t.Context()))
	rev, err := r.store(r.db).ReadRevision(t.Context(), "20261101000001")
	require.NoError(t, err)
	if r.dialect == "postgres" {
		require.Equal(t, 0, rev.Applied)
	} else {
		require.Equal(t, 1, rev.Applied)
	}
	require.NotEmpty(t, rev.Error)
	require.NotEmpty(t, rev.ErrorStmt)
	mustExec(t, r, "CREATE TABLE external_probe (id int PRIMARY KEY)")
	require.NoError(t, r.Up(t.Context()), "new tables must not be rejected before their migration runs")
	require.NoError(t, r.Check(t.Context()))
	rev, err = r.store(r.db).ReadRevision(t.Context(), "20261101000001")
	require.NoError(t, err)
	require.Equal(t, 3, rev.Applied)
	require.Equal(t, 3, rev.Total)
	require.Empty(t, rev.Error)
	require.Empty(t, rev.ErrorStmt)
	var count int
	require.NoError(t, r.db.QueryRowContext(t.Context(), "SELECT count(*) FROM new_probe").Scan(&count))
	require.Zero(t, count)
	empty, err := r.store(r.db).ReadRevision(t.Context(), "20261101000002")
	require.NoError(t, err)
	require.Zero(t, empty.Total)
	require.Zero(t, empty.Applied)
	changed := auditOwner(t, string(ds.Engine), nil)
	for name, f := range owner.Files.(fstest.MapFS) {
		changed.Files.(fstest.MapFS)[name] = &fstest.MapFile{Data: slices.Clone(f.Data)}
	}
	changed.Files.(fstest.MapFS)["20261101000001_resume.sql"].Data = append(changed.Files.(fstest.MapFS)["20261101000001_resume.sql"].Data, []byte("\n-- changed")...)
	bad := runner(t, ds, changed)
	require.ErrorContains(t, bad.Check(t.Context()), "hash_mismatch")
	require.ErrorContains(t, bad.Up(t.Context()), "SHA-256 mismatch")
	delete(changed.Files.(fstest.MapFS), "20261101000001_resume.sql")
	unknown := runner(t, ds, changed)
	require.ErrorContains(t, unknown.Check(t.Context()), "unknown=")
	require.ErrorContains(t, unknown.Up(t.Context()), "unknown to this binary")
}

// Operators read what migrate up did from its stdout: the baseline counts as applied, a later run lists
// only the files it executed, and a run with nothing to do names the latest version.
func TestAtlasUpReportsAppliedVersions(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	up := func(extra map[string]string) string {
		t.Helper()
		var out bytes.Buffer
		require.NoError(t, RunCLI([]string{"up"}, &out, func(string) (*Runner, func(), error) {
			r, err := OpenOwner(string(ds.Engine), ds.DSN, auditOwner(t, string(ds.Engine), extra))
			return r, nil, err
		}))
		return out.String()
	}
	baseline := "20261030151143"
	extra := map[string]string{
		"20261101000001_first.sql":  "CREATE TABLE report_first (n int);",
		"20261101000002_second.sql": "CREATE TABLE report_second (n int);",
	}
	require.Equal(t, "audit: applied "+baseline+", 20261101000001, 20261101000002\n", up(extra))
	require.Equal(t, "audit: up to date (20261101000002)\n", up(extra))
	extra["20261101000003_third.sql"] = "CREATE TABLE report_third (n int);"
	require.Equal(t, "audit: applied 20261101000003\n", up(extra))
}

// MySQL and TiDB finish a statement after the client goes away. A cancelled
// runner must keep its lease until that statement's progress is recorded, so
// a waiting runner never executes it a second time.
func TestAtlasCancelKeepsLeaseUntilStatementRecorded(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	if ds.Engine == "postgres" {
		t.Skip("PostgreSQL rolls back the whole file")
	}
	ttl := leaseTTL
	leaseTTL = 2 * time.Second
	t.Cleanup(func() { leaseTTL = ttl })
	setup := map[string]string{"20261101000001_counter.sql": "CREATE TABLE counter (n int);\nINSERT INTO counter VALUES (0);"}
	require.NoError(t, runner(t, ds, auditOwner(t, string(ds.Engine), setup)).Up(t.Context()))
	setup["20261101000002_bump.sql"] = "UPDATE counter SET n = n + 1 WHERE SLEEP(6) = 0;"
	a, b := runner(t, ds, auditOwner(t, string(ds.Engine), setup)), runner(t, ds, auditOwner(t, string(ds.Engine), setup))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	errA := make(chan error, 1)
	go func() { errA <- a.Up(ctx) }()
	time.Sleep(1500 * time.Millisecond) // A is cancelled; its statement runs on past the old TTL.
	require.NoError(t, b.Up(t.Context()))
	require.ErrorIs(t, <-errA, context.DeadlineExceeded)
	var n int
	require.NoError(t, b.db.QueryRowContext(t.Context(), "SELECT n FROM counter").Scan(&n))
	require.Equal(t, 1, n, "the running statement must be recorded, not replayed")
	require.NoError(t, b.Check(t.Context()))
}

// A cancelled takeover must keep its lease until its running ALTER ends, or a
// second runner issues the same ALTER against the legacy schema.
func TestAtlasCancelKeepsLeaseUntilBaselineFinishes(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	if ds.Engine == "postgres" {
		t.Skip("PostgreSQL rolls back the whole takeover")
	}
	a, b := runner(t, ds, auditOwner(t, string(ds.Engine), nil)), runner(t, ds, auditOwner(t, string(ds.Engine), nil))
	m, err := entschema.NewMigrate(entsql.OpenDB(a.dialect, a.db))
	require.NoError(t, err)
	require.NoError(t, m.Create(t.Context(), auditbaseline.Tables...))
	mustExec(t, a, "ALTER TABLE audit_logs DROP COLUMN ip_address")
	// An open read holds the table's metadata lock, so the takeover's ALTER
	// waits on the server after A's caller has given up.
	db, err := sql.Open("mysql", ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	reader, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	_, err = reader.ExecContext(t.Context(), "SELECT * FROM audit_logs")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	errA := make(chan error, 1)
	go func() { errA <- a.Up(ctx) }()
	errB := make(chan error, 1)
	time.AfterFunc(1500*time.Millisecond, func() { errB <- b.Up(t.Context()) })
	time.Sleep(3 * time.Second)
	require.NoError(t, reader.Commit())
	require.ErrorIs(t, <-errA, context.DeadlineExceeded)
	require.NoError(t, <-errB)
	require.NoError(t, b.Check(t.Context()))
}

func TestAtlasRejectsOutOfOrder(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	r := runner(t, ds, auditOwner(t, string(ds.Engine), map[string]string{"20261101000002_two.sql": "CREATE TABLE ordered_two (id int);"}))
	require.NoError(t, r.Up(t.Context()))
	r = runner(t, ds, auditOwner(t, string(ds.Engine), map[string]string{
		"20261101000001_one.sql": "CREATE TABLE ordered_one (id int);",
		"20261101000002_two.sql": "CREATE TABLE ordered_two (id int);",
	}))
	require.ErrorContains(t, r.Up(t.Context()), "out-of-order")
	s, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, []int64{20261101000001}, s.Pending)
}

func TestAtlasLegacyBaseline(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	r := runner(t, ds, auditOwner(t, string(ds.Engine), nil))
	m, err := entschema.NewMigrate(entsql.OpenDB(r.dialect, r.db))
	require.NoError(t, err)
	require.NoError(t, m.Create(t.Context(), auditbaseline.Tables...))
	mustExec(t, r, "ALTER TABLE audit_logs ADD legacy_note varchar(80)")
	mustExec(t, r, "CREATE TABLE other_owner (id int PRIMARY KEY)")
	mustExec(t, r, "INSERT INTO other_owner VALUES(37)")
	s, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, "legacy", s.State)
	require.NoError(t, r.Up(t.Context()))
	require.NoError(t, r.Diff(t.Context(), audittables.Tables))
	var id int
	require.NoError(t, r.db.QueryRowContext(t.Context(), "SELECT id FROM other_owner").Scan(&id))
	require.Equal(t, 37, id)
}

// Baseline plus later files must build the same schema as replaying every SQL file.
func TestAtlasMatchesSQLReplay(t *testing.T) {
	for _, owner := range []string{"enterprise", "audit"} {
		t.Run(owner, func(t *testing.T) {
			open := Open
			tables := enterprisetables.Tables
			if owner == "audit" {
				open = OpenAudit
				tables = audittables.Tables
			}
			ds, replayDS := testdb.NewIntegrationDataSource(t), testdb.NewIntegrationDataSource(t)
			r, err := open(string(ds.Engine), ds.DSN)
			require.NoError(t, err)
			defer r.Close()
			require.NoError(t, r.Up(t.Context()))
			require.NoError(t, r.Check(t.Context()))
			replay, err := open(string(replayDS.Engine), replayDS.DSN)
			require.NoError(t, err)
			defer replay.Close()
			drv, err := replay.driver(replay.db)
			require.NoError(t, err)
			for _, f := range replay.files {
				stmts, err := migrate.FileStmts(drv, f)
				require.NoError(t, err)
				for _, stmt := range stmts {
					mustExec(t, replay, stmt)
				}
			}
			require.NoError(t, replay.Diff(t.Context(), tables))
			inspect := func(r *Runner) *schema.Schema {
				d, err := r.driver(r.db)
				require.NoError(t, err)
				s, err := d.InspectSchema(t.Context(), "", nil)
				require.NoError(t, err)
				// SQL history may contain tables no longer declared in Ent.
				s.Tables = slices.DeleteFunc(s.Tables, func(table *schema.Table) bool {
					return table.Name == r.table() || table.Name == r.lockTable()
				})
				return s
			}
			a, b := inspect(r), inspect(replay)
			a.Name = b.Name
			changes, err := drv.SchemaDiff(a, b)
			require.NoError(t, err)
			require.Empty(t, changes)
		})
	}
}

func TestAtlasFiveProcesses(t *testing.T) {
	if dsn := os.Getenv("ATLAS_CHILD_DSN"); dsn != "" {
		engine := os.Getenv("ENTERPRISE_TEST_DB_ENGINE")
		r, err := OpenOwner(engine, dsn, auditOwner(t, engine, map[string]string{"20261101000001_once.sql": "CREATE TABLE execute_once(id int PRIMARY KEY); INSERT INTO execute_once VALUES(41);"}))
		require.NoError(t, err)
		defer r.Close()
		require.NoError(t, r.Up(t.Context()))
		return
	}
	ds := testdb.NewIntegrationDataSource(t)
	var children []*exec.Cmd
	var outputs []*bytes.Buffer
	for range 5 {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAtlasFiveProcesses$", "-test.v")
		cmd.Env = append(os.Environ(), "ATLAS_CHILD_DSN="+ds.DSN)
		b := &bytes.Buffer{}
		cmd.Stdout = b
		cmd.Stderr = b
		require.NoError(t, cmd.Start())
		children = append(children, cmd)
		outputs = append(outputs, b)
	}
	for i, cmd := range children {
		require.NoError(t, cmd.Wait(), "%s", outputs[i].String())
	}
	r := runner(t, ds, auditOwner(t, string(ds.Engine), map[string]string{"20261101000001_once.sql": "CREATE TABLE execute_once(id int PRIMARY KEY); INSERT INTO execute_once VALUES(41);"}))
	require.NoError(t, r.Check(t.Context()))
	require.NoError(t, r.Diff(t.Context(), audittables.Tables))
	var id int
	require.NoError(t, r.db.QueryRowContext(t.Context(), "SELECT id FROM execute_once").Scan(&id))
	require.Equal(t, 41, id)
}

func TestAtlasRejectsInvalidPartialProgress(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	r := runner(t, ds, auditOwner(t, string(ds.Engine), map[string]string{"20261101000001_invalid.sql": "CREATE TABLE never_executed(id int);"}))
	l, ctx, err := r.acquire(t.Context())
	require.NoError(t, err)
	require.NoError(t, r.initRevisions(ctx))
	require.NoError(t, r.baseline(ctx))
	require.NoError(t, r.store(r.db).WriteRevision(ctx, &migrate.Revision{Version: "20261101000001", Applied: 2, Total: 3, PartialHashes: []string{"h1:x", "h1:y"}}))
	require.NoError(t, l.release())
	require.ErrorContains(t, r.Up(t.Context()), "invalid partial progress")
}

// Both embed sets intentionally map mysql and tidb to the very same history.
func TestAtlasDialectVersionSets(t *testing.T) {
	for _, get := range []func(string) (fs.FS, error){enterprisefiles.Files, auditfiles.Files} {
		var names []string
		for _, engine := range []string{"postgres", "mysql", "tidb"} {
			f, err := get(engine)
			require.NoError(t, err)
			entries, err := fs.ReadDir(f, ".")
			require.NoError(t, err)
			var current []string
			for _, e := range entries {
				current = append(current, e.Name())
			}
			if names == nil {
				names = current
			} else {
				require.Equal(t, names, current)
			}
		}
	}
}
