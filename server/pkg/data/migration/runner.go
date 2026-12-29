// Package migration owns versioned migrations for Enterprise and audit tables.
package migration

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/mysql"
	"ariga.io/atlas/sql/postgres"
	atlas "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"

	auditfiles "github.com/langgenius/dify-enterprise/migrations/audit"
	auditbaseline "github.com/langgenius/dify-enterprise/migrations/audit/baseline"
	files "github.com/langgenius/dify-enterprise/migrations/enterprise"
	"github.com/langgenius/dify-enterprise/migrations/enterprise/baseline"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
)

// Owner binds one database owner's immutable SQL history and baseline snapshot.
type Owner struct {
	Name           string
	Files          fs.FS
	BaselineTables []*schema.Table
}

type Runner struct {
	db                      *sql.DB
	engine, dialect, schema string
	owner                   Owner
	dir                     *migrate.MemDir
	files                   []migrate.File
}

func Open(engine, dsn string) (*Runner, error) {
	return open(engine, dsn, "enterprise", files.Files, baseline.Tables)
}

func OpenAudit(engine, dsn string) (*Runner, error) {
	return open(engine, dsn, "audit", auditfiles.Files, auditbaseline.Tables)
}

// open resolves the engine before selecting the SQL directory. An omitted
// engine means PostgreSQL, as in common.ConfigFromDbInstance.
func open(engine, dsn, name string, files func(string) (fs.FS, error), tables []*schema.Table) (*Runner, error) {
	engine = cmp.Or(engine, string(common.EnginePostgres))
	f, err := files(engine)
	if err != nil {
		return nil, err
	}
	return OpenOwner(engine, dsn, Owner{name, f, tables})
}

func OpenOwner(engine, dsn string, owner Owner) (*Runner, error) {
	if owner.Name != "enterprise" && owner.Name != "audit" {
		return nil, errors.New("unsupported migration owner")
	}
	driver := engine
	if driver == "tidb" {
		driver = "mysql"
	}
	if driver != "postgres" && driver != "mysql" {
		return nil, fmt.Errorf("unsupported migration engine %q", engine)
	}
	dir := &migrate.MemDir{}
	if err := fs.WalkDir(owner.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".sql") {
			return err
		}
		b, err := fs.ReadFile(owner.Files, path)
		if err != nil {
			return err
		}
		return dir.WriteFile(path, b)
	}); err != nil {
		return nil, err
	}
	ff, err := dir.Files()
	if err != nil {
		return nil, err
	}
	if len(ff) == 0 {
		return nil, errors.New("migration baseline is missing")
	}
	seen := map[string]bool{}
	for _, f := range ff {
		if seen[f.Version()] {
			return nil, fmt.Errorf("duplicate migration version %s", f.Version())
		}
		seen[f.Version()] = true
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, errors.New("invalid migration database configuration")
	}
	db.SetMaxOpenConns(4) // The file connection, heartbeat and failure bookkeeping overlap.
	r := &Runner{db: db, engine: engine, dialect: driver, owner: owner, dir: dir, files: ff}
	if driver == "postgres" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&r.schema); err != nil {
			db.Close()
			return nil, err
		}
	}
	return r, nil
}

func (r *Runner) Close() error  { return r.db.Close() }
func (r *Runner) table() string { return r.owner.Name + "_schema_revisions" }

func (r *Runner) driver(q atlas.ExecQuerier) (migrate.Driver, error) {
	if r.dialect == "postgres" {
		return postgres.Open(q)
	}
	return mysql.Open(q)
}

func (r *Runner) Up(ctx context.Context) error {
	_, err := r.up(ctx)
	return err
}

// up returns the versions this run applied, the baseline included; a resumed
// partial file counts as applied.
func (r *Runner) up(ctx context.Context) (applied []string, err error) {
	l, ctx, err := r.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Surface why the lease context ended, such as a lost heartbeat.
		if cause := context.Cause(ctx); cause != nil && !errors.Is(err, cause) {
			err = errors.Join(err, cause)
		}
		err = errors.Join(err, l.release())
	}()
	if err := r.initRevisions(ctx); err != nil {
		return nil, err
	}
	s, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.checkHistory(s); err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, rev := range s.Revisions {
		done[rev.Version] = rev.Applied == rev.Total
	}
	if len(s.Revisions) == 0 {
		if err := r.baseline(ctx); err != nil {
			return nil, err
		}
		done[r.files[0].Version()] = true
		applied = append(applied, r.files[0].Version())
	}
	for _, f := range r.files {
		if done[f.Version()] {
			continue
		}
		if err := r.execute(ctx, f); err != nil {
			return nil, err
		}
		applied = append(applied, f.Version())
	}
	return applied, nil
}

// upResult is one line saying what up did, for operators reading the CLI or startup log.
func (r *Runner) upResult(applied []string) string {
	if len(applied) == 0 {
		return fmt.Sprintf("%s: up to date (%s)", r.owner.Name, r.files[len(r.files)-1].Version())
	}
	return fmt.Sprintf("%s: applied %s", r.owner.Name, strings.Join(applied, ", "))
}

// AutoMigrateEnabled reports whether startup migrations should run.
// A nil pointer means the setting was omitted, which defaults to true.
func AutoMigrateEnabled(v *bool) bool {
	return v == nil || *v
}

// Startup migrates when autoMigrate is set and otherwise only verifies that
// an operator already ran migrate up.
func Startup(open func(engine, dsn string) (*Runner, error), engine string, ds common.DataSource, autoMigrate bool) error {
	dsn, err := ds.GetSource()
	if err != nil {
		return err
	}
	r, err := open(engine, dsn)
	if err != nil {
		return err
	}
	defer r.Close()
	// The service installs its signal handler only after startup, so cancel
	// here on SIGTERM to let a running MySQL statement be recorded.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if autoMigrate {
		applied, err := r.up(ctx)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, r.upResult(applied), "owner", r.owner.Name, "applied", applied)
		return nil
	}
	return r.Check(ctx)
}

func (r *Runner) execute(ctx context.Context, f migrate.File) error {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var q atlas.ExecQuerier = conn
	var tx *sql.Tx
	if r.dialect == "postgres" {
		tx, err = conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		q = tx
	} else {
		q = finishStatement{conn}
	}
	drv, err := r.driver(q)
	if err != nil {
		return err
	}
	rrw := r.store(q)
	stmts, err := migrate.FileStmts(drv, f)
	if err != nil {
		return err
	}
	rev, err := rrw.ReadRevision(ctx, f.Version())
	if err != nil && !errors.Is(err, migrate.ErrRevisionNotExist) {
		return err
	}
	if err == nil && (rev.Applied > len(stmts) || rev.Applied < 0 || len(rev.PartialHashes) < rev.Applied) {
		return fmt.Errorf("invalid partial progress for %s: applied=%d statements=%d hashes=%d", f.Version(), rev.Applied, len(stmts), len(rev.PartialHashes))
	}
	ex, err := migrate.NewExecutor(drv, r.dir, rrw)
	if err != nil {
		return err
	}
	err = ex.Execute(ctx, f)
	if tx == nil {
		return err
	}
	if err == nil {
		return tx.Commit()
	}
	_ = tx.Rollback()
	// DDL and revision writes rolled back together. Preserve only diagnostic
	// failure state outside the transaction; retry starts at statement zero.
	failure := &migrate.Revision{Version: f.Version(), Description: f.Desc(), Type: migrate.RevisionTypeExecute, Total: len(stmts), Error: err.Error(), ExecutedAt: time.Now().UTC()}
	if rrw.last != nil {
		failure.ErrorStmt = rrw.last.ErrorStmt
	}
	if !shouldWriteFailureRevision(ctx) {
		return err
	}
	return errors.Join(err, r.store(r.db).WriteRevision(ctx, failure))
}

func shouldWriteFailureRevision(ctx context.Context) bool {
	return context.Cause(ctx) == nil
}

// MySQL and TiDB commit each DDL on their own and finish it after the client
// disconnects, so cancelling a running statement could apply it without its
// progress row. Cancellation therefore stops before the next statement.
type finishStatement struct{ atlas.ExecQuerier }

func (q finishStatement) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return q.ExecQuerier.ExecContext(context.WithoutCancel(ctx), query, args...)
}

// Diff captures Ent's final apply plan without executing it.
func (r *Runner) Diff(ctx context.Context, tables []*schema.Table) error {
	return r.diff(ctx, r.db, tables)
}

func (r *Runner) diff(ctx context.Context, q atlas.ExecQuerier, tables []*schema.Table) error {
	tables, err := schema.CopyTables(tables)
	if err != nil {
		return err
	}
	var statements []string
	m, err := schema.NewMigrate(entsql.NewDriver(r.dialect, entsql.Conn{ExecQuerier: q}),
		r.appRunnerLogDefault(),
		schema.WithApplyHook(func(schema.Applier) schema.Applier {
			return schema.ApplyFunc(func(_ context.Context, _ dialect.ExecQuerier, plan *migrate.Plan) error {
				for _, c := range plan.Changes {
					statements = append(statements, c.Cmd)
				}
				return nil
			})
		}),
	)
	if err != nil {
		return err
	}
	if err := m.Create(ctx, tables...); err != nil {
		return err
	}
	if len(statements) != 0 {
		return fmt.Errorf("nonempty Ent schema diff:\n%s", strings.Join(statements, ";\n"))
	}
	return nil
}
