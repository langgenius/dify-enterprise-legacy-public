package biz

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func TestInstalledPluginUsecase_GetInstalledModelIncludesPluginUniqueIdentifier(t *testing.T) {
	ctx := t.Context()
	pluginClient, err := data.NewPluginClient(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*plugin_ent.Client)(pluginClient).Close() })
	require.NoError(t, pluginClient.Schema.Create(ctx))
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })

	const (
		pluginID               = "langgenius/openai"
		pluginUniqueIdentifier = "langgenius/openai:0.0.1@0123456789abcdef0123456789abcdef"
	)
	require.NoError(t, pluginClient.PluginDeclaration.Create().
		SetPluginID(pluginID).
		SetPluginUniqueIdentifier(pluginUniqueIdentifier).
		SetDeclaration(`{
  "version": "0.0.1",
  "name": "openai",
  "icon": "openai.svg",
  "model": {
    "provider": "openai",
    "supported_model_types": ["llm"],
    "models": []
  }
}`).
		Exec(ctx))

	uc := NewInstalledPluginUsecase(
		plugin.NewPluginDeclarationUsecase(pluginClient, slog.Default()),
		credential.NewRepo(enterpriseClient, slog.Default()),
		nil,
		slog.Default(),
	)
	reply, err := uc.getInstalledModel(ctx, pluginID, []string{pluginUniqueIdentifier})

	require.NoError(t, err)
	require.Len(t, reply.Data, 1)
	require.Equal(t, pluginUniqueIdentifier, reply.Data[0].PluginUniqueIdentifier)
	require.Equal(t, "openai", reply.Data[0].ProviderName)
}

// A plugin's manifest name and its provider name may differ; provider IDs such
// as apollo_team/apollo_models/apollo end with the provider name.
func TestInstalledPluginUsecase_ProviderNameComesFromProviderDeclaration(t *testing.T) {
	ctx := t.Context()
	pluginClient, err := data.NewPluginClient(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*plugin_ent.Client)(pluginClient).Close() })
	require.NoError(t, pluginClient.Schema.Create(ctx))
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	credentialRepo := credential.NewRepo(enterpriseClient, slog.Default())
	uc := NewInstalledPluginUsecase(
		plugin.NewPluginDeclarationUsecase(pluginClient, slog.Default()),
		credentialRepo,
		nil,
		slog.Default(),
	)

	t.Run("model", func(t *testing.T) {
		const (
			pluginID               = "apollo_team/apollo_models"
			pluginUniqueIdentifier = "apollo_team/apollo_models:3.3.14@0123456789abcdef0123456789abcdef"
		)
		require.NoError(t, pluginClient.PluginDeclaration.Create().
			SetPluginID(pluginID).
			SetPluginUniqueIdentifier(pluginUniqueIdentifier).
			SetDeclaration(`{
  "version": "3.3.14",
  "author": "apollo_team",
  "name": "apollo_models",
  "model": {
    "provider": "apollo",
    "supported_model_types": ["llm"],
    "models": []
  }
}`).
			Exec(ctx))
		// Enterprise credentials record the manifest name, so custom models are
		// still looked up by it.
		_, err := credentialRepo.Create(ctx, &credential.Credential{
			DisplayName:     "apollo custom",
			PluginName:      "apollo_models",
			PluginVersion:   "3.3.14",
			PluginID:        pluginID,
			GeneralModel:    v1.GeneralModel_GENERAL_MODEL_CUSTOMER,
			CustomModelArgs: map[string]any{"model": "gpt-4o-mini", "model_type": "llm"},
			Type:            v1.CredentialType_CREDENTIAL_TYPE_MODEL,
		})
		require.NoError(t, err)

		reply, err := uc.getInstalledModel(ctx, pluginID, []string{pluginUniqueIdentifier})

		require.NoError(t, err)
		require.Len(t, reply.Data, 1)
		require.Equal(t, "apollo", reply.Data[0].ProviderName)
		require.Equal(t,
			[]any{map[string]any{"model": "gpt-4o-mini", "model_type": "llm"}},
			reply.Data[0].GetModels().AsInterface(),
		)
	})

	t.Run("tool", func(t *testing.T) {
		const (
			pluginID               = "apollo_team/apollo_tools"
			pluginUniqueIdentifier = "apollo_team/apollo_tools:1.0.0@0123456789abcdef0123456789abcdef"
		)
		require.NoError(t, pluginClient.PluginDeclaration.Create().
			SetPluginID(pluginID).
			SetPluginUniqueIdentifier(pluginUniqueIdentifier).
			SetDeclaration(`{
  "version": "1.0.0",
  "author": "apollo_team",
  "name": "apollo_tools",
  "tool": {
    "identity": {"author": "apollo_team", "name": "apollo_search"},
    "credentials_schema": [],
    "tools": []
  }
}`).
			Exec(ctx))

		reply, err := uc.getInstalledTool(ctx, pluginID, []string{pluginUniqueIdentifier})

		require.NoError(t, err)
		require.Len(t, reply.Data, 1)
		require.Equal(t, "apollo_search", reply.Data[0].ProviderName)
	})
}
