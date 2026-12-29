package modelcredential_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"entgo.io/ent/dialect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	modelcredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/model_credential"
)

func TestRepoWithTx_RollbackFailurePreservesBothErrors(t *testing.T) {
	primaryErr := errors.New("primary failure")
	rollbackErr := errors.New("rollback failure")
	client := dify_ent.NewClient(dify_ent.Driver(&rollbackDriver{rollbackErr: rollbackErr}))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	repo := modelcredential.NewRepo(client, slog.Default())

	err := repo.WithTx(context.Background(), func(*dify_ent.Tx) error {
		return primaryErr
	})

	require.Error(t, err)
	assert.ErrorIs(t, err, primaryErr)
	assert.ErrorIs(t, err, rollbackErr)
	assert.EqualError(t, err, "primary failure: rolling back transaction: rollback failure")
}

type rollbackDriver struct {
	rollbackErr error
}

func (d *rollbackDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *rollbackDriver) Query(context.Context, string, any, any) error {
	return nil
}
func (d *rollbackDriver) Tx(context.Context) (dialect.Tx, error) {
	return &rollbackTx{rollbackErr: d.rollbackErr}, nil
}
func (d *rollbackDriver) Close() error    { return nil }
func (d *rollbackDriver) Dialect() string { return dialect.SQLite }

type rollbackTx struct {
	rollbackErr error
}

func (tx *rollbackTx) Exec(context.Context, string, any, any) error { return nil }
func (tx *rollbackTx) Query(context.Context, string, any, any) error {
	return nil
}
func (tx *rollbackTx) Commit() error   { return nil }
func (tx *rollbackTx) Rollback() error { return tx.rollbackErr }
