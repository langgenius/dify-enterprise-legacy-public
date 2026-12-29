//go:build integration

package data

import (
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjobitem"
	dbobs "github.com/langgenius/dify-enterprise/pkg/observability/db"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

func TestCredentialJobAdmissionAcrossPostgresConnections(t *testing.T) {
	dsn := os.Getenv("MODEL_CREDENTIAL_JOB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("provide an empty PostgreSQL test database")
	}
	ctx := t.Context()
	clients := make([]*ent.Client, 4)
	for i := range clients {
		driver, err := dbobs.OpenInstrumented("postgres", dsn, dbobs.DefaultConfig("postgres", "credential_admission_test"))
		require.NoError(t, err)
		db := ent.NewClient(ent.Driver(driver))
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		clients[i] = db
	}
	require.NoError(t, clients[0].Schema.Create(ctx))
	require.Zero(t, clients[0].ModelCredentialJob.Query().CountX(ctx))

	start := make(chan struct{})
	outcomes := make(chan error, len(clients))
	for i, db := range clients {
		job, items := credentialJobBatch(fmt.Sprintf("concurrent-%d", i), 500)
		store := NewModelCredentialJobStore(db, nil)
		go func() {
			<-start
			_, err := store.Submit(ctx, job, items)
			outcomes <- err
		}()
	}
	close(start)

	accepted := 0
	for range clients {
		if err := <-outcomes; err == nil {
			accepted++
		} else {
			require.ErrorIs(t, err, biz.ErrCredentialJobQueueFull)
		}
	}
	require.Equal(t, 2, accepted)
	require.Equal(t, 2, clients[0].ModelCredentialJob.Query().CountX(ctx))
	require.Equal(t, 1_000, clients[0].ModelCredentialJobItem.Query().
		Where(modelcredentialjobitem.StatusIn("queued", "running")).CountX(ctx))
}
