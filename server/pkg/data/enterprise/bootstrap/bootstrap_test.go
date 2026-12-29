package bootstrap_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/bootstrap"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func TestEnsure_IsIdempotent(t *testing.T) {
	t.Parallel()

	client, err := data.NewEnterpriseClient(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	entClient := (*enterprise_ent.Client)(client)
	t.Cleanup(func() {
		require.NoError(t, entClient.Close())
	})

	require.NoError(t, entClient.Schema.Create(t.Context()))
	require.NoError(t, bootstrap.Ensure(t.Context(), entClient))
	require.NoError(t, bootstrap.Ensure(t.Context(), entClient))

	guards, err := entClient.EnvironmentMutationGuard.Query().All(t.Context())
	require.NoError(t, err)
	require.Len(t, guards, 1)
	require.Equal(t, 1, guards[0].ID)
}
