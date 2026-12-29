package data

import (
	"database/sql"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func newTestCredentialCatalogReader(t *testing.T, data *testData) *credentialCatalogReader {
	t.Helper()
	createCredentialCatalogTables(t, data.sqlDB)
	mr := miniredis.RunT(t)
	redis := redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()}))
	return NewCredentialCatalogReader(data.dify, redis)
}

func TestCredentialCatalogReaderListResolvable_ScopesToTenantAndTagsEnterprise(t *testing.T) {
	testData, _ := newTestData(t)
	reader := newTestCredentialCatalogReader(t, testData)
	client := (*difyent.Client)(testData.DifyClient())
	tenantID := uuid.New()
	enterpriseModelID := uuid.New()
	customModelID := uuid.New()
	toolID := uuid.New()

	require.NoError(t, client.DifyProviderCredential.Create().
		SetID(enterpriseModelID).
		SetTenantID(tenantID.String()).
		SetProviderName("openai").
		SetCredentialName("enterprise").
		SetEncryptedConfig("opaque").
		Exec(t.Context()))
	require.NoError(t, client.DifyProviderCredential.Create().
		SetID(customModelID).
		SetTenantID(tenantID.String()).
		SetProviderName("openai").
		SetCredentialName("custom").
		SetEncryptedConfig("opaque").
		Exec(t.Context()))
	require.NoError(t, client.DifyProviderCredential.Create().
		SetID(uuid.New()).
		SetTenantID(uuid.NewString()).
		SetProviderName("openai").
		SetCredentialName("other-tenant").
		SetEncryptedConfig("opaque").
		Exec(t.Context()))
	require.NoError(t, client.DifyBuiltinToolProvider.Create().
		SetID(toolID).
		SetTenantID(tenantID.String()).
		SetUserID(uuid.NewString()).
		SetProvider("langgenius/google/google").
		Exec(t.Context()))
	require.NoError(t, reader.credMgr.SetCredential(t.Context(), enterpriseModelID.String()))

	tests := map[string]struct {
		slot appdeploy.CredentialSlot
		want map[uuid.UUID]bool
	}{
		"model slot": {
			slot: appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel},
			want: map[uuid.UUID]bool{enterpriseModelID: true, customModelID: false},
		},
		"tool slot": {
			slot: appdeploy.CredentialSlot{ProviderID: "langgenius/google/google", Category: appdeploy.PluginCategoryTool},
			want: map[uuid.UUID]bool{toolID: false},
		},
		"other provider": {
			slot: appdeploy.CredentialSlot{ProviderID: "langgenius/anthropic/anthropic", Category: appdeploy.PluginCategoryModel},
			want: map[uuid.UUID]bool{},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			visible, err := reader.ListResolvable(t.Context(), tenantID, test.slot)
			require.NoError(t, err)
			got := make(map[uuid.UUID]bool, len(visible))
			for _, credential := range visible {
				got[credential.ID] = credential.FromEnterprise
			}
			require.Equal(t, test.want, got)
		})
	}
}

func TestCredentialCatalogReaderCustomCredentialAllowed_FollowsCategoryPolicy(t *testing.T) {
	modelSlot := appdeploy.CredentialSlot{Category: appdeploy.PluginCategoryModel, ProviderID: "langgenius/openai/openai"}
	toolSlot := appdeploy.CredentialSlot{Category: appdeploy.PluginCategoryTool, ProviderID: "langgenius/google/google"}

	tests := map[string]struct {
		policies map[credentialregistry.PatternType]*credentialregistry.CredentialPolicy
		slot     appdeploy.CredentialSlot
		want     bool
	}{
		"no policy allows custom": {
			slot: modelSlot,
			want: true,
		},
		"model policy denies custom": {
			policies: map[credentialregistry.PatternType]*credentialregistry.CredentialPolicy{
				credentialregistry.PatternTypeModelProvider: {GlobalAllowCustomToken: false},
			},
			slot: modelSlot,
			want: false,
		},
		"model policy does not apply to tool slot": {
			policies: map[credentialregistry.PatternType]*credentialregistry.CredentialPolicy{
				credentialregistry.PatternTypeModelProvider: {GlobalAllowCustomToken: false},
			},
			slot: toolSlot,
			want: true,
		},
		"global deny with a plugin exception allows": {
			policies: map[credentialregistry.PatternType]*credentialregistry.CredentialPolicy{
				credentialregistry.PatternTypeToolProvider: {GlobalAllowCustomToken: false, ExceptPlugins: []string{"langgenius/google"}},
			},
			slot: toolSlot,
			want: true,
		},
		"global allow with a plugin exception denies": {
			policies: map[credentialregistry.PatternType]*credentialregistry.CredentialPolicy{
				credentialregistry.PatternTypeToolProvider: {GlobalAllowCustomToken: true, ExceptPlugins: []string{"langgenius/google"}},
			},
			slot: toolSlot,
			want: false,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			testData, _ := newTestData(t)
			reader := newTestCredentialCatalogReader(t, testData)
			for patternType, policy := range test.policies {
				require.NoError(t, reader.credMgr.UpdateCredentialPolicy(t.Context(), patternType, policy))
			}
			got, err := reader.CustomCredentialAllowed(t.Context(), test.slot)
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}
}

func createCredentialCatalogTables(t *testing.T, database *sql.DB) {
	t.Helper()
	_, err := database.Exec(`
		CREATE TABLE provider_credentials (
			id BLOB PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			provider_name TEXT NOT NULL,
			credential_name TEXT NOT NULL,
			encrypted_config TEXT NOT NULL,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL
		);
		CREATE TABLE tool_builtin_providers (
			id BLOB PRIMARY KEY,
			name TEXT NOT NULL,
			tenant_id TEXT,
			user_id TEXT NOT NULL,
			provider TEXT NOT NULL,
			encrypted_credentials TEXT,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			is_default BOOLEAN NOT NULL,
			credential_type TEXT NOT NULL,
			expires_at INTEGER NOT NULL
		)
	`)
	require.NoError(t, err)
}
