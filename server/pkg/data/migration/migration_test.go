package migration

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql/schema"
	"github.com/stretchr/testify/require"
)

func TestFinishSchemaChanges_StopsBeforeCancelledChange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	executed := 0
	next := schema.ApplyFunc(func(context.Context, dialect.ExecQuerier, *migrate.Plan) error {
		executed++
		cancel()
		return nil
	})

	err := finishSchemaChanges(next).Apply(ctx, nil, &migrate.Plan{
		Changes: []*migrate.Change{{Cmd: "first"}, {Cmd: "second"}},
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, executed)
}

func TestExecute_SkipsFailureRevisionAfterLeaseCancellation(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(context.Canceled)

	require.False(t, shouldWriteFailureRevision(ctx))
}

func TestRevisionStore_DiagnosticWritePreservesCompletedRevision(t *testing.T) {
	db := &revisionExecQuerier{data: `{"Revision":{"Applied":2,"Total":2}}`}
	r := &Runner{dialect: "postgres", owner: Owner{Name: "audit"}, files: []migrate.File{testMigrationFile{}}}
	store := r.store(db)
	err := store.WriteRevision(context.Background(), &migrate.Revision{
		Version: "20261101000001",
		Applied: 0,
		Total:   2,
		Error:   "context canceled",
	})

	require.NoError(t, err)
	require.Equal(t, `{"Revision":{"Applied":2,"Total":2}}`, db.data)
	require.Contains(t, db.query, "WHERE NOT")
}

type revisionExecQuerier struct {
	data  string
	query string
}

func (q *revisionExecQuerier) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	q.query = query
	if q.data != "" && queryContainsCompletedRevisionGuard(query) {
		return revisionResult(0), nil
	}
	q.data = args[1].(string)
	return revisionResult(1), nil
}

func (*revisionExecQuerier) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, nil
}

func queryContainsCompletedRevisionGuard(query string) bool {
	return strings.Contains(query, "WHERE NOT")
}

type revisionResult int64

func (r revisionResult) LastInsertId() (int64, error) { return 0, nil }
func (r revisionResult) RowsAffected() (int64, error) { return int64(r), nil }

type testMigrationFile struct{}

func (testMigrationFile) Version() string                     { return "20261101000001" }
func (testMigrationFile) Desc() string                        { return "test" }
func (testMigrationFile) Bytes() []byte                       { return []byte("-- test") }
func (testMigrationFile) Name() string                        { return "20261101000001_test.sql" }
func (testMigrationFile) Stmts() ([]string, error)            { return nil, nil }
func (testMigrationFile) StmtDecls() ([]*migrate.Stmt, error) { return nil, nil }
