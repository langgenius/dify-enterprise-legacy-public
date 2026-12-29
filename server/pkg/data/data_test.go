package data

import (
	"context"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pluginglobalreference"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
)

type fakeTransactionalRepository struct {
	client *ent.Client
	tx     *ent.Tx
}

func (f *fakeTransactionalRepository) Begin(ctx context.Context) (TransactionalRepository[fakeTransactionalRepository], error) {
	tx, err := f.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &fakeTransactionalRepository{client: tx.Client(), tx: tx}, nil
}

func (f *fakeTransactionalRepository) GetTx() Transaction {
	return f.tx
}

func (f *fakeTransactionalRepository) Unwrap() fakeTransactionalRepository {
	return *f
}

// Panic should rollback the transaction and not commit it
func TestPanic(t *testing.T) {

	entClient, err := NewEnterpriseClientWithMigrateForTest(testdb.NewTestDataSource())
	assert.NoError(t, err)
	t.Cleanup(func() { _ = (*ent.Client)(entClient).Close() })

	entClient.PluginGlobalReference.Create().SetPluginUniqueIdentifier("test").SetGlobalTenantID("test").Exec(context.Background())

	defer func() {
		recover()
		reference, err := entClient.PluginGlobalReference.Query().Where(pluginglobalreference.PluginUniqueIdentifier("test")).First(context.Background())
		assert.NoError(t, err)
		assert.Equal(t, "test", reference.PluginUniqueIdentifier)
		assert.Equal(t, "test", reference.GlobalTenantID)
	}()

	WithTx(context.Background(), &fakeTransactionalRepository{client: entClient}, func(ctx context.Context, tx fakeTransactionalRepository) error {
		tx.client.PluginGlobalReference.Delete().Where(pluginglobalreference.PluginUniqueIdentifier("test")).Exec(ctx)
		panic("test panic")
	})

}
