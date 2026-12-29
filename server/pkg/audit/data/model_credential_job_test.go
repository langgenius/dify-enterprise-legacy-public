package data

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	difydata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

func TestModelCredentialJobAuditContextProjectsWorkspaceAndResults(t *testing.T) {
	ctx := t.Context()
	enterprise, err := difydata.NewEnterpriseClientWithMigrateForTest(testdb.New(t))
	require.NoError(t, err)
	client := (*ent.Client)(enterprise)
	t.Cleanup(func() { require.NoError(t, client.Close()) })

	id, a, b := uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, client.ModelCredentialJob.Create().
		SetID(id).SetIdempotencyKey("test-idempotency-key").SetRequestHash("fingerprint").
		SetOperation("create_and_assign").SetPluginID("test/provider").SetPluginVersion("1.0.0").
		SetTotal(3).Exec(ctx))
	for i, item := range []struct {
		workspace uuid.UUID
		status    string
	}{{a, "succeeded"}, {a, "failed"}, {b, "succeeded"}} {
		require.NoError(t, client.ModelCredentialJobItem.Create().SetID(uuid.New()).
			SetJobID(id).SetOperationID(uuid.New()).SetWorkspaceID(item.workspace).SetOrdinal(i+1).
			SetItemRef(fmt.Sprintf("item-%d", i)).SetPayloadHash("fingerprint").
			SetEncryptedInput("test-encrypted-credential").SetStatus(item.status).Exec(ctx))
	}

	repo := &enterpriseRepo{data: &Data{enterpriseClient: client}}
	contexts, err := repo.GetModelCredentialJobAuditContexts(ctx, []uuid.UUID{id, uuid.New()})
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	summary := contexts[id]
	require.NotNil(t, summary)
	require.Equal(t, "create_and_assign", summary.Operation)
	require.Equal(t, "test/provider", summary.PluginID)
	require.Equal(t, "1.0.0", summary.PluginVersion)
	require.ElementsMatch(t, []uuid.UUID{a, b}, summary.WorkspaceIDs)
	require.Equal(t, 3, summary.Total)
	require.Equal(t, map[string]int{"succeeded": 2, "failed": 1}, summary.Counts)
}
