package plugin

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func TestPluginDeclarationUsecaseFiltersInstallationsByTenant(t *testing.T) {
	ctx := context.Background()
	client, err := data.NewPluginClient(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*plugin_ent.Client)(client).Close() })
	require.NoError(t, client.Schema.Create(ctx))

	tenantID := uuid.New()
	otherTenantID := uuid.New()
	const pluginID = "langgenius/openai"

	require.NoError(t, client.ToolInstallation.Create().
		SetTenantID(tenantID).
		SetPluginID(pluginID).
		SetPluginUniqueIdentifier("tool-current").
		Exec(ctx))
	require.NoError(t, client.ToolInstallation.Create().
		SetTenantID(otherTenantID).
		SetPluginID(pluginID).
		SetPluginUniqueIdentifier("tool-other").
		Exec(ctx))
	require.NoError(t, client.AIModelInstallation.Create().
		SetTenantID(tenantID).
		SetPluginID(pluginID).
		SetProvider("openai").
		SetPluginUniqueIdentifier("model-current").
		Exec(ctx))
	require.NoError(t, client.AIModelInstallation.Create().
		SetTenantID(otherTenantID).
		SetPluginID(pluginID).
		SetProvider("openai").
		SetPluginUniqueIdentifier("model-other").
		Exec(ctx))

	usecase := NewPluginDeclarationUsecase(client, slog.Default())
	tools, err := usecase.GetInstalledToolIdentifiersForTenant(ctx, tenantID, pluginID)
	require.NoError(t, err)
	require.Equal(t, []string{"tool-current"}, tools)

	models, err := usecase.GetInstalledModelIdentifiersForTenant(ctx, tenantID, pluginID)
	require.NoError(t, err)
	require.Equal(t, []string{"model-current"}, models)

	allTools, err := usecase.GetInstalledToolIdentifiersByPluginID(ctx, pluginID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"tool-current", "tool-other"}, allTools)

	allModels, err := usecase.GetInstalledModelIdentifiersByPluginID(ctx, pluginID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"model-current", "model-other"}, allModels)
}
